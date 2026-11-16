// Package server is the HTTP API and web UI.
package server

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // logo formats
	_ "image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/danielklt/qr-code-generator/internal/qr"
)

//go:embed web
var webFS embed.FS

const (
	maxLogoBytes  = 2 << 20
	maxLogoPixels = 4096 * 4096
	maxBodyBytes  = maxLogoBytes + 64<<10
	// Concurrent renders; a 2048 px code with frame needs ~40 MB while drawing.
	maxConcurrent = 4
)

// New returns the HTTP handler.
func New(log *slog.Logger) http.Handler {
	s := &server{log: log, sem: make(chan struct{}, maxConcurrent)}
	static, _ := fs.Sub(webFS, "web")
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(static))
	mux.HandleFunc("GET /api/qr", s.qr)
	mux.HandleFunc("POST /api/qr", s.qr)
	mux.HandleFunc("GET /api/options", s.options)
	mux.HandleFunc("GET /healthz", ok)
	mux.HandleFunc("GET /readyz", ok)
	return s.middleware(mux)
}

type server struct {
	log *slog.Logger
	sem chan struct{}
}

func ok(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, "ok\n")
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (s *server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy",
			"default-src 'self'; img-src 'self' blob: data:; style-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		start := time.Now()
		next.ServeHTTP(rec, r)
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			return
		}
		s.log.Info("request", "method", r.Method, "path", r.URL.Path, "status", rec.status,
			"duration_ms", time.Since(start).Milliseconds())
	})
}

func (s *server) options(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"presets": qr.Presets,
		"frames":  qr.Frames,
		"styles":  qr.Styles,
		"icons":   qr.Icons,
		"levels":  qr.Levels,
		"limits": map[string]int{
			"minSize": qr.MinSize, "maxSize": qr.MaxSize, "defaultSize": qr.DefaultSize,
			"maxContent": qr.MaxContentLen, "maxLabel": qr.MaxLabelLen, "maxMargin": qr.MaxMargin,
			"maxLogoBytes": maxLogoBytes,
		},
	})
}

// qr renders a code from query parameters (GET) or a form (POST, multipart for a logo).
func (s *server) qr(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		if err := r.ParseMultipartForm(maxBodyBytes); err != nil && !errors.Is(err, http.ErrNotMultipart) {
			s.fail(w, http.StatusBadRequest, fmt.Errorf("invalid form: %w", err))
			return
		}
		if r.MultipartForm == nil {
			if err := r.ParseForm(); err != nil {
				s.fail(w, http.StatusBadRequest, fmt.Errorf("invalid form: %w", err))
				return
			}
		}
	}
	o, err := optionsFromForm(r)
	if err != nil {
		s.fail(w, http.StatusBadRequest, err)
		return
	}

	select {
	case s.sem <- struct{}{}:
		defer func() { <-s.sem }()
	case <-r.Context().Done():
		return
	}
	res, err := qr.Render(o)
	if err != nil {
		code := http.StatusInternalServerError
		if qr.IsValidation(err) {
			code = http.StatusBadRequest
		}
		s.fail(w, code, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", res.ContentType)
	h.Set("Content-Length", strconv.Itoa(len(res.Data)))
	h.Set("Cache-Control", "no-store")
	if r.FormValue("download") != "" {
		ext := "png"
		if res.ContentType == "image/svg+xml" {
			ext = "svg"
		}
		h.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="qr-code.%s"`, ext))
	}
	if res.ContentType == "image/svg+xml" {
		// The SVG has no scripts or links, but make sure it can't run any if opened directly.
		h.Set("Content-Security-Policy", "default-src 'none'; img-src data:; style-src 'unsafe-inline'")
	}
	_, _ = w.Write(res.Data)
}

func optionsFromForm(r *http.Request) (qr.Options, error) {
	f := r.FormValue
	o := qr.Options{
		Content:    f("data"),
		Level:      f("level"),
		Format:     f("format"),
		FG:         f("fg"),
		BG:         f("bg"),
		FrameColor: f("frame_color"),
		TextColor:  f("text_color"),
		Style:      f("style"),
		Overlay:    f("overlay"),
		Frame:      f("frame"),
		Label:      f("label"),
		Icon:       f("icon"),
	}
	if v := f("size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return o, fmt.Errorf("size: %q is not a number", v)
		}
		o.Size = n
	}
	if v := f("margin"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return o, fmt.Errorf("margin: %q is not a number", v)
		}
		o.Margin = &n
	}
	if r.MultipartForm != nil {
		if fhs := r.MultipartForm.File["logo"]; len(fhs) > 0 && fhs[0].Size > 0 {
			if fhs[0].Size > maxLogoBytes {
				return o, fmt.Errorf("logo is larger than %d MB", maxLogoBytes>>20)
			}
			file, err := fhs[0].Open()
			if err != nil {
				return o, err
			}
			defer file.Close()
			data, err := io.ReadAll(io.LimitReader(file, maxLogoBytes+1))
			if err != nil {
				return o, err
			}
			img, err := decodeLogo(data)
			if err != nil {
				return o, err
			}
			o.Logo = img
		}
	}
	return o, nil
}

// decodeLogo decodes a PNG, JPEG or GIF, refusing huge dimensions before allocating them.
func decodeLogo(data []byte) (image.Image, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("logo must be a PNG, JPEG or GIF image")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > maxLogoPixels {
		return nil, errors.New("logo dimensions are too large (max 4096x4096)")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("logo must be a PNG, JPEG or GIF image")
	}
	return img, nil
}

func (s *server) fail(w http.ResponseWriter, code int, err error) {
	if code >= 500 {
		s.log.Error("render failed", "err", err)
		err = errors.New("internal error")
	}
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
