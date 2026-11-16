package qr

import (
	"image/color"
	"math"

	qrcode "github.com/skip2/go-qrcode"
)

// Result is a rendered QR code.
type Result struct {
	Data        []byte
	ContentType string
	Width       int
	Height      int
}

// Render validates the options and draws the code.
func Render(o Options) (Result, error) {
	r, err := o.normalize()
	if err != nil {
		return Result{}, err
	}
	levels := map[string]qrcode.RecoveryLevel{"L": qrcode.Low, "M": qrcode.Medium, "Q": qrcode.High, "H": qrcode.Highest}
	code, err := qrcode.New(r.Content, levels[r.Level])
	if err != nil {
		return Result{}, invalid("cannot encode content: %v", err)
	}
	code.DisableBorder = true
	c, err := layout(r, code.Bitmap())
	if err != nil {
		return Result{}, err
	}
	res := Result{Width: c.w, Height: c.h}
	if r.Format == FormatSVG {
		res.Data, err = c.svg()
		res.ContentType = "image/svg+xml"
	} else {
		res.Data, err = c.png()
		res.ContentType = "image/png"
	}
	return res, err
}

func layout(r resolved, bits [][]bool) (*canvas, error) {
	s := float64(r.Size)
	n := len(bits)
	mod := s / float64(n+2*r.margin)

	// Origin of the code (incl. quiet zone) and canvas size per frame.
	var ox, oy, w, h float64
	c := &canvas{}
	bgPlate := &path{}
	var label *path
	var labelBg *path
	var err error
	switch r.Frame {
	case FrameBottom, FrameTop:
		pad := math.Round(s * 0.045)
		banner := math.Round(s * 0.2)
		w, h = s+2*pad, s+2*pad+banner
		ox, oy = pad, pad
		ty := pad + s
		if r.Frame == FrameTop {
			oy = banner + pad
			ty = 0
		}
		labelBg = &path{}
		labelBg.roundRect(0, 0, w, h, s*0.06, false)
		// Cut the code area out of the frame, so a transparent background stays transparent.
		labelBg.roundRect(ox, oy, s, s, s*0.035, true)
		bgPlate.roundRect(ox, oy, s, s, s*0.035, false)
		label, err = fittedText(r.Label, w*0.07, ty, w*0.86, banner+pad, banner*0.6)
	case FrameBubble:
		gap := math.Round(s * 0.05)
		pill := math.Round(s * 0.17)
		w, h = s, s+gap+pill+math.Round(s*0.03)
		bgPlate.rect(0, 0, w, h, false)
		px, pw, py := s*0.1, s*0.8, s+gap
		labelBg = &path{}
		labelBg.roundRect(px, py, pw, pill, pill/2, false)
		labelBg.polygon(point{s/2 - gap, py + 1}, point{s / 2, py - gap}, point{s/2 + gap, py + 1})
		label, err = fittedText(r.Label, px+pill/2, py, pw-pill, pill, pill*0.58)
	default:
		w, h = s, s
		bgPlate.rect(0, 0, w, h, false)
	}
	if err != nil {
		return nil, err
	}
	c.w, c.h = int(math.Ceil(w)), int(math.Ceil(h))
	c.fill(r.bg, bgPlate)
	if labelBg != nil {
		c.fill(r.frame, labelBg)
	}
	if label != nil && r.Frame != FrameBadge {
		c.fill(r.text, label)
	}

	// Area of the code in the centre that stays free for an icon or the badge.
	qx, qy := ox+float64(r.margin)*mod, oy+float64(r.margin)*mod // first module
	inner := float64(n) * mod
	var hole *box
	switch {
	case r.Frame == FrameBadge:
		bw, bh := inner*0.5, inner*0.15
		hole = &box{qx + (inner-bw)/2, qy + (inner-bh)/2, qx + (inner+bw)/2, qy + (inner+bh)/2}
	case r.Icon != IconNone:
		sz := inner * 0.24
		hole = &box{qx + (inner-sz)/2, qy + (inner-sz)/2, qx + (inner+sz)/2, qy + (inner+sz)/2}
	}

	dark := func(x, y int) bool {
		return x >= 0 && y >= 0 && x < n && y < n && bits[y][x]
	}
	inFinder := func(x, y int) bool {
		return (x < 7 && y < 7) || (x >= n-7 && y < 7) || (x < 7 && y >= n-7)
	}
	inHole := func(x, y int) bool {
		if hole == nil {
			return false
		}
		cx, cy := qx+(float64(x)+0.5)*mod, qy+(float64(y)+0.5)*mod
		return cx > hole.x0-mod*0.5 && cx < hole.x1+mod*0.5 && cy > hole.y0-mod*0.5 && cy < hole.y1+mod*0.5
	}

	modules := &path{}
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if !bits[y][x] || inFinder(x, y) || inHole(x, y) {
				continue
			}
			px, py := qx+float64(x)*mod, qy+float64(y)*mod
			switch r.Style {
			case StyleDots:
				modules.circle(px+mod/2, py+mod/2, mod*0.45, false)
			case StyleRounded:
				// Round a corner only where both neighbours on that corner are light,
				// so runs of modules merge into smooth blobs.
				up, down, left, right := dark(x, y-1), dark(x, y+1), dark(x-1, y), dark(x+1, y)
				rad := mod * 0.5
				cr := func(a, b bool) float64 {
					if a || b {
						return 0
					}
					return rad
				}
				modules.roundRect4(px, py, mod, mod, cr(up, left), cr(up, right), cr(down, right), cr(down, left))
			default:
				modules.rect(px, py, mod, mod, false)
			}
		}
	}
	// Finder patterns: solid so every scanner locks on, rounded unless square style.
	finders := &path{}
	for _, f := range [][2]int{{0, 0}, {n - 7, 0}, {0, n - 7}} {
		fx, fy := qx+float64(f[0])*mod, qy+float64(f[1])*mod
		ro, ri, rc := 0.0, 0.0, 0.0
		if r.Style != StyleSquare {
			ro, ri, rc = mod*2, mod*1.3, mod*1
		}
		finders.roundRect(fx, fy, 7*mod, 7*mod, ro, false)
		finders.roundRect(fx+mod, fy+mod, 5*mod, 5*mod, ri, true)
		finders.roundRect(fx+2*mod, fy+2*mod, 3*mod, 3*mod, rc, false)
	}
	c.fill(r.fg, modules)
	c.fill(r.fg, finders)

	if r.Frame == FrameBadge {
		plate := &path{}
		plate.roundRect(hole.x0, hole.y0, hole.w(), hole.h(), hole.h()*0.3, false)
		c.fill(r.frame, plate)
		t, err := fittedText(r.Label, hole.x0+hole.h()*0.3, hole.y0, hole.w()-hole.h()*0.6, hole.h(), hole.h()*0.55)
		if err != nil {
			return nil, err
		}
		c.fill(r.text, t)
	} else if hole != nil {
		drawIcon(c, r, *hole)
	}
	return c, nil
}

// roundRect4 adds a clockwise rectangle with individual corner radii
// (top-left, top-right, bottom-right, bottom-left).
func (p *path) roundRect4(x, y, w, h, tl, tr, br, bl float64) {
	k := kappa
	p.moveTo(x+tl, y)
	p.lineTo(x+w-tr, y)
	if tr > 0 {
		p.cubeTo(x+w-tr+tr*k, y, x+w, y+tr-tr*k, x+w, y+tr)
	}
	p.lineTo(x+w, y+h-br)
	if br > 0 {
		p.cubeTo(x+w, y+h-br+br*k, x+w-br+br*k, y+h, x+w-br, y+h)
	}
	p.lineTo(x+bl, y+h)
	if bl > 0 {
		p.cubeTo(x+bl-bl*k, y+h, x, y+h-bl+bl*k, x, y+h-bl)
	}
	p.lineTo(x, y+tl)
	if tl > 0 {
		p.cubeTo(x, y+tl-tl*k, x+tl-tl*k, y, x+tl, y)
	}
	p.close()
}

// drawIcon draws the centre icon into the free box b.
func drawIcon(c *canvas, r resolved, b box) {
	sz := b.w()
	cx, cy := b.x0+sz/2, b.y0+sz/2
	plate := &path{}
	plate.roundRect(b.x0, b.y0, sz, sz, sz*0.22, false)
	// Without a background the plate would vanish; give the icon a white base then.
	plateColor := r.bg
	if r.transparentBackground {
		plateColor = color.NRGBA{255, 255, 255, 255}
	}
	c.fill(plateColor, plate)
	u := sz * 0.5 // icon radius
	p := &path{}
	switch r.Icon {
	case IconLogo:
		pad := sz * 0.08
		c.image(r.Logo, b.x0+pad, b.y0+pad, sz-2*pad, sz-2*pad)
		return
	case IconPlay:
		p.circle(cx, cy, u*0.82, false)
		c.fill(r.frame, p)
		tri := &path{}
		t := u * 0.36
		tri.polygon(point{cx - t*0.75, cy - t}, point{cx + t, cy}, point{cx - t*0.75, cy + t})
		c.fill(plateColor, tri)
		return
	case IconHeart:
		s := u * 0.78
		top := cy - s*0.45
		p.moveTo(cx, top+s*0.25)
		p.cubeTo(cx, top-s*0.2, cx-s, top-s*0.25, cx-s, top+s*0.3)
		p.cubeTo(cx-s, top+s*0.8, cx-s*0.3, top+s*1.1, cx, top+s*1.45)
		p.cubeTo(cx+s*0.3, top+s*1.1, cx+s, top+s*0.8, cx+s, top+s*0.3)
		p.cubeTo(cx+s, top-s*0.25, cx, top-s*0.2, cx, top+s*0.25)
		p.close()
	case IconStar:
		ro, ri := u*0.8, u*0.34
		pts := make([]point, 10)
		for i := range pts {
			rad := ro
			if i%2 == 1 {
				rad = ri
			}
			a := -math.Pi/2 + float64(i)*math.Pi/5
			pts[i] = point{cx + rad*math.Cos(a), cy + rad*math.Sin(a) + u*0.05}
		}
		p.polygon(pts...)
	case IconWifi:
		base := cy + u*0.5
		th := u * 0.16
		a0, a1 := -math.Pi*3/4, -math.Pi/4
		for _, rad := range []float64{u * 0.42, u * 0.72, u * 1.02} {
			ro, ri := rad, rad-th
			p.arc(cx, base, ro, a0, a1, true)
			p.arc(cx, base, ri, a1, a0, false)
			p.close()
		}
		p.circle(cx, base, th*0.9, false)
	case IconMusic:
		s := u * 0.8
		// two note heads joined by a beam
		p.circle(cx-s*0.45, cy+s*0.5, s*0.25, false)
		p.circle(cx+s*0.55, cy+s*0.35, s*0.25, false)
		st := s * 0.13
		p.rect(cx-s*0.45+s*0.25-st, cy-s*0.55, st, s*1.05, false)
		p.rect(cx+s*0.55+s*0.25-st, cy-s*0.7, st, s*1.05, false)
		p.polygon(point{cx - s*0.2 - st, cy - s*0.55}, point{cx + s*0.8, cy - s*0.85},
			point{cx + s*0.8, cy - s*0.6}, point{cx - s*0.2 - st, cy - s*0.3})
	case IconLink:
		s := u * 0.8
		lw, lh, th := s*1.15, s*0.62, s*0.17
		for _, dx := range []float64{-s * 0.42, s * 0.42} {
			x, y := cx+dx-lw/2, cy-lh/2
			p.roundRect(x, y, lw, lh, lh/2, false)
			p.roundRect(x+th, y+th, lw-2*th, lh-2*th, (lh-2*th)/2, true)
		}
	}
	c.fill(r.frame, p)
}
