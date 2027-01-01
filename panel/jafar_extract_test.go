package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func jafarTestBundle(t *testing.T, files []struct {
	name string
	data []byte
}) string {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range files {
		hdr := &tar.Header{Name: f.name, Mode: 0644, Size: int64(len(f.data)), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(f.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "bundle.tar.gz")
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestExtractJafarTarGzLimits(t *testing.T) {
	oldFile, oldTotal := jafarMaxExtractFile, jafarMaxExtractTotal
	defer func() {
		jafarMaxExtractFile, jafarMaxExtractTotal = oldFile, oldTotal
	}()
	jafarMaxExtractFile, jafarMaxExtractTotal = 4, 6

	// Within both limits: two 3-byte files, plus a traversal entry that is skipped.
	okBundle := jafarTestBundle(t, []struct {
		name string
		data []byte
	}{
		{"../evil.sh", []byte("bad")},
		{"bin/a.sh", []byte("abc")},
		{"b.txt", []byte("def")},
	})
	dest := t.TempDir()
	if err := extractJafarTarGz(okBundle, dest); err != nil {
		t.Fatalf("valid bundle failed: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(dest, "bin", "a.sh")); err != nil || string(b) != "abc" {
		t.Fatalf("extracted a.sh: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(dest, "..", "evil.sh")); !os.IsNotExist(err) {
		t.Fatalf("traversal entry was written: %v", err)
	}

	// A single file larger than the per-file cap is refused.
	bigBundle := jafarTestBundle(t, []struct {
		name string
		data []byte
	}{{"big.bin", []byte("12345")}})
	if err := extractJafarTarGz(bigBundle, t.TempDir()); err == nil {
		t.Fatal("oversized single file was accepted")
	}

	// Files within the per-file cap but over the total cap are refused.
	totalBundle := jafarTestBundle(t, []struct {
		name string
		data []byte
	}{
		{"a", []byte("1234")},
		{"b", []byte("1234")},
	})
	if err := extractJafarTarGz(totalBundle, t.TempDir()); err == nil {
		t.Fatal("bundle over total extraction limit was accepted")
	}
}

func TestInstallJafarFailedExtractionLeavesNoResidue(t *testing.T) {
	setupHermeticJafarEnv(t)
	oldFileLimit := jafarMaxExtractFile
	jafarMaxExtractFile = 32
	defer func() { jafarMaxExtractFile = oldFileLimit }()

	if err := os.MkdirAll(jafarDir, 0755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(jafarDir, "old-marker")
	if err := os.WriteFile(marker, []byte("keep"), 0644); err != nil {
		t.Fatal(err)
	}
	bundle := jafarTestBundle(t, []struct {
		name string
		data []byte
	}{
		{"install.sh", []byte("#!/bin/sh\nexit 0\n")},
		{"big.bin", bytes.Repeat([]byte("x"), 64)},
	})
	raw, err := os.ReadFile(bundle)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	jafarBundleChecksums["linux/"+runtime.GOARCH] = hex.EncodeToString(sum[:])

	if _, err := installJafarFromFile(bundle, runtime.GOARCH, "test"); err == nil {
		t.Fatal("oversized bundle was accepted")
	}
	if b, err := os.ReadFile(marker); err != nil || string(b) != "keep" {
		t.Fatalf("existing jafarDir was modified: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(jafarDir, "big.bin")); !os.IsNotExist(err) {
		t.Fatalf("partial file was left in jafarDir: %v", err)
	}
	entries, err := os.ReadDir(filepath.Dir(jafarDir))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".jafar-") {
			t.Fatalf("staging/backup residue left behind: %s", e.Name())
		}
	}
}
