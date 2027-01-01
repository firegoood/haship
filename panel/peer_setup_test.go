package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalDialMode(t *testing.T) {
	old := frpDir
	frpDir = t.TempDir()
	t.Cleanup(func() { frpDir = old })
	if got := localDialMode(); got != "auto" {
		t.Fatalf("without dial.env got %q, want auto", got)
	}
	if err := os.WriteFile(filepath.Join(frpDir, "dial.env"), []byte("DIAL_MODE=public\nDIAL_KIND=frp\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := localDialMode(); got != "public" {
		t.Fatalf("with public dial.env got %q, want public", got)
	}
}

func TestNormalizeTunnelEngineName(t *testing.T) {
	cases := map[string]string{
		"":             "frp",
		"frp":          "frp",
		"FRP":          "frp",
		"backhaul":     "backhaul",
		"gre-backhaul": "backhaul",
		"bagher":       "",
	}
	for in, want := range cases {
		if got := normalizeTunnelEngineName(in); got != want {
			t.Errorf("normalizeTunnelEngineName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPrepareEngineLocalCreatesMissingUnit(t *testing.T) {
	engineLab(t, []string{"frps", "frpc"}, nil)
	svc, err := prepareEngineLocal("frp")
	if err != nil {
		t.Fatalf("prepareEngineLocal: %v", err)
	}
	if svc != "frps" && svc != "frpc" {
		t.Fatalf("unexpected service %q", svc)
	}
	unitPath := filepath.Join(engineUnitDir, svc+".service")
	data, err := os.ReadFile(unitPath)
	if err != nil {
		t.Fatalf("unit not created: %v", err)
	}
	u := string(data)
	if !strings.Contains(u, "ExecStart=") || !strings.Contains(u, svc) {
		t.Errorf("unexpected unit content:\n%s", u)
	}
	if !strings.Contains(u, "Restart=always") || !strings.Contains(u, "StartLimitIntervalSec=0") {
		t.Errorf("unit missing standard settings:\n%s", u)
	}
}

func TestPrepareEngineLocalRejectsUnknown(t *testing.T) {
	if _, err := prepareEngineLocal("bagher"); err == nil {
		t.Fatal("expected error for unknown engine")
	}
}

func TestHandlePeerPrepareEngineValidation(t *testing.T) {
	rr := httptest.NewRecorder()
	handlePeerPrepareEngine(rr, httptest.NewRequest("POST", "/api/peer/prepare-engine", strings.NewReader("{")))
	if rr.Code != 400 || !strings.Contains(rr.Body.String(), "E-ACTION-01") {
		t.Fatalf("bad json: %d %s", rr.Code, rr.Body.String())
	}
	for _, body := range []string{`{}`, `{"engine":""}`, `{"engine":"bagher"}`} {
		rr = httptest.NewRecorder()
		handlePeerPrepareEngine(rr, httptest.NewRequest("POST", "/api/peer/prepare-engine", strings.NewReader(body)))
		if rr.Code != 400 || !strings.Contains(rr.Body.String(), "E-ACTION-01") {
			t.Errorf("%s: %d %s", body, rr.Code, rr.Body.String())
		}
	}
}

func TestHandlePeerSetupForeignValidation(t *testing.T) {
	rr := httptest.NewRecorder()
	handlePeerSetupForeign(rr, httptest.NewRequest("POST", "/api/peer/setup-foreign", strings.NewReader("{")))
	if rr.Code != 400 || !strings.Contains(rr.Body.String(), "E-SETUP-01") {
		t.Fatalf("bad json: %d %s", rr.Code, rr.Body.String())
	}
	for _, body := range []string{`{}`, `{"bundle":"not-a-bundle"}`, `{"bundle":"bh1_bad"}`} {
		rr = httptest.NewRecorder()
		handlePeerSetupForeign(rr, httptest.NewRequest("POST", "/api/peer/setup-foreign", strings.NewReader(body)))
		if rr.Code != 400 || !strings.Contains(rr.Body.String(), "E-SETUP-08") {
			t.Errorf("%s: %d %s", body, rr.Code, rr.Body.String())
		}
	}
}

func TestPushSetupToLinkedForeignNeedsLink(t *testing.T) {
	if _, err := pushSetupToLinkedForeign(PeerConfig{}, "hsh1_x"); err == nil {
		t.Fatal("expected error for unlinked peer config")
	}
}
