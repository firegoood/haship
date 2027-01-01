package main

// Route speed test (foreign side): measures the Iran hub over its GRE inner
// address and over its public IP (download, upload and round trip), stores the
// numbers for the Tunnel tab's route card and asks hashem.sh to move an Auto
// route to the faster path. The Iran panel serves /_hp/api/peer/speed for this
// (handlePeerSpeed), with a hard cap so one test moves at most 128 MB.
//
// Shell side: `hashem dial speed gre|public GRE_MBPS PUBLIC_MBPS` writes
// dial.speed and calls dial_speed_apply, which restarts the client and puts
// the old route back when the new one does not connect.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	dialSpeedDownBytes = 8 << 20  // download per side and test
	dialSpeedUpBytes   = 4 << 20  // upload per side and test
	dialSpeedServerMax = 64 << 20 // per request on the Iran panel
	dialSpeedGain      = 1.5      // an already running tunnel moves only for a clear gain
	dialSpeedOpTimeout = 25 * time.Second
	dialSpeedIdleMax   = 12 // established sockets (panel, ssh, control, users) when idle
)

// handlePeerSpeed is the Iran panel's end of the route speed test. It is
// mounted under /_hp (requireTunnelSecretHidden) and never listed in the API.
//   op=ping     small JSON answer for the round trip
//   op=download stream `bytes` bytes (capped) to the foreign panel
//   op=upload   read and discard the request body (capped)
func handlePeerSpeed(w http.ResponseWriter, r *http.Request) {
	// A speed test on a slow route can outlast the server's normal read/write
	// deadlines; the client bounds it with its own 25 s context.
	exemptDeadlines(w, true)
	switch r.URL.Query().Get("op") {
	case "download":
		n, _ := strconv.Atoi(r.URL.Query().Get("bytes"))
		if n <= 0 {
			n = 1 << 20
		}
		if n > dialSpeedServerMax {
			n = dialSpeedServerMax
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.Itoa(n))
		buf := make([]byte, 32<<10)
		for n > 0 {
			m := n
			if m > len(buf) {
				m = len(buf)
			}
			if _, err := w.Write(buf[:m]); err != nil {
				return
			}
			n -= m
		}
	case "upload":
		n, err := io.Copy(io.Discard, io.LimitReader(r.Body, dialSpeedServerMax+1))
		if err != nil {
			writeAPIError(w, r, "E-ACTION-01", "upload failed")
			return
		}
		writeJSON(w, map[string]any{"status": "ok", "bytes": n})
	default:
		writeJSON(w, map[string]any{"status": "ok", "panel_port": cfg.Port, "time": time.Now().UnixNano()})
	}
}

type dialSpeedSide struct {
	OK       bool    `json:"ok"`
	DownMbps float64 `json:"down_mbps"`
	UpMbps   float64 `json:"up_mbps"`
	RTTMs    float64 `json:"rtt_ms"`
	Error    string  `json:"error,omitempty"`
}

type dialSpeedResult struct {
	At         string        `json:"at"`
	AtUnix     int64         `json:"at_unix"`
	Mode       string        `json:"mode,omitempty"`
	Active     string        `json:"active,omitempty"`
	GreAddr    string        `json:"gre_addr,omitempty"`
	PublicAddr string        `json:"public_addr,omitempty"`
	Gre        dialSpeedSide `json:"gre"`
	Public     dialSpeedSide `json:"public"`
	Faster     string        `json:"faster,omitempty"`
	Verdict    string        `json:"verdict,omitempty"`
	Applied    string        `json:"applied,omitempty"`
	Error      string        `json:"error,omitempty"`
	Automatic  bool          `json:"automatic,omitempty"`
}

var (
	dialSpeedMu   sync.Mutex
	dialSpeedBusy bool
)

func dialSpeedPath() string { return filepath.Join(configDir, "dial_speed.json") }

func dialSpeedIsRunning() bool {
	dialSpeedMu.Lock()
	defer dialSpeedMu.Unlock()
	return dialSpeedBusy
}

func loadDialSpeed() *dialSpeedResult {
	data, err := os.ReadFile(dialSpeedPath())
	if err != nil {
		return nil
	}
	var r dialSpeedResult
	if json.Unmarshal(data, &r) != nil {
		return nil
	}
	return &r
}

func saveDialSpeed(r *dialSpeedResult) {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(configDir, 0700)
	tmp := dialSpeedPath() + ".tmp"
	if os.WriteFile(tmp, data, 0600) == nil {
		_ = os.Rename(tmp, dialSpeedPath())
	}
}

func dialSpeedScore(s dialSpeedSide) float64 {
	if !s.OK {
		return 0
	}
	switch {
	case s.DownMbps > 0 && s.UpMbps > 0:
		return round1(math.Sqrt(s.DownMbps * s.UpMbps))
	case s.DownMbps > 0:
		return s.DownMbps
	default:
		return s.UpMbps
	}
}

func pickFasterDialSide(gre, pub dialSpeedSide) string {
	if !gre.OK && !pub.OK {
		return ""
	}
	if !gre.OK {
		return "public"
	}
	if !pub.OK {
		return "gre"
	}
	gs, ps := dialSpeedScore(gre), dialSpeedScore(pub)
	if gs > ps {
		return "gre"
	}
	if ps > gs {
		return "public"
	}
	if gre.RTTMs > 0 && (pub.RTTMs <= 0 || gre.RTTMs < pub.RTTMs) {
		return "gre"
	}
	if pub.RTTMs > 0 && (gre.RTTMs <= 0 || pub.RTTMs < gre.RTTMs) {
		return "public"
	}
	return "gre"
}

// chooseDialVerdict is the route handed to `hashem dial speed`: the faster one
// right after setup, and on a running tunnel only when it is at least 1.5x
// faster than the route in use. A manual route keeps its setting (the shell
// only moves an Auto route) but still records the verdict for later.
func chooseDialVerdict(faster, active, mode string, fasterScore, curScore float64, fresh bool) string {
	if faster == "" {
		return ""
	}
	if mode != "" && mode != "auto" {
		return faster
	}
	if fresh || (active != "gre" && active != "public") {
		return faster
	}
	if faster == active {
		return faster
	}
	if curScore > 0 && fasterScore < curScore*dialSpeedGain {
		return active
	}
	return faster
}

func dialStatusStr(st map[string]any, key string) string {
	if v, ok := st[key].(string); ok {
		return v
	}
	return ""
}

func dialSpeedSideOf(name string, r *dialSpeedResult) dialSpeedSide {
	if name == "public" {
		return r.Public
	}
	return r.Gre
}

func formatDialMbps(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		v = 0
	}
	return strconv.FormatFloat(round1(v), 'f', 1, 64)
}

func dialSpeedPorts(c PeerConfig) []int {
	seen := map[int]bool{}
	var out []int
	add := func(p int) {
		if p > 0 && p <= 65535 && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	if u := strings.TrimSpace(c.PeerURL); u != "" {
		if !strings.Contains(u, "://") {
			u = "http://" + u
		}
		if pu, err := url.Parse(u); err == nil {
			if p, err := strconv.Atoi(pu.Port()); err == nil {
				add(p)
			}
		}
	}
	add(c.InternalPort)
	add(7777)
	return out
}

type dialSpeedBase struct {
	Side string // "gre" | "public"
	Addr string
	Base string
}

func dialSpeedTargets(st map[string]any, c PeerConfig) []dialSpeedBase {
	gre := dialStatusStr(st, "gre")
	pub := dialStatusStr(st, "public")
	if gre == "" {
		gre = CleanHost(c.InternalIP)
	}
	if pub == "" && c.PeerURL != "" {
		u := c.PeerURL
		if !strings.Contains(u, "://") {
			u = "http://" + u
		}
		if pu, err := url.Parse(u); err == nil {
			pub = pu.Hostname()
		}
	}
	if gre == "" || pub == "" {
		return nil
	}
	pubScheme := "http"
	if u := strings.TrimSpace(c.PeerURL); u != "" {
		if !strings.Contains(u, "://") {
			u = "http://" + u
		}
		if pu, err := url.Parse(u); err == nil && pu.Scheme == "https" {
			pubScheme = "https"
		}
	}
	ports := dialSpeedPorts(c)
	if len(ports) == 0 {
		ports = []int{7777}
	}
	schemes := []string{"http"}
	if pubScheme == "https" {
		schemes = append(schemes, "https")
	}
	var out []dialSpeedBase
	for _, p := range ports {
		out = append(out, dialSpeedBase{Side: "gre", Addr: gre, Base: "http://" + hostPort(gre, p) + peerRoutePrefix})
		for _, sc := range schemes {
			out = append(out, dialSpeedBase{Side: "public", Addr: pub, Base: sc + "://" + hostPort(pub, p) + peerRoutePrefix})
		}
	}
	return out
}

// zeroFillReader makes a body of zeros for upload measurements.
type zeroFillReader struct{}

func (zeroFillReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 0
	}
	return len(p), nil
}

func dialSpeedClient(c *PeerConfig, keepAlive bool) *http.Client {
	cc := *c
	if cc.TLSFingerprint == "" {
		cc.TLSFingerprint = loadPeerConfig().TLSFingerprint
	}
	tr := &http.Transport{
		DialContext:       (&net.Dialer{Timeout: 1500 * time.Millisecond}).DialContext,
		TLSClientConfig:   peerTLSConfig(&cc),
		DisableKeepAlives: !keepAlive,
	}
	return &http.Client{Transport: tr}
}

func closeDialClient(cl *http.Client) {
	if tr, ok := cl.Transport.(*http.Transport); ok {
		tr.CloseIdleConnections()
	}
}

func dialSpeedPing(cl *http.Client, base, secret string, timeout time.Duration) (float64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", base+"/api/peer/speed?op=ping", nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("X-Peer-Secret", secret)
	start := time.Now()
	resp, err := cl.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK || !json.Valid(body) {
		return 0, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return float64(time.Since(start).Microseconds()) / 1000, nil
}

func dialSpeedBaseFor(targets []dialSpeedBase, side string, c PeerConfig) (string, error) {
	addr := ""
	var lastErr error
	for _, t := range targets {
		if t.Side != side {
			continue
		}
		addr = t.Addr
		cl := dialSpeedClient(&c, false)
		_, err := dialSpeedPing(cl, t.Base, c.PeerSecret, 4*time.Second)
		closeDialClient(cl)
		if err == nil {
			return t.Base, nil
		}
		lastErr = err
	}
	if addr == "" {
		return "", errors.New("address unknown")
	}
	if lastErr != nil {
		return "", fmt.Errorf("route speed test failed at %s: %v", addr, lastErr)
	}
	return "", fmt.Errorf("route speed test failed at %s", addr)
}

func dialDownloadMbps(cl *http.Client, base, secret string, n int) (float64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), dialSpeedOpTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%s/api/peer/speed?op=download&bytes=%d", base, n), nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("X-Peer-Secret", secret)
	start := time.Now()
	resp, err := cl.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	got, err := io.Copy(io.Discard, resp.Body)
	if err != nil {
		return 0, err
	}
	if got != int64(n) {
		return 0, fmt.Errorf("short download (%d/%d bytes)", got, n)
	}
	secs := time.Since(start).Seconds()
	if secs <= 0 {
		secs = 0.001
	}
	return round1(float64(got) * 8 / secs / 1e6), nil
}

func dialUploadMbps(cl *http.Client, base, secret string, n int) (float64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), dialSpeedOpTimeout)
	defer cancel()
	body := io.LimitReader(zeroFillReader{}, int64(n))
	req, err := http.NewRequestWithContext(ctx, "POST", base+"/api/peer/speed?op=upload", body)
	if err != nil {
		return 0, err
	}
	req.ContentLength = int64(n)
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("X-Peer-Secret", secret)
	start := time.Now()
	resp, err := cl.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	secs := time.Since(start).Seconds()
	if secs <= 0 {
		secs = 0.001
	}
	return round1(float64(n) * 8 / secs / 1e6), nil
}

func measureDialSide(base, secret string, c PeerConfig) dialSpeedSide {
	var s dialSpeedSide
	cl := dialSpeedClient(&c, true)
	defer closeDialClient(cl)

	var sum float64
	okN := 0
	for i := 0; i < 4; i++ {
		if ms, err := dialSpeedPing(cl, base, secret, 5*time.Second); err == nil {
			sum += ms
			okN++
		}
	}
	if okN == 0 {
		s.Error = "ping failed"
		return s
	}
	s.RTTMs = round1(sum / float64(okN))

	down, err := dialDownloadMbps(cl, base, secret, dialSpeedDownBytes)
	if err != nil {
		s.Error = "download failed: " + err.Error()
		return s
	}
	s.DownMbps = down
	up, err := dialUploadMbps(cl, base, secret, dialSpeedUpBytes)
	if err != nil {
		s.Error = "upload failed: " + err.Error()
		return s
	}
	s.UpMbps = up
	s.OK = true
	return s
}

func parseShellDialResult(out string) (string, bool) {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "result=") {
			v := strings.TrimSpace(strings.TrimPrefix(line, "result="))
			if f := strings.Fields(v); len(f) > 0 {
				return f[0], true
			}
			return "", true
		}
	}
	return "", false
}

func runDialSpeedTest(fresh, automatic bool) (*dialSpeedResult, error) {
	dialSpeedMu.Lock()
	if dialSpeedBusy {
		dialSpeedMu.Unlock()
		return nil, errors.New("a route speed test is already running")
	}
	dialSpeedBusy = true
	dialSpeedMu.Unlock()
	defer func() {
		dialSpeedMu.Lock()
		dialSpeedBusy = false
		dialSpeedMu.Unlock()
	}()

	stOut, _ := runHashemDial("status")
	st := parseDialStatus(stOut)
	if av, _ := st["available"].(bool); !av {
		return nil, errors.New("this server has no route to choose (not a foreign server with GRE)")
	}
	c := loadPeerConfig()
	if !fileExists(peerConfigFile()) {
		// A server set up from the CLI has no peer_link.json; its tunnel token
		// is in the client config and is the secret the Iran peer API accepts.
		// Initialize the peer link with it so a TLS pin saved during the test
		// does not create a config with a random secret.
		c.PeerSecret = ""
		if _, uplinks := setupPlanTokens(); uplinks[1] != "" {
			c.PeerSecret = uplinks[1]
			c.Role = "worker"
			_ = updatePeerConfig(func(p *PeerConfig) {
				p.Role = "worker"
				p.PeerSecret = c.PeerSecret
			})
		}
	}
	if c.PeerSecret == "" {
		return nil, errors.New("the Peer Link secret is not configured")
	}
	now := time.Now()
	res := &dialSpeedResult{
		At:         now.Format("2006-01-02 15:04:05"),
		AtUnix:     now.Unix(),
		Mode:       dialStatusStr(st, "mode"),
		Active:     dialStatusStr(st, "active"),
		GreAddr:    dialStatusStr(st, "gre"),
		PublicAddr: dialStatusStr(st, "public"),
		Automatic:  automatic,
	}
	if res.Mode == "" {
		res.Mode = "auto"
	}
	targets := dialSpeedTargets(st, c)
	if res.GreAddr == "" {
		res.GreAddr = CleanHost(c.InternalIP)
	}
	for _, side := range []string{"gre", "public"} {
		base, err := dialSpeedBaseFor(targets, side, c)
		if err != nil {
			if side == "gre" {
				res.Gre.Error = err.Error()
				if res.GreAddr == "" {
					res.GreAddr = CleanHost(c.InternalIP)
				}
			} else {
				res.Public.Error = err.Error()
			}
			continue
		}
		v := measureDialSide(base, c.PeerSecret, c)
		if side == "gre" {
			res.Gre = v
		} else {
			res.Public = v
		}
		// A base that answered the probe belongs to the address it was built for;
		// keep the tested address visible even when the measurement failed.
		if side == "public" && res.PublicAddr == "" {
			if pu, err := url.Parse(base); err == nil {
				res.PublicAddr = pu.Hostname()
			}
		}
	}

	res.Faster = pickFasterDialSide(res.Gre, res.Public)
	if !res.Gre.OK || !res.Public.OK {
		msg := "could not test both routes to the Iran panel"
		if !res.Gre.OK {
			msg += "; GRE: " + res.Gre.Error
		}
		if !res.Public.OK {
			msg += "; public: " + res.Public.Error
		}
		res.Error = msg
		saveDialSpeed(res)
		return res, nil
	}

	verdict := chooseDialVerdict(res.Faster, res.Active, res.Mode,
		dialSpeedScore(dialSpeedSideOf(res.Faster, res)), dialSpeedScore(dialSpeedSideOf(res.Active, res)), fresh)
	res.Verdict = verdict
	greScore, pubScore := dialSpeedScore(res.Gre), dialSpeedScore(res.Public)
	out, err := runHashemDialTimeout(2*time.Minute, "speed", verdict, formatDialMbps(greScore), formatDialMbps(pubScore))
	applied, saw := parseShellDialResult(out)
	if err == nil && saw && applied != "" {
		res.Applied = applied
	} else {
		detail := truncateForError([]byte(out))
		if detail == "" && err != nil {
			detail = err.Error()
		}
		res.Error = "applying the route failed"
		if detail != "" {
			res.Error += ": " + detail
		}
	}
	saveDialSpeed(res)
	return res, nil
}

var (
	dialSpeedIdleFn     = dialServerIdle
	dialSpeedCheckEvery = 10 * time.Minute
)

func dialServerIdle() bool {
	v := activeConns()
	if n, ok := v.(int); ok {
		return n <= dialSpeedIdleMax
	}
	return true
}

func dialSpeedDue(now time.Time, last *dialSpeedResult) bool {
	if last == nil {
		return true
	}
	if last.AtUnix <= 0 {
		return true
	}
	return now.Sub(time.Unix(last.AtUnix, 0)) >= 24*time.Hour
}

// startDialSpeedScheduler measures running tunnels once after the panel starts
// (the update case) and then once a day while the server is idle.
func startDialSpeedScheduler() {
	go func() {
		time.Sleep(20 * time.Second)
		tick := func() {
			if dialSpeedIsRunning() || !dialSpeedIdleFn() {
				return
			}
			stOut, _ := runHashemDial("status")
			st := parseDialStatus(stOut)
			if av, _ := st["available"].(bool); !av {
				return
			}
			if !dialSpeedDue(time.Now(), loadDialSpeed()) {
				return
			}
			if res, err := runDialSpeedTest(false, true); err != nil {
				log.Printf("[route speed] %v", err)
			} else if res.Error != "" {
				log.Printf("[route speed] %s", res.Error)
			}
		}
		tick()
		t := time.NewTicker(dialSpeedCheckEvery)
		defer t.Stop()
		for range t.C {
			tick()
		}
	}()
}

// GET /api/dial: current route status plus the last speed test.
func handleDialGet(w http.ResponseWriter, r *http.Request) {
	out, _ := runHashemDial("status")
	st := parseDialStatus(out)
	st["speed"] = loadDialSpeed()
	st["speed_running"] = dialSpeedIsRunning()
	writeJSON(w, st)
}

// POST /api/dial: set the route mode (auto/gre/public).
func handleDialPost(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Mode string `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		writeAPIError(w, r, "E-ACTION-01", "invalid json")
		return
	}
	b.Mode = strings.ToLower(strings.TrimSpace(b.Mode))
	if !validDialMode(b.Mode) {
		writeAPIError(w, r, "E-ACTION-01", "mode must be auto, gre or public")
		return
	}
	out, err := runHashemDial(b.Mode)
	if err != nil {
		writeAPIError(w, r, "E-ACTION-01", "dial change failed: "+out)
		return
	}
	st, _ := runHashemDial("status")
	res := parseDialStatus(st)
	res["ok"] = true
	res["speed"] = loadDialSpeed()
	res["speed_running"] = dialSpeedIsRunning()
	writeJSON(w, res)
}

// POST /api/dial/speed: test both routes now and apply the faster one when the
// route is on Auto. Returns the route status plus speed and ok=false with the
// reason when the Iran panel could not be reached on both addresses (the
// route is left alone).
func handleDialSpeed(w http.ResponseWriter, r *http.Request) {
	res, err := runDialSpeedTest(false, false)
	if err != nil {
		writeAPIError(w, r, "E-ACTION-03", err.Error())
		return
	}
	stOut, _ := runHashemDial("status")
	out := parseDialStatus(stOut)
	out["ok"] = res.Error == ""
	out["speed"] = res
	out["speed_running"] = dialSpeedIsRunning()
	if res.Error != "" {
		out["error"] = res.Error
	}
	writeJSON(w, out)
}
