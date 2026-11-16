package qr

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"
	"testing"

	"github.com/makiuchi-d/gozxing"
	gozxingqr "github.com/makiuchi-d/gozxing/qrcode"
)

const url = "https://example.com/some/path?with=query&and=more"

// decode scans a PNG like a phone would and returns the content.
func decode(t *testing.T, data []byte) string {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("png decode: %v", err)
	}
	// Flatten onto white: scanners see transparent pixels as the paper behind them.
	flat := image.NewRGBA(img.Bounds())
	draw.Draw(flat, flat.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), img, img.Bounds().Min, draw.Over)
	bmp, err := gozxing.NewBinaryBitmapFromImage(flat)
	if err != nil {
		t.Fatalf("bitmap: %v", err)
	}
	hints := map[gozxing.DecodeHintType]any{gozxing.DecodeHintType_TRY_HARDER: true}
	res, err := gozxingqr.NewQRCodeReader().Decode(bmp, hints)
	if err != nil {
		t.Fatalf("not scannable: %v", err)
	}
	return res.GetText()
}

func intp(i int) *int { return &i }

// Every preset, frame, style and icon must still scan.
func TestRenderedCodesScan(t *testing.T) {
	var cases []Options
	for _, p := range Presets {
		for _, st := range Styles {
			cases = append(cases, Options{Overlay: p.ID, Style: st})
		}
	}
	for _, f := range Frames {
		cases = append(cases, Options{Label: "SCAN ME", Frame: f})
	}
	for _, ic := range Icons[:len(Icons)-1] {
		cases = append(cases, Options{Icon: ic, Style: StyleRounded})
	}
	cases = append(cases,
		Options{Overlay: "watch-me", FG: "#b91c1c", BG: "#fff7ed", FrameColor: "#7f1d1d", TextColor: "#fde68a"},
		Options{Overlay: "scan-me", BG: "transparent"},
		Options{Overlay: "watch-me", Size: MinSize, Margin: intp(1)},
		Options{Label: "PLEASE SCAN THIS CODE RIGHT NOW", Frame: FrameBubble},
		Options{Overlay: "wifi", Logo: testLogo()},
	)
	for _, o := range cases {
		name := fmt.Sprintf("%s/%s/%s/%s/%s", o.Overlay, o.Frame, o.Style, o.Icon, o.BG)
		t.Run(name, func(t *testing.T) {
			o.Content = url
			if o.Size == 0 {
				o.Size = 300 // keeps the decoder fast
			}
			res, err := Render(o)
			if err != nil {
				t.Fatal(err)
			}
			if got := decode(t, res.Data); got != url {
				t.Fatalf("decoded %q, want %q", got, url)
			}
		})
	}
}

func TestFramesGrowCanvas(t *testing.T) {
	plain, err := Render(Options{Content: url, Size: 400})
	if err != nil {
		t.Fatal(err)
	}
	if plain.Width != 400 || plain.Height != 400 {
		t.Fatalf("plain = %dx%d, want 400x400", plain.Width, plain.Height)
	}
	for _, f := range []string{FrameBottom, FrameTop, FrameBubble} {
		res, err := Render(Options{Content: url, Size: 400, Label: "SCAN ME", Frame: f})
		if err != nil {
			t.Fatal(err)
		}
		if res.Height <= res.Width || res.Width < 400 {
			t.Errorf("%s: %dx%d, want taller than wide and >= 400 wide", f, res.Width, res.Height)
		}
		img, err := png.DecodeConfig(bytes.NewReader(res.Data))
		if err != nil || img.Width != res.Width || img.Height != res.Height {
			t.Errorf("%s: PNG is %dx%d (%v), result says %dx%d", f, img.Width, img.Height, err, res.Width, res.Height)
		}
	}
}

// The label must be visible: frame pixels in frame colour, label pixels in text colour,
// and with a transparent background the code area must really be transparent.
func TestLabelIsVisible(t *testing.T) {
	frame := color.NRGBA{0x12, 0x34, 0x56, 0xff}
	text := color.NRGBA{0xff, 0xee, 0x00, 0xff}
	for _, f := range []string{FrameBottom, FrameTop, FrameBubble, FrameBadge} {
		for _, bg := range []string{"#ffffff", "transparent"} {
			t.Run(f+"/"+bg, func(t *testing.T) {
				res, err := Render(Options{Content: url, Size: 300, Label: "SCAN ME", Frame: f,
					BG: bg, FrameColor: "#123456", TextColor: "#ffee00"})
				if err != nil {
					t.Fatal(err)
				}
				img, err := png.Decode(bytes.NewReader(res.Data))
				if err != nil {
					t.Fatal(err)
				}
				var nFrame, nText, nClear int
				b := img.Bounds()
				for y := b.Min.Y; y < b.Max.Y; y++ {
					for x := b.Min.X; x < b.Max.X; x++ {
						c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
						switch {
						case c == frame:
							nFrame++
						case c == text:
							nText++
						case c.A == 0:
							nClear++
						}
					}
				}
				total := b.Dx() * b.Dy()
				if nFrame < total/100 || nText < total/500 {
					t.Errorf("frame px %d, text px %d of %d: label not visible", nFrame, nText, total)
				}
				if bg == "transparent" && nClear < total/5 {
					t.Errorf("only %d of %d px transparent", nClear, total)
				}
			})
		}
	}
}

func TestSVG(t *testing.T) {
	res, err := Render(Options{Content: url, Format: "svg", Overlay: "watch-me", Label: `<script>alert(1)</script>`, Logo: testLogo()})
	if err != nil {
		t.Fatal(err)
	}
	if res.ContentType != "image/svg+xml" {
		t.Errorf("content type %q", res.ContentType)
	}
	s := string(res.Data)
	// Labels are glyph outlines: no user text may end up in the document.
	if strings.Contains(s, "script") || strings.Contains(s, "alert") || strings.Contains(s, "example.com") {
		t.Error("SVG contains user input")
	}
	dec := xml.NewDecoder(bytes.NewReader(res.Data))
	var paths, images int
	for {
		tok, err := dec.Token()
		if err != nil {
			if err.Error() == "EOF" {
				break
			}
			t.Fatalf("invalid XML: %v", err)
		}
		if se, ok := tok.(xml.StartElement); ok {
			switch se.Name.Local {
			case "path":
				paths++
			case "image":
				images++
			case "svg", "text":
			default:
				t.Errorf("unexpected element <%s>", se.Name.Local)
			}
		}
	}
	if paths < 3 || images != 1 {
		t.Errorf("paths=%d images=%d", paths, images)
	}
}

func TestPresetsAreConsistent(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range Presets {
		if seen[p.ID] {
			t.Errorf("duplicate preset %s", p.ID)
		}
		seen[p.ID] = true
		o := Options{Content: "x", Overlay: p.ID}
		if _, err := o.normalize(); err != nil {
			t.Errorf("preset %s: %v", p.ID, err)
		}
	}
	for _, id := range []string{"scan-me", "watch-me"} {
		if !seen[id] {
			t.Errorf("missing preset %s", id)
		}
	}
}

func TestNormalize(t *testing.T) {
	r, err := Options{Content: "x", Overlay: "watch-me", Label: "Custom"}.normalize()
	if err != nil {
		t.Fatal(err)
	}
	if r.Label != "Custom" || r.Frame != FrameBottom || r.Icon != IconPlay || r.Level != "H" {
		t.Errorf("preset not applied as defaults: %+v", r)
	}
	r, _ = Options{Content: "x", Label: "Hi"}.normalize()
	if r.Frame != FrameBottom {
		t.Errorf("label without frame should default to bottom, got %s", r.Frame)
	}
	r, _ = Options{Content: "x", Frame: FrameTop}.normalize()
	if r.Frame != FrameNone {
		t.Errorf("frame without label should be none, got %s", r.Frame)
	}
	r, _ = Options{Content: "x", Level: "l"}.normalize()
	if r.Level != "L" || r.Format != FormatPNG || r.Size != DefaultSize || r.margin != DefaultMargin {
		t.Errorf("defaults: %+v", r)
	}
	r, _ = Options{Content: "x", FG: "#abc"}.normalize()
	if r.fg != (color.NRGBA{0xaa, 0xbb, 0xcc, 0xff}) || r.frame != r.fg {
		t.Errorf("short colour: %v frame %v", r.fg, r.frame)
	}
}

func TestValidation(t *testing.T) {
	long := strings.Repeat("a", MaxContentLen+1)
	for name, o := range map[string]Options{
		"empty":          {},
		"too long":       {Content: long},
		"small":          {Content: "x", Size: 10},
		"big":            {Content: "x", Size: MaxSize + 1},
		"margin":         {Content: "x", Margin: intp(-1)},
		"format":         {Content: "x", Format: "gif"},
		"overlay":        {Content: "x", Overlay: "nope"},
		"frame":          {Content: "x", Label: "a", Frame: "nope"},
		"icon":           {Content: "x", Icon: "nope"},
		"logo icon":      {Content: "x", Icon: IconLogo},
		"style":          {Content: "x", Style: "nope"},
		"level":          {Content: "x", Level: "X"},
		"colour":         {Content: "x", FG: "red"},
		"bg colour":      {Content: "x", BG: "#12345"},
		"low contrast":   {Content: "x", FG: "#777777", BG: "#888888"},
		"label":          {Content: "x", Label: strings.Repeat("a", MaxLabelLen+1)},
		"too much for H": {Content: strings.Repeat("ä", 1000), Icon: IconPlay},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Render(o)
			if err == nil {
				t.Fatal("expected an error")
			}
			if !IsValidation(err) {
				t.Fatalf("expected a validation error, got %T %v", err, err)
			}
		})
	}
}

func testLogo() image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, color.NRGBA{uint8(x * 4), 80, uint8(y * 4), 255})
		}
	}
	return img
}
