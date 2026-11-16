package qr

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Limits for user input.
const (
	MinSize        = 128
	MaxSize        = 2048
	DefaultSize    = 512
	MaxContentLen  = 2048
	MaxLabelLen    = 32
	MaxMargin      = 16
	DefaultMargin  = 4
	minContrastFor = 2.0
)

// Formats.
const (
	FormatPNG = "png"
	FormatSVG = "svg"
)

// Frames: where the label goes.
const (
	FrameNone   = "none"
	FrameBottom = "bottom" // QR in a coloured frame with the label underneath
	FrameTop    = "top"    // same, label on top
	FrameBubble = "bubble" // label in a speech-bubble pill below the code
	FrameBadge  = "badge"  // label on a plate in the middle of the code
)

// Module styles.
const (
	StyleSquare  = "square"
	StyleRounded = "rounded"
	StyleDots    = "dots"
)

// Center icons.
const (
	IconNone  = "none"
	IconPlay  = "play"
	IconHeart = "heart"
	IconStar  = "star"
	IconWifi  = "wifi"
	IconMusic = "music"
	IconLink  = "link"
	IconLogo  = "logo" // the uploaded Options.Logo
)

var (
	Frames = []string{FrameNone, FrameBottom, FrameTop, FrameBubble, FrameBadge}
	Styles = []string{StyleSquare, StyleRounded, StyleDots}
	Icons  = []string{IconNone, IconPlay, IconHeart, IconStar, IconWifi, IconMusic, IconLink, IconLogo}
	Levels = []string{"L", "M", "Q", "H"}
)

// Preset is a ready-made overlay: a label, a frame and an icon.
type Preset struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Frame string `json:"frame"`
	Icon  string `json:"icon"`
}

// Presets are the overlays offered in the UI and via ?overlay=.
var Presets = []Preset{
	{ID: "none", Label: "", Frame: FrameNone, Icon: IconNone},
	{ID: "scan-me", Label: "SCAN ME", Frame: FrameBottom, Icon: IconNone},
	{ID: "watch-me", Label: "WATCH ME", Frame: FrameBottom, Icon: IconPlay},
	{ID: "listen", Label: "LISTEN", Frame: FrameBottom, Icon: IconMusic},
	{ID: "follow-me", Label: "FOLLOW ME", Frame: FrameBubble, Icon: IconHeart},
	{ID: "rate-us", Label: "RATE US", Frame: FrameBubble, Icon: IconStar},
	{ID: "wifi", Label: "JOIN WIFI", Frame: FrameBottom, Icon: IconWifi},
	{ID: "menu", Label: "MENU", Frame: FrameTop, Icon: IconNone},
	{ID: "open-link", Label: "OPEN LINK", Frame: FrameBottom, Icon: IconLink},
}

// PresetByID returns the preset with the given id.
func PresetByID(id string) (Preset, bool) {
	for _, p := range Presets {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}

// Options describe one QR code. Zero values mean defaults; Normalize fills them in
// and validates everything.
type Options struct {
	Content string
	Size    int    // width of the code incl. quiet zone in px; frames add to it
	Margin  *int   // quiet zone in modules (nil = 4)
	Level   string // error correction L/M/Q/H; raised to H when something covers the centre
	Format  string // png or svg

	FG, BG     string // module and background colour (#rgb / #rrggbb); BG may be "transparent"
	FrameColor string // frame, banner and icon colour (default FG)
	TextColor  string // label colour on the frame (default BG, white if BG is transparent)

	Style   string // square, rounded, dots
	Overlay string // preset id; fills Label/Frame/Icon that are empty
	Frame   string
	Label   string
	Icon    string
	Logo    image.Image // shown in the centre; sets Icon to "logo"
}

// ValidationError is returned for bad user input.
type ValidationError struct{ msg string }

func (e *ValidationError) Error() string { return e.msg }

func invalid(format string, args ...any) error {
	return &ValidationError{msg: fmt.Sprintf(format, args...)}
}

// IsValidation reports whether err is caused by bad input.
func IsValidation(err error) bool {
	var v *ValidationError
	return errors.As(err, &v)
}

// resolved holds validated options with parsed colours.
type resolved struct {
	Options
	margin                int
	fg, bg, frame, text   color.NRGBA
	transparentBackground bool
}

func (o Options) normalize() (resolved, error) {
	r := resolved{Options: o}
	if r.Content == "" {
		return r, invalid("content is required")
	}
	if len(r.Content) > MaxContentLen {
		return r, invalid("content is longer than %d bytes", MaxContentLen)
	}
	if r.Size == 0 {
		r.Size = DefaultSize
	}
	if r.Size < MinSize || r.Size > MaxSize {
		return r, invalid("size must be between %d and %d", MinSize, MaxSize)
	}
	r.margin = DefaultMargin
	if o.Margin != nil {
		r.margin = *o.Margin
	}
	if r.margin < 0 || r.margin > MaxMargin {
		return r, invalid("margin must be between 0 and %d", MaxMargin)
	}
	r.Format = strings.ToLower(r.Format)
	if r.Format == "" {
		r.Format = FormatPNG
	}
	if r.Format != FormatPNG && r.Format != FormatSVG {
		return r, invalid("format must be png or svg")
	}

	if r.Overlay != "" {
		p, ok := PresetByID(r.Overlay)
		if !ok {
			return r, invalid("unknown overlay %q", r.Overlay)
		}
		if r.Label == "" {
			r.Label = p.Label
		}
		if r.Frame == "" {
			r.Frame = p.Frame
		}
		if r.Icon == "" {
			r.Icon = p.Icon
		}
	}
	r.Label = strings.TrimSpace(r.Label)
	if utf8.RuneCountInString(r.Label) > MaxLabelLen {
		return r, invalid("label is longer than %d characters", MaxLabelLen)
	}
	if r.Frame == "" {
		r.Frame = FrameNone
		if r.Label != "" {
			r.Frame = FrameBottom
		}
	}
	if !slices.Contains(Frames, r.Frame) {
		return r, invalid("frame must be one of %s", strings.Join(Frames, ", "))
	}
	if r.Label == "" {
		r.Frame = FrameNone // nothing to show
	}
	if r.Logo != nil {
		r.Icon = IconLogo
	}
	if r.Icon == "" {
		r.Icon = IconNone
	}
	if !slices.Contains(Icons, r.Icon) {
		return r, invalid("icon must be one of %s", strings.Join(Icons, ", "))
	}
	if r.Icon == IconLogo && r.Logo == nil {
		return r, invalid("icon logo needs an uploaded logo")
	}
	if r.Frame == FrameBadge {
		r.Icon = IconNone // the badge already occupies the centre
	}
	if r.Style == "" {
		r.Style = StyleSquare
	}
	if !slices.Contains(Styles, r.Style) {
		return r, invalid("style must be one of %s", strings.Join(Styles, ", "))
	}
	r.Level = strings.ToUpper(r.Level)
	if r.Level == "" {
		r.Level = "M"
	}
	if !slices.Contains(Levels, r.Level) {
		return r, invalid("level must be one of L, M, Q, H")
	}
	if r.Icon != IconNone || r.Frame == FrameBadge {
		r.Level = "H" // the centre is covered; H restores up to 30 %
	}

	var err error
	if r.fg, err = parseColor(r.FG, color.NRGBA{0, 0, 0, 255}); err != nil {
		return r, invalid("fg: %v", err)
	}
	if strings.EqualFold(strings.TrimSpace(r.BG), "transparent") {
		r.transparentBackground = true
		r.bg = color.NRGBA{255, 255, 255, 0}
	} else if r.bg, err = parseColor(r.BG, color.NRGBA{255, 255, 255, 255}); err != nil {
		return r, invalid("bg: %v", err)
	}
	if r.frame, err = parseColor(r.FrameColor, r.fg); err != nil {
		return r, invalid("frame_color: %v", err)
	}
	defText := r.bg
	if r.transparentBackground {
		defText = color.NRGBA{255, 255, 255, 255}
	}
	if r.text, err = parseColor(r.TextColor, defText); err != nil {
		return r, invalid("text_color: %v", err)
	}
	if !r.transparentBackground && contrast(r.fg, r.bg) < minContrastFor {
		return r, invalid("fg and bg are too similar for scanners (contrast %.1f, need %.1f)", contrast(r.fg, r.bg), minContrastFor)
	}
	return r, nil
}

// parseColor parses #rgb or #rrggbb (the # is optional).
func parseColor(s string, def color.NRGBA) (color.NRGBA, error) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if s == "" {
		return def, nil
	}
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return def, fmt.Errorf("%q is not a #rrggbb colour", s)
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return def, fmt.Errorf("%q is not a #rrggbb colour", s)
	}
	return color.NRGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}, nil
}

// contrast is the WCAG contrast ratio of two colours (1–21).
func contrast(a, b color.NRGBA) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func luminance(c color.NRGBA) float64 {
	ch := func(v uint8) float64 {
		f := float64(v) / 255
		if f <= 0.03928 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
}
