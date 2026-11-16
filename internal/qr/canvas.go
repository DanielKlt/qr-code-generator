package qr

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"strconv"
	"strings"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/vector"
)

// The canvas is a tiny vector scene (filled paths and images) rendered to both PNG
// and SVG, so both formats look the same. Text is turned into glyph outlines, so the
// SVG needs no fonts and never contains user-supplied text.

type opKind uint8

const (
	opMove opKind = iota
	opLine
	opQuad
	opCube
	opClose
)

type op struct {
	kind opKind
	pts  [3]point
}

type point struct{ x, y float64 }

// path is a set of closed contours filled with the non-zero winding rule:
// a contour drawn in the opposite direction cuts a hole.
type path struct{ ops []op }

func (p *path) moveTo(x, y float64) { p.ops = append(p.ops, op{kind: opMove, pts: [3]point{{x, y}}}) }
func (p *path) lineTo(x, y float64) { p.ops = append(p.ops, op{kind: opLine, pts: [3]point{{x, y}}}) }
func (p *path) quadTo(x1, y1, x, y float64) {
	p.ops = append(p.ops, op{kind: opQuad, pts: [3]point{{x1, y1}, {x, y}}})
}
func (p *path) cubeTo(x1, y1, x2, y2, x, y float64) {
	p.ops = append(p.ops, op{kind: opCube, pts: [3]point{{x1, y1}, {x2, y2}, {x, y}}})
}
func (p *path) close() { p.ops = append(p.ops, op{kind: opClose}) }

// kappa is the control point distance for approximating a quarter circle with a cubic.
const kappa = 0.5522847498

// rect adds a rectangle; ccw draws it counter-clockwise (to cut a hole).
func (p *path) rect(x, y, w, h float64, ccw bool) { p.roundRect(x, y, w, h, 0, ccw) }

// roundRect adds a rectangle with corner radius r.
func (p *path) roundRect(x, y, w, h, r float64, ccw bool) {
	r = math.Max(0, math.Min(r, math.Min(w, h)/2))
	k := r * kappa
	if !ccw {
		p.moveTo(x+r, y)
		p.lineTo(x+w-r, y)
		if r > 0 {
			p.cubeTo(x+w-r+k, y, x+w, y+r-k, x+w, y+r)
		}
		p.lineTo(x+w, y+h-r)
		if r > 0 {
			p.cubeTo(x+w, y+h-r+k, x+w-r+k, y+h, x+w-r, y+h)
		}
		p.lineTo(x+r, y+h)
		if r > 0 {
			p.cubeTo(x+r-k, y+h, x, y+h-r+k, x, y+h-r)
		}
		p.lineTo(x, y+r)
		if r > 0 {
			p.cubeTo(x, y+r-k, x+r-k, y, x+r, y)
		}
	} else {
		p.moveTo(x+r, y)
		if r > 0 {
			p.cubeTo(x+r-k, y, x, y+r-k, x, y+r)
		}
		p.lineTo(x, y+h-r)
		if r > 0 {
			p.cubeTo(x, y+h-r+k, x+r-k, y+h, x+r, y+h)
		}
		p.lineTo(x+w-r, y+h)
		if r > 0 {
			p.cubeTo(x+w-r+k, y+h, x+w, y+h-r+k, x+w, y+h-r)
		}
		p.lineTo(x+w, y+r)
		if r > 0 {
			p.cubeTo(x+w, y+r-k, x+w-r+k, y, x+w-r, y)
		}
	}
	p.close()
}

// circle adds a full circle.
func (p *path) circle(cx, cy, r float64, ccw bool) {
	p.roundRect(cx-r, cy-r, 2*r, 2*r, r, ccw)
}

// arc appends an arc from angle a0 to a1 (radians, clockwise on screen when a1 > a0),
// starting with a line to the arc start unless the path is empty.
func (p *path) arc(cx, cy, r, a0, a1 float64, move bool) {
	sx, sy := cx+r*math.Cos(a0), cy+r*math.Sin(a0)
	if move {
		p.moveTo(sx, sy)
	} else {
		p.lineTo(sx, sy)
	}
	n := int(math.Ceil(math.Abs(a1-a0) / (math.Pi / 2)))
	step := (a1 - a0) / float64(n)
	k := 4.0 / 3.0 * math.Tan(step/4)
	for i := 0; i < n; i++ {
		t0, t1 := a0+float64(i)*step, a0+float64(i+1)*step
		x0, y0 := cx+r*math.Cos(t0), cy+r*math.Sin(t0)
		x1, y1 := cx+r*math.Cos(t1), cy+r*math.Sin(t1)
		p.cubeTo(
			x0-k*r*math.Sin(t0), y0+k*r*math.Cos(t0),
			x1+k*r*math.Sin(t1), y1-k*r*math.Cos(t1),
			x1, y1)
	}
}

// polygon adds a closed polygon.
func (p *path) polygon(pts ...point) {
	for i, pt := range pts {
		if i == 0 {
			p.moveTo(pt.x, pt.y)
		} else {
			p.lineTo(pt.x, pt.y)
		}
	}
	p.close()
}

type item struct {
	fill color.NRGBA
	path *path
	// img is drawn into the box (x, y, w, h) instead of filling a path.
	img        image.Image
	x, y, w, h float64
}

type canvas struct {
	w, h  int
	items []item
}

func (c *canvas) fill(col color.NRGBA, p *path) {
	if len(p.ops) > 0 {
		c.items = append(c.items, item{fill: col, path: p})
	}
}

func (c *canvas) image(img image.Image, x, y, w, h float64) {
	c.items = append(c.items, item{img: img, x: x, y: y, w: w, h: h})
}

func (c *canvas) png() ([]byte, error) {
	dst := image.NewNRGBA(image.Rect(0, 0, c.w, c.h))
	r := vector.NewRasterizer(c.w, c.h)
	for _, it := range c.items {
		if it.img != nil {
			box := image.Rect(int(math.Round(it.x)), int(math.Round(it.y)),
				int(math.Round(it.x+it.w)), int(math.Round(it.y+it.h)))
			xdraw.CatmullRom.Scale(dst, box, it.img, it.img.Bounds(), xdraw.Over, nil)
			continue
		}
		r.Reset(c.w, c.h)
		r.DrawOp = xdraw.Over
		for _, o := range it.path.ops {
			a, b, d := o.pts[0], o.pts[1], o.pts[2]
			switch o.kind {
			case opMove:
				r.MoveTo(float32(a.x), float32(a.y))
			case opLine:
				r.LineTo(float32(a.x), float32(a.y))
			case opQuad:
				r.QuadTo(float32(a.x), float32(a.y), float32(b.x), float32(b.y))
			case opCube:
				r.CubeTo(float32(a.x), float32(a.y), float32(b.x), float32(b.y), float32(d.x), float32(d.y))
			case opClose:
				r.ClosePath()
			}
		}
		r.ClosePath()
		r.Draw(dst, dst.Bounds(), image.NewUniform(it.fill), image.Point{})
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (c *canvas) svg() ([]byte, error) {
	var b strings.Builder
	fmt.Fprintf(&b, `<?xml version="1.0" encoding="UTF-8"?>`+"\n")
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" shape-rendering="geometricPrecision">`+"\n",
		c.w, c.h, c.w, c.h)
	for _, it := range c.items {
		if it.img != nil {
			// Re-encoded from the decoded image, so no uploaded bytes end up in the SVG.
			var buf bytes.Buffer
			if err := png.Encode(&buf, it.img); err != nil {
				return nil, err
			}
			fmt.Fprintf(&b, `<image x="%s" y="%s" width="%s" height="%s" preserveAspectRatio="xMidYMid meet" href="data:image/png;base64,%s"/>`+"\n",
				num(it.x), num(it.y), num(it.w), num(it.h), base64.StdEncoding.EncodeToString(buf.Bytes()))
			continue
		}
		fmt.Fprintf(&b, `<path fill="%s"`, hex(it.fill))
		if it.fill.A != 255 {
			fmt.Fprintf(&b, ` fill-opacity="%s"`, num(float64(it.fill.A)/255))
		}
		b.WriteString(` d="`)
		for _, o := range it.path.ops {
			a, p2, d := o.pts[0], o.pts[1], o.pts[2]
			switch o.kind {
			case opMove:
				fmt.Fprintf(&b, "M%s %s", num(a.x), num(a.y))
			case opLine:
				fmt.Fprintf(&b, "L%s %s", num(a.x), num(a.y))
			case opQuad:
				fmt.Fprintf(&b, "Q%s %s %s %s", num(a.x), num(a.y), num(p2.x), num(p2.y))
			case opCube:
				fmt.Fprintf(&b, "C%s %s %s %s %s %s", num(a.x), num(a.y), num(p2.x), num(p2.y), num(d.x), num(d.y))
			case opClose:
				b.WriteString("Z")
			}
		}
		b.WriteString("\"/>\n")
	}
	b.WriteString("</svg>\n")
	return []byte(b.String()), nil
}

func num(f float64) string {
	return strconv.FormatFloat(math.Round(f*100)/100, 'f', -1, 64)
}

func hex(c color.NRGBA) string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}
