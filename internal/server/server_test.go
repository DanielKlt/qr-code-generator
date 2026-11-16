package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func newServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(New(slog.New(slog.NewTextHandler(io.Discard, nil))))
	t.Cleanup(srv.Close)
	return srv
}

func get(t *testing.T, u string) (*http.Response, []byte) {
	t.Helper()
	res, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res, body
}

func TestQRGet(t *testing.T) {
	srv := newServer(t)
	q := url.Values{"data": {"https://example.com"}, "overlay": {"watch-me"}, "size": {"300"}}
	res, body := get(t, srv.URL+"/api/qr?"+q.Encode())
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", res.StatusCode, body)
	}
	if ct := res.Header.Get("Content-Type"); ct != "image/png" {
		t.Errorf("content type %q", ct)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width < 300 {
		t.Errorf("width %d", cfg.Width)
	}

	q.Set("format", "svg")
	q.Set("download", "1")
	res, body = get(t, srv.URL+"/api/qr?"+q.Encode())
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("svg: %d %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	if !bytes.Contains(body, []byte("<svg")) {
		t.Error("not an SVG")
	}
	if cd := res.Header.Get("Content-Disposition"); !strings.Contains(cd, "qr-code.svg") {
		t.Errorf("content disposition %q", cd)
	}
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") {
		t.Errorf("svg csp %q", csp)
	}
}

func TestQRErrors(t *testing.T) {
	srv := newServer(t)
	for name, q := range map[string]string{
		"no data":      "",
		"bad size":     "data=x&size=abc",
		"size range":   "data=x&size=5",
		"bad margin":   "data=x&margin=x",
		"bad overlay":  "data=x&overlay=nope",
		"bad colour":   "data=x&fg=nope",
		"low contrast": "data=x&fg=%23ffffff&bg=%23fefefe",
	} {
		t.Run(name, func(t *testing.T) {
			res, body := get(t, srv.URL+"/api/qr?"+q)
			if res.StatusCode != http.StatusBadRequest {
				t.Fatalf("status %d, want 400", res.StatusCode)
			}
			var e map[string]string
			if err := json.Unmarshal(body, &e); err != nil || e["error"] == "" {
				t.Fatalf("want JSON error, got %s", body)
			}
		})
	}
}

func multipartBody(t *testing.T, fields map[string]string, logo []byte) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	if logo != nil {
		fw, _ := mw.CreateFormFile("logo", "logo.png")
		_, _ = fw.Write(logo)
	}
	_ = mw.Close()
	return &buf, mw.FormDataContentType()
}

func TestQRPostWithLogo(t *testing.T) {
	srv := newServer(t)
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	img.Set(1, 1, color.Black)
	var logo bytes.Buffer
	_ = png.Encode(&logo, img)

	body, ct := multipartBody(t, map[string]string{"data": "https://example.com", "overlay": "scan-me"}, logo.Bytes())
	res, err := http.Post(srv.URL+"/api/qr", ct, body)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "image/png" {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("status %d: %s", res.StatusCode, b)
	}

	// Not an image
	body, ct = multipartBody(t, map[string]string{"data": "x"}, []byte("<svg onload=alert(1)>"))
	res2, err := http.Post(srv.URL+"/api/qr", ct, body)
	if err != nil {
		t.Fatal(err)
	}
	res2.Body.Close()
	if res2.StatusCode != http.StatusBadRequest {
		t.Errorf("bad logo: status %d, want 400", res2.StatusCode)
	}

	// URL-encoded form works too
	res3, err := http.PostForm(srv.URL+"/api/qr", url.Values{"data": {"x"}, "format": {"svg"}})
	if err != nil {
		t.Fatal(err)
	}
	res3.Body.Close()
	if res3.StatusCode != http.StatusOK || res3.Header.Get("Content-Type") != "image/svg+xml" {
		t.Errorf("form post: %d %q", res3.StatusCode, res3.Header.Get("Content-Type"))
	}
}

func TestBodyLimit(t *testing.T) {
	srv := newServer(t)
	body, ct := multipartBody(t, map[string]string{"data": "x"}, bytes.Repeat([]byte{0}, maxBodyBytes+1))
	res, err := http.Post(srv.URL+"/api/qr", ct, body)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Errorf("status %d, want 400", res.StatusCode)
	}
}

func TestUIAndHealth(t *testing.T) {
	srv := newServer(t)
	res, body := get(t, srv.URL+"/")
	if res.StatusCode != http.StatusOK || !bytes.Contains(body, []byte("QR Code Generator")) {
		t.Fatalf("index: %d", res.StatusCode)
	}
	for _, h := range []string{"Content-Security-Policy", "X-Content-Type-Options", "X-Frame-Options"} {
		if res.Header.Get(h) == "" {
			t.Errorf("missing header %s", h)
		}
	}
	for _, p := range []string{"/app.js", "/style.css", "/healthz", "/readyz"} {
		if res, _ := get(t, srv.URL+p); res.StatusCode != http.StatusOK {
			t.Errorf("%s: %d", p, res.StatusCode)
		}
	}
	res, body = get(t, srv.URL+"/api/options")
	var opts struct {
		Presets []struct{ ID string } `json:"presets"`
		Frames  []string              `json:"frames"`
	}
	if err := json.Unmarshal(body, &opts); err != nil || len(opts.Presets) < 3 || len(opts.Frames) == 0 {
		t.Fatalf("options: %d %s", res.StatusCode, body)
	}
}
