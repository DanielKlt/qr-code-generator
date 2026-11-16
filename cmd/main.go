// Command qr-code-generator serves a web UI and HTTP API for QR codes with overlays
// ("SCAN ME", "WATCH ME", …), and renders them on the command line.
//
//	qr-code-generator serve    [--addr :8080]
//	qr-code-generator generate --data https://example.com --overlay watch-me -o qr.png
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/danielklt/qr-code-generator/internal/qr"
	"github.com/danielklt/qr-code-generator/internal/server"
)

func main() {
	args := os.Args[1:]
	cmd := "serve"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve(args)
	case "generate", "gen":
		err = generate(args, os.Stdout)
	case "help", "-h", "--help":
		usage()
		return
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `Usage:
  qr-code-generator serve    [--addr :8080]                 web UI and HTTP API
  qr-code-generator generate --data <text> [-o file] ...    write a QR code (see generate -h)
`)
}

func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := fs.String("addr", envOr("LISTEN_ADDR", ":8080"), "listen address (env LISTEN_ADDR)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	srv := &http.Server{
		Addr:              *addr,
		Handler:           server.New(log),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errc := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", *addr)
		errc <- srv.ListenAndServe()
	}()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

func generate(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("generate", flag.ContinueOnError)
	var o qr.Options
	var out, logo string
	margin := fs.Int("margin", qr.DefaultMargin, "quiet zone in modules")
	fs.StringVar(&o.Content, "data", "", "text or URL to encode (required)")
	fs.StringVar(&out, "o", "-", "output file; .svg writes SVG, '-' writes PNG to stdout")
	fs.StringVar(&o.Format, "format", "", "png or svg (default: from -o extension)")
	fs.IntVar(&o.Size, "size", qr.DefaultSize, "code width in px incl. quiet zone (frames add to it)")
	fs.StringVar(&o.Level, "level", "", "error correction L, M, Q, H (default M; H with icon or badge)")
	fs.StringVar(&o.Overlay, "overlay", "", "preset: "+presetIDs())
	fs.StringVar(&o.Label, "label", "", "label text (overrides the preset)")
	fs.StringVar(&o.Frame, "frame", "", "frame: "+strings.Join(qr.Frames, ", "))
	fs.StringVar(&o.Icon, "icon", "", "centre icon: "+strings.Join(qr.Icons[:len(qr.Icons)-1], ", "))
	fs.StringVar(&logo, "logo", "", "PNG/JPEG logo for the centre")
	fs.StringVar(&o.Style, "style", "", "modules: "+strings.Join(qr.Styles, ", "))
	fs.StringVar(&o.FG, "fg", "", "module colour (#rrggbb, default black)")
	fs.StringVar(&o.BG, "bg", "", "background colour (#rrggbb or transparent, default white)")
	fs.StringVar(&o.FrameColor, "frame-color", "", "frame/icon colour (default fg)")
	fs.StringVar(&o.TextColor, "text-color", "", "label colour (default bg)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	o.Margin = margin
	if o.Format == "" && strings.EqualFold(filepath.Ext(out), ".svg") {
		o.Format = qr.FormatSVG
	}
	if logo != "" {
		f, err := os.Open(logo)
		if err != nil {
			return err
		}
		img, _, err := image.Decode(f)
		f.Close()
		if err != nil {
			return fmt.Errorf("logo: %w", err)
		}
		o.Logo = img
	}
	res, err := qr.Render(o)
	if err != nil {
		return err
	}
	if out == "-" {
		_, err = stdout.Write(res.Data)
		return err
	}
	if err := os.WriteFile(out, res.Data, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "wrote %s (%dx%d)\n", out, res.Width, res.Height)
	return nil
}

func presetIDs() string {
	ids := make([]string, len(qr.Presets))
	for i, p := range qr.Presets {
		ids[i] = p.ID
	}
	return strings.Join(ids, ", ")
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
