package qr

import (
	"math"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

var (
	fontOnce sync.Once
	boldFont *sfnt.Font
	fontErr  error
)

func labelFont() (*sfnt.Font, error) {
	fontOnce.Do(func() { boldFont, fontErr = sfnt.Parse(gobold.TTF) })
	return boldFont, fontErr
}

// textPath lays out s at the given font size (px) and returns its outlines with the
// origin at the left end of the baseline, plus the ink bounding box.
func textPath(s string, size float64) (*path, box, error) {
	f, err := labelFont()
	if err != nil {
		return nil, box{}, err
	}
	var buf sfnt.Buffer
	ppem := fixed.Int26_6(math.Round(size * 64))
	p := &path{}
	bb := emptyBox()
	pen := 0.0
	prev := sfnt.GlyphIndex(0)
	for i, r := range s {
		idx, err := f.GlyphIndex(&buf, r)
		if err != nil || idx == 0 {
			idx, _ = f.GlyphIndex(&buf, '?')
		}
		if i > 0 {
			if k, err := f.Kern(&buf, prev, idx, ppem, font.HintingNone); err == nil {
				pen += fx(k)
			}
		}
		segs, err := f.LoadGlyph(&buf, idx, ppem, nil)
		if err != nil {
			return nil, box{}, err
		}
		open := false
		for _, s := range segs {
			pt := func(j int) (float64, float64) {
				x, y := pen+fx(s.Args[j].X), fx(s.Args[j].Y)
				bb.add(x, y)
				return x, y
			}
			switch s.Op {
			case sfnt.SegmentOpMoveTo:
				if open {
					p.close()
				}
				x, y := pt(0)
				p.moveTo(x, y)
				open = true
			case sfnt.SegmentOpLineTo:
				x, y := pt(0)
				p.lineTo(x, y)
			case sfnt.SegmentOpQuadTo:
				x1, y1 := pt(0)
				x, y := pt(1)
				p.quadTo(x1, y1, x, y)
			case sfnt.SegmentOpCubeTo:
				x1, y1 := pt(0)
				x2, y2 := pt(1)
				x, y := pt(2)
				p.cubeTo(x1, y1, x2, y2, x, y)
			}
		}
		if open {
			p.close()
		}
		adv, err := f.GlyphAdvance(&buf, idx, ppem, font.HintingNone)
		if err != nil {
			return nil, box{}, err
		}
		pen += fx(adv)
		prev = idx
	}
	if bb.empty() {
		bb = box{0, 0, pen, 0}
	}
	return p, bb, nil
}

// fittedText returns s as outlines centred in the box (x, y, w, h): as large as
// maxSize allows, shrunk until it fits the width.
func fittedText(s string, x, y, w, h, maxSize float64) (*path, error) {
	size := maxSize
	p, bb, err := textPath(s, size)
	if err != nil {
		return nil, err
	}
	if bb.w() > w && bb.w() > 0 {
		size = math.Max(1, size*w/bb.w())
		if p, bb, err = textPath(s, size); err != nil {
			return nil, err
		}
	}
	dx := x + (w-bb.w())/2 - bb.x0
	dy := y + (h-bb.h())/2 - bb.y0
	p.translate(dx, dy)
	return p, nil
}

func (p *path) translate(dx, dy float64) {
	for i := range p.ops {
		for j := range p.ops[i].pts {
			p.ops[i].pts[j].x += dx
			p.ops[i].pts[j].y += dy
		}
	}
}

func fx(v fixed.Int26_6) float64 { return float64(v) / 64 }

type box struct{ x0, y0, x1, y1 float64 }

func emptyBox() box { return box{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)} }
func (b *box) add(x, y float64) {
	b.x0, b.y0 = math.Min(b.x0, x), math.Min(b.y0, y)
	b.x1, b.y1 = math.Max(b.x1, x), math.Max(b.y1, y)
}
func (b box) empty() bool { return b.x0 > b.x1 }
func (b box) w() float64  { return b.x1 - b.x0 }
func (b box) h() float64  { return b.y1 - b.y0 }
