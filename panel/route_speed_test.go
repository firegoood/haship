package main

import (
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestChooseDialVerdict(t *testing.T) {
	cases := []struct {
		name                   string
		faster, active, mode   string
		fasterScore, curScore  float64
		fresh                  bool
		want                   string
	}{
		{"running tunnel keeps active without 1.5x gain", "public", "gre", "auto", 100, 80, false, "gre"},
		{"running tunnel moves on clear gain", "public", "gre", "auto", 130, 80, false, "public"},
		{"fresh tunnel takes faster at once", "public", "gre", "auto", 90, 80, true, "public"},
		{"manual route records faster without moving shell", "public", "gre", "gre", 90, 80, false, "public"},
		{"already on faster stays", "gre", "gre", "auto", 100, 80, false, "gre"},
		{"unknown active takes faster", "public", "other", "auto", 81, 80, false, "public"},
		{"no measurement", "", "gre", "auto", 0, 0, false, ""},
	}
	for _, c := range cases {
		got := chooseDialVerdict(c.faster, c.active, c.mode, c.fasterScore, c.curScore, c.fresh)
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestPickFasterDialSide(t *testing.T) {
	gre := dialSpeedSide{OK: true, DownMbps: 10, UpMbps: 2, RTTMs: 30}
	pub := dialSpeedSide{OK: true, DownMbps: 4, UpMbps: 1, RTTMs: 20}
	if got := pickFasterDialSide(gre, pub); got != "gre" {
		t.Errorf("expected gre, got %q", got)
	}
	if got := pickFasterDialSide(dialSpeedSide{OK: false, Error: "no"}, pub); got != "public" {
		t.Errorf("failed gre should pick public, got %q", got)
	}
	if got := pickFasterDialSide(gre, dialSpeedSide{OK: false}); got != "gre" {
		t.Errorf("failed public should pick gre, got %q", got)
	}
	a := dialSpeedSide{OK: true, DownMbps: 5, UpMbps: 5, RTTMs: 40}
	b := dialSpeedSide{OK: true, DownMbps: 5, UpMbps: 5, RTTMs: 15}
	if got := pickFasterDialSide(a, b); got != "public" {
		t.Errorf("equal score should use lower RTT, got %q", got)
	}
}

func TestDialSpeedDue(t *testing.T) {
	now := time.Now()
	if !dialSpeedDue(now, nil) {
		t.Error("first run must be due")
	}
	if dialSpeedDue(now, &dialSpeedResult{AtUnix: now.Add(-23 * time.Hour).Unix()}) {
		t.Error("23h old test must not be due")
	}
	if !dialSpeedDue(now, &dialSpeedResult{AtUnix: now.Add(-25 * time.Hour).Unix()}) {
		t.Error("25h old test must be due")
	}
	if !dialSpeedDue(now, &dialSpeedResult{}) {
		t.Error("result without timestamp must be due")
	}
}

func TestDialSpeedTargets(t *testing.T) {
	st := map[string]any{"available": true, "gre": "10.10.10.2", "public": "203.0.113.7"}
	c := PeerConfig{PeerSecret: "tok", InternalIP: "10.10.10.2", InternalPort: 9001, PeerURL: "http://198.51.100.9:7777"}
	targets := dialSpeedTargets(st, c)
	if len(targets) != 4 {
		t.Fatalf("expected 4 targets (2 ports x 2 sides), got %d: %+v", len(targets), targets)
	}
	seen := map[string]bool{}
	for _, tg := range targets {
		seen[tg.Base] = true
	}
	for _, want := range []string{
		"http://10.10.10.2:7777" + peerRoutePrefix, "http://203.0.113.7:7777" + peerRoutePrefix,
		"http://10.10.10.2:9001" + peerRoutePrefix, "http://203.0.113.7:9001" + peerRoutePrefix,
	} {
		if !seen[want] {
			t.Errorf("missing target %s in %+v", want, targets)
		}
	}
}

func TestHandlePeerSpeedEndpoints(t *testing.T) {
	rr := httptest.NewRecorder()
	handlePeerSpeed(rr, httptest.NewRequest("GET", "/_hp/api/peer/speed?op=ping", nil))
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), `"status":"ok"`) {
		t.Fatalf("ping: %d %s", rr.Code, rr.Body.String())
	}

	rr = httptest.NewRecorder()
	handlePeerSpeed(rr, httptest.NewRequest("GET", "/_hp/api/peer/speed?op=download&bytes=4096", nil))
	if rr.Code != 200 || rr.Body.Len() != 4096 {
		t.Fatalf("download: %d len=%d", rr.Code, rr.Body.Len())
	}

	rr = httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/_hp/api/peer/speed?op=upload", strings.NewReader(strings.Repeat("x", 2048)))
	handlePeerSpeed(rr, req)
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), `"bytes":2048`) {
		t.Fatalf("upload: %d %s", rr.Code, rr.Body.String())
	}
}

func TestParseShellDialResult(t *testing.T) {
	if v, ok := parseShellDialResult("noise\nresult=moved\n"); !ok || v != "moved" {
		t.Fatalf("got %q %v", v, ok)
	}
	if v, ok := parseShellDialResult("result=reverted\n"); !ok || v != "reverted" {
		t.Fatalf("got %q %v", v, ok)
	}
	if v, ok := parseShellDialResult("result=\n"); !ok || v != "" {
		t.Fatalf("empty result must be seen but empty: %q %v", v, ok)
	}
	if v, ok := parseShellDialResult("nothing here"); ok || v != "" {
		t.Fatalf("no result line: %q %v", v, ok)
	}
}

func TestDialSpeedResultPersistence(t *testing.T) {
	t.Cleanup(func() { _ = os.Remove(dialSpeedPath()) })
	r := &dialSpeedResult{At: "2026-01-01 00:00:00", AtUnix: 1767225600,
		Gre: dialSpeedSide{OK: true, DownMbps: 12.5, UpMbps: 4.2, RTTMs: 31.5}, Faster: "gre", Applied: "same"}
	saveDialSpeed(r)
	got := loadDialSpeed()
	if got == nil || got.AtUnix != r.AtUnix || !got.Gre.OK || got.Gre.DownMbps != 12.5 || got.Applied != "same" {
		t.Fatalf("round trip mismatch: %+v", got)
	}
}
