package main

// Peer setup helpers added for v3.4.1:
//   - /api/peer/prepare-engine: install an engine's binary and systemd unit
//     (frps/frpc or backhaul-server/backhaul-client) on this server before a
//     swap, so switching never fails because the other engine is missing.
//   - /api/peer/setup-foreign: the Iran server sends the new setup bundle to
//     the foreign server it is linked to; the foreign server applies it itself.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// localDialMode keeps a manual route setting (gre/public) across an automatic
// foreign re-setup; without a saved dial.env it is auto.
func localDialMode() string {
	data, err := os.ReadFile(filepath.Join(frpDir, "dial.env"))
	if err != nil {
		return "auto"
	}
	for _, line := range strings.Split(string(data), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "DIAL_MODE="); ok {
			v = strings.TrimSpace(v)
			if validDialMode(v) {
				return v
			}
		}
	}
	return "auto"
}

func normalizeTunnelEngineName(engine string) string {
	switch strings.ToLower(strings.TrimSpace(engine)) {
	case "", "frp":
		return "frp"
	case "backhaul", "gre-backhaul":
		return "backhaul"
	}
	return ""
}

func localIsIranSide() bool {
	st := localStatus()
	if strings.Contains(strings.ToLower(st.Role), "iran") || st.Role == "master" {
		return true
	}
	if len(loadPeers()) > 0 {
		return true
	}
	// Only trust a saved peer_link.json here: defaultPeerConfig() guesses the
	// role for a file that does not exist and can call a CLI-set-up foreign
	// server "master".
	return fileExists(peerConfigFile()) && loadPeerConfig().Role == "master"
}

// downloadEngineCore runs `hashem download-cores frp|backhaul` to install a
// missing engine binary. The unit file itself is written below.
func downloadEngineCore(core string) error {
	script, err := greScriptPath()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", script, "download-cores", core)
	cmd.Env = append(os.Environ(), "GRE_SKIP_PANEL=1", "TERM=dumb", "GRE_PANEL_DIR="+configDir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		tail := strings.TrimSpace(string(out))
		if len(tail) > 300 {
			tail = tail[len(tail)-300:]
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("downloading %s cores timed out", core)
		}
		if tail != "" {
			return fmt.Errorf("downloading %s cores failed: %v (%s)", core, err, tail)
		}
		return fmt.Errorf("downloading %s cores failed: %v", core, err)
	}
	return nil
}

// prepareEngineLocal installs what is missing for the engine on this server:
// the binary (via download-cores) and the systemd unit. It does not change any
// running service or engine config; the swap itself does that afterwards.
func prepareEngineLocal(engine string) (string, error) {
	eng := normalizeTunnelEngineName(engine)
	if eng == "" {
		return "", fmt.Errorf("unknown engine %q (use frp or backhaul)", engine)
	}
	iran := localIsIranSide()
	var bin, svc, core, desc, conf string
	if eng == "frp" {
		core = "frp"
		if iran {
			bin, svc, desc = "frps", "frps", "Hashem FRP Server"
			conf = filepath.Join(frpDir, "frps.toml")
		} else {
			bin, svc, desc = "frpc", "frpc", "Hashem FRP Client"
			conf = filepath.Join(frpDir, "frpc.toml")
		}
	} else {
		core, bin = "backhaul", "backhaul"
		if iran {
			svc, desc = "backhaul-server", "Hashem Backhaul Server"
			conf = filepath.Join(backhaulDir, "config.toml")
		} else {
			svc, desc = "backhaul-client", "Hashem Backhaul Client"
			conf = filepath.Join(backhaulDir, "client.toml")
		}
	}

	unitPath := filepath.Join(engineUnitDir, svc+".service")
	needBin := !engineBinaryPresent(bin)
	needUnit := !fileExists(unitPath)
	if needBin {
		if err := downloadEngineCore(core); err != nil {
			return "", err
		}
		if !engineBinaryPresent(bin) {
			return "", fmt.Errorf("downloading %s finished but %s is still missing", core, bin)
		}
	}
	if eng == "backhaul" {
		ensureBackhaulTLS()
	}
	if needUnit {
		if err := writeUnitFile(unitPath, engineUnit(desc, "", engineBinaryPath(bin)+" -c "+conf)); err != nil {
			return "", fmt.Errorf("write %s: %w", unitPath, err)
		}
	}
	if needBin || needUnit {
		_ = runSystemctl("daemon-reload")
	}
	return svc, nil
}

// pushSetupToLinkedForeign sends the fresh Iran setup bundle to the foreign
// server that was linked before the setup (old PeerConfig still has the peer's
// URL and the OLD secret: the new token is inside the bundle and the foreign
// side only accepts the request with the secret it currently knows).
func pushSetupToLinkedForeign(old PeerConfig, bundle string) (string, error) {
	old.PeerSecret = strings.TrimSpace(old.PeerSecret)
	old.PeerURL = strings.TrimSpace(old.PeerURL)
	if old.PeerSecret == "" || (old.PeerURL == "" && strings.TrimSpace(old.InternalIP) == "") {
		return "", errors.New("this server is not linked to a foreign server")
	}
	payload, err := json.Marshal(map[string]string{
		"bundle": bundle,
		"hint":   "iran-setup",
		"msg":    "the Iran server was set up again; this server's setup is applied automatically",
	})
	if err != nil {
		return "", err
	}
	urls := peerOrderURLs(peerTargetURLs(old, "/api/peer/setup-foreign"))
	if len(urls) == 0 {
		return "", errors.New("no foreign server address is known")
	}
	cc := old
	tr := &http.Transport{
		DialContext:     (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
		TLSClientConfig: peerTLSConfig(&cc),
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: installerTimeout + 3*time.Minute}
	var lastErr error
	for _, u := range urls {
		req, err := http.NewRequest("POST", u, bytes.NewReader(payload))
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Peer-Secret", old.PeerSecret)
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 && json.Valid(data) {
			return strings.TrimSpace(string(data)), nil
		}
		lastErr = fmt.Errorf("foreign panel answered HTTP %d: %s", resp.StatusCode, truncateForError(data))
	}
	if lastErr == nil {
		lastErr = errors.New("the linked foreign server did not answer")
	}
	return "", lastErr
}

// POST /api/peer/prepare-engine: install what is missing for `engine` on this
// server while the current tunnel stays up. Called by the swapping side before
// it asks this server to switch engines.
func handlePeerPrepareEngine(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Engine string `json:"engine"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req); err != nil {
		writeAPIError(w, r, "E-ACTION-01", "invalid request json")
		return
	}
	eng := normalizeTunnelEngineName(req.Engine)
	if eng == "" || strings.TrimSpace(req.Engine) == "" {
		writeAPIError(w, r, "E-ACTION-01", "engine must be frp or backhaul")
		return
	}
	// Backhaul needs a license on both servers (as before: a server already
	// running Backhaul keeps working without one).
	if eng == "backhaul" && backhaulLocked(eng) && proRequired(w, r, proBackhaul, "Backhaul") {
		return
	}
	svc, err := prepareEngineLocal(eng)
	if err != nil {
		log.Printf("[peer prepare-engine] %v", err)
		writeAPIError(w, r, "E-ENGINE-01", err.Error())
		return
	}
	markPeerSeen()
	writeJSON(w, map[string]any{"status": "ok", "engine": eng, "service": svc})
}

// POST /api/peer/setup-foreign: the Iran server pushes its new setup bundle to
// this linked foreign server, which applies it itself (same steps as pasting
// the bundle on Setup). Older panels answer 404 and the Iran side tells the
// user to paste the bundle manually.
func handlePeerSetupForeign(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Bundle string `json:"bundle"`
		Hint   string `json:"hint,omitempty"`
		Msg    string `json:"msg,omitempty"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		writeAPIError(w, r, "E-SETUP-01", "")
		return
	}
	body.Bundle = strings.TrimSpace(body.Bundle)
	if body.Bundle == "" || !isBundle(body.Bundle) {
		writeAPIError(w, r, "E-SETUP-08", "bad setup bundle")
		return
	}
	if len(body.Bundle) > maxBundleLen {
		writeAPIError(w, r, "E-SETUP-09", "")
		return
	}
	b, err := ParseBundle(body.Bundle)
	if err != nil {
		writeAPIError(w, r, "E-SETUP-08", "bad setup bundle: "+err.Error())
		return
	}
	if (b.Engine == "backhaul" || b.Engine == "gre-backhaul") && proRequired(w, r, proBackhaul, "Backhaul") {
		return
	}
	if localIsIranSide() {
		writeAPIError(w, r, "E-SETUP-02", "this server is the Iran side; setup-foreign only runs on a foreign server")
		return
	}
	// Same gates as a pasted bundle on /api/setup (only the first tunnel is
	// replaced here; extra hubs this server serves stay as they are).
	if hubs := readJoinedHubs(); len(hubs) > 0 {
		if !hasFirstTunnel(localStatus()) && proRequired(w, r, "cluster", "Serving several Iran hubs") {
			return
		}
		for _, h := range hubs {
			if h.IranPub == b.IranPub {
				writeAPIError(w, r, "E-PEER-08", "this server already serves the Iran hub "+h.IranPub+" ("+h.Name+")")
				return
			}
		}
	}
	localPub := detectPublicIP()
	if net.ParseIP(localPub) == nil {
		localPub = savedPublicIP()
	}
	if net.ParseIP(localPub) == nil {
		writeAPIError(w, r, "E-SETUP-03", "could not detect this server's public IP")
		return
	}
	if b.Engine != "backhaul" && !isV4(localPub) {
		writeAPIError(w, r, "E-SETUP-04", "a tunnel over GRE needs the IPv4 addresses of both servers; for IPv6 use Backhaul without GRE")
		return
	}
	ports := b.Ports
	rawPorts := b.RawPorts
	if len(ports) == 0 && len(rawPorts) > 0 {
		ports = extractNumericPorts(rawPorts)
	}
	if len(rawPorts) == 0 && len(ports) > 0 {
		for _, p := range ports {
			rawPorts = append(rawPorts, fmt.Sprintf("%d", p))
		}
	}
	if len(ports) == 0 && len(rawPorts) == 0 {
		writeAPIError(w, r, "E-SETUP-10", "")
		return
	}

	req := setupRequest{
		Role:       "foreign",
		Engine:     b.Engine,
		Transport:  b.Transport,
		AcceptUDP:  b.UDP,
		UDPPort:    b.UDPPort,
		LocalPub:   localPub,
		LocalGre:   b.ForeignGre,
		PeerGre:    b.IranGre,
		RemotePub:  b.IranPub,
		FrpPort:    b.FrpPort,
		Token:      b.Token,
		OrigBundle: body.Bundle,
		Force:      true,
		Dial:       localDialMode(),
	}
	if b.Engine == "" || b.Engine == "frp" {
		// The bundle does not carry the foreign side's performance options;
		// keep what this server already uses instead of resetting them to off.
		pc := loadPerfConfig()
		req.UseEncryption, req.UseCompression, req.ProxyProtocol = pc.ProxyEncryption, pc.ProxyCompression, pc.ProxyProtocol
	}
	applyBundle(&req, b)
	req.Role = "foreign"
	req.LocalPub = localPub
	req.OrigBundle = body.Bundle
	req.Force = true

	_, _, steps, err := runInstaller(req, ports, rawPorts)
	if err != nil {
		code := "E-INSTALL-02"
		if strings.Contains(err.Error(), "not found") {
			code = "E-INSTALL-01"
		}
		info := errCatalog[code]
		recordError(code, r.Method+" "+r.URL.Path, err.Error())
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(info.Status)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error_code": code,
			"error":      err.Error(),
			"hint":       info.Hint,
			"steps":      steps,
		})
		return
	}
	finishForeignSetup(req)
	firstTunnelSave(firstTunnelRec{Side: "foreign", LocalPub: req.LocalPub, RemotePub: req.RemotePub,
		LocalGre: req.LocalGre, PeerGre: req.PeerGre, Engine: req.Engine})
	if req.Name != "" {
		_ = setLinkName("main", req.Name)
	}
	log.Printf("[peer setup] foreign setup applied from Iran (%s/%s) hint=%q", req.Engine, req.Transport, body.Hint)
	writeJSON(w, map[string]any{"status": "ok", "steps": steps, "hint": body.Hint, "msg": body.Msg})
}
