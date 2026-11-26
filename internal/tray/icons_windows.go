package tray

import (
	"math"
	"unsafe"
)

type glyph int

const (
	sun glyph = iota
	moon
	automatic
	appearance
	gear
	cameraGlyph
	clockGlyph
	startupGlyph
	powerGlyph
	leftArrow
	rightArrow
	checkGlyph
	unknownGlyph
	globeGlyph
	refreshGlyph
)

func (c *canvas) icon(kind glyph, x, y, size float64, ink color) {
	s := size / 24
	line := func(a, b, d, e float64) { c.line(x+a*s, y+b*s, x+d*s, y+e*s, 1.8*s, ink) }
	ring := func(a, b, r float64) { c.ring(x+a*s, y+b*s, r*s, 1.8*s, ink) }
	switch kind {
	case sun:
		c.disc(x+12*s, y+12*s, 4.5*s, ink)
		for i := 0; i < 8; i++ {
			t := float64(i) * math.Pi / 4
			a, b := math.Cos(t), math.Sin(t)
			line(12+7.5*a, 12+7.5*b, 12+10*a, 12+10*b)
		}
	case moon:
		var path uintptr
		newPath.Call(0, uintptr(unsafe.Pointer(&path)))
		curve := func(a, b, d, e, f, g, h, j float64) {
			pathBezier.Call(path, c.px(x+a*s), c.px(y+b*s), c.px(x+d*s), c.px(y+e*s), c.px(x+f*s), c.px(y+g*s), c.px(x+h*s), c.px(y+j*s))
		}
		curve(11, 2.8, 1, 4.2, 0.8, 16.8, 9, 20.2)
		curve(9, 20.2, 14, 22.5, 20, 19.7, 21.5, 14.4)
		curve(21.5, 14.4, 13.1, 18, 6.4, 10.5, 11, 2.8)
		closePath.Call(path)
		fillPath.Call(c.g, c.brush(ink), path)
		delPath.Call(path)
		line(17, 3, 17, 7)
		line(15, 5, 19, 5)
	case automatic:
		line(4, 8, 16, 8)
		line(16, 8, 19, 11)
		line(16, 8, 19, 5)
		line(20, 16, 8, 16)
		line(8, 16, 5, 13)
		line(8, 16, 5, 19)
	case refreshGlyph:
		arc := func(start float64) {
			drawArc.Call(c.g, c.pen(ink, 2*s), c.px(x+3*s), c.px(y+3*s),
				c.px(18*s), c.px(18*s), realArg(start), realArg(151))
		}
		arc(185)
		line(20.5, 3, 20.5, 8.5)
		line(20.5, 8.5, 15, 8.5)
		arc(5)
		line(3.5, 21, 3.5, 15.5)
		line(3.5, 15.5, 9, 15.5)
	case appearance:
		ring(12, 12, 8.4)
		var path uintptr
		newPath.Call(0, uintptr(unsafe.Pointer(&path)))
		pathArc.Call(path, c.px(x+3.6*s), c.px(y+3.6*s), c.px(16.8*s), c.px(16.8*s), realArg(90), realArg(180))
		closePath.Call(path)
		fillPath.Call(c.g, c.brush(ink), path)
		delPath.Call(path)
	case gear:
		ring(12, 12, 7)
		ring(12, 12, 2.6)
		for i := 0; i < 8; i++ {
			t := float64(i) * math.Pi / 4
			a, b := math.Cos(t), math.Sin(t)
			line(12+7*a, 12+7*b, 12+9.3*a, 12+9.3*b)
		}
	case cameraGlyph:
		line(3, 7, 7, 7)
		line(7, 7, 8.5, 4.8)
		line(8.5, 4.8, 15.5, 4.8)
		line(15.5, 4.8, 17, 7)
		line(17, 7, 21, 7)
		line(21, 7, 21, 18)
		line(21, 18, 3, 18)
		line(3, 18, 3, 7)
		ring(12, 12.5, 3.3)
	case globeGlyph:
		ring(12, 12, 9)
		drawEllipse.Call(c.g, c.pen(ink, 1.5*s), c.px(x+8*s), c.px(y+3*s), c.px(8*s), c.px(18*s))
		line(3.5, 12, 20.5, 12)
	case clockGlyph:
		ring(12, 12, 8.4)
		line(12, 6.8, 12, 12)
		line(12, 12, 15.8, 14.2)
	case startupGlyph:
		line(5, 18, 5, 21)
		line(5, 21, 19, 21)
		line(19, 21, 19, 18)
		line(12, 16, 12, 3.5)
		line(12, 3.5, 7.5, 8)
		line(12, 3.5, 16.5, 8)
	case powerGlyph:
		line(12, 3, 12, 11)
		var path uintptr
		newPath.Call(0, uintptr(unsafe.Pointer(&path)))
		pathArc.Call(path, c.px(x+4*s), c.px(y+4*s), c.px(16*s), c.px(16*s), realArg(-53), realArg(286))
		drawPathProc.Call(c.g, c.pen(ink, 1.8*s), path)
		delPath.Call(path)
	case leftArrow:
		line(14.5, 5, 8, 12)
		line(8, 12, 14.5, 19)
	case rightArrow:
		line(9.5, 6, 15.5, 12)
		line(15.5, 12, 9.5, 18)
	case checkGlyph:
		line(4.5, 12, 9.5, 17)
		line(9.5, 17, 19.5, 7)
	case unknownGlyph:
		ring(12, 12, 8)
		line(9, 12, 15, 12)
	}
}

var drawPathProc = gdip.NewProc("GdipDrawPath")
var drawArc = gdip.NewProc("GdipDrawArcI")
var fillPolygon = gdip.NewProc("GdipFillPolygonI")

func (c *canvas) triangle(x, tipY, radius float64, ink color) {
	pts := [3]point{
		{int32(c.px(x)), int32(c.px(tipY))},
		{int32(c.px(x - radius)), int32(c.px(tipY - 1.5*radius))},
		{int32(c.px(x + radius)), int32(c.px(tipY - 1.5*radius))},
	}
	fillPolygon.Call(c.g, c.brush(ink), uintptr(unsafe.Pointer(&pts[0])), 3, 0)
}

func (c *canvas) logo(x, y, size float64) {
	s := size / 32
	bg, ink := color(0x244b40), color(0xffcc80)
	c.round(x, y, size, size, 9*s, bg)
	c.disc(x+16*s, y+18*s, 6*s, ink)
	c.round(x+5*s, y+18*s, 22*s, 7*s, 0, bg)
	c.line(x+6*s, y+19*s, x+26*s, y+19*s, 1.7*s, ink)
	c.line(x+10*s, y+23*s, x+22*s, y+23*s, 1.7*s, ink)
	c.line(x+16*s, y+6*s, x+16*s, y+8.5*s, 1.7*s, ink)
	c.line(x+7.5*s, y+10*s, x+9.3*s, y+11.8*s, 1.7*s, ink)
	c.line(x+24.5*s, y+10*s, x+22.7*s, y+11.8*s, 1.7*s, ink)
}
