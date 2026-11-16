package main

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerateStdout(t *testing.T) {
	var out bytes.Buffer
	if err := generate([]string{"--data", "https://example.com", "--overlay", "watch-me", "--size", "256"}, &out); err != nil {
		t.Fatal(err)
	}
	if _, err := png.DecodeConfig(&out); err != nil {
		t.Fatalf("not a PNG: %v", err)
	}
}

func TestGenerateSVGFile(t *testing.T) {
	f := filepath.Join(t.TempDir(), "qr.svg")
	if err := generate([]string{"--data", "hi", "--label", "SCAN ME", "-o", f}, nil); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "<svg") {
		t.Error("expected SVG from .svg extension")
	}
}

func TestGenerateErrors(t *testing.T) {
	if err := generate([]string{"--overlay", "scan-me"}, &bytes.Buffer{}); err == nil {
		t.Error("expected error without --data")
	}
	if err := generate([]string{"--data", "x", "--logo", "/does/not/exist.png"}, &bytes.Buffer{}); err == nil {
		t.Error("expected error for missing logo")
	}
}
