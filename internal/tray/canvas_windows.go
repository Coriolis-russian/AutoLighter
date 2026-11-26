package tray

import (
	"math"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	gdip           = windows.NewLazySystemDLL("gdiplus.dll")
	gdStart        = gdip.NewProc("GdiplusStartup")
	gdStop         = gdip.NewProc("GdiplusShutdown")
	newGraphics    = gdip.NewProc("GdipCreateFromHDC")
	delGraphics    = gdip.NewProc("GdipDeleteGraphics")
	clearGraphics  = gdip.NewProc("GdipGraphicsClear")
	smoothGraphics = gdip.NewProc("GdipSetSmoothingMode")
	pageUnit       = gdip.NewProc("GdipSetPageUnit")
	newBrush       = gdip.NewProc("GdipCreateSolidFill")
	delBrush       = gdip.NewProc("GdipDeleteBrush")
	newPen         = gdip.NewProc("GdipCreatePen1")
	penCaps        = gdip.NewProc("GdipSetPenLineCap197819")
	delPen         = gdip.NewProc("GdipDeletePen")
	drawLine       = gdip.NewProc("GdipDrawLineI")
	fillEllipse    = gdip.NewProc("GdipFillEllipseI")
	drawEllipse    = gdip.NewProc("GdipDrawEllipseI")
	fillRect       = gdip.NewProc("GdipFillRectangleI")
	newPath        = gdip.NewProc("GdipCreatePath")
	closePath      = gdip.NewProc("GdipClosePathFigure")
	delPath        = gdip.NewProc("GdipDeletePath")
	pathArc        = gdip.NewProc("GdipAddPathArcI")
	pathBezier     = gdip.NewProc("GdipAddPathBezierI")
	fillPath       = gdip.NewProc("GdipFillPath")
)

func wide(s string) *uint16     { p, _ := windows.UTF16PtrFromString(s); return p }
func realArg(f float64) uintptr { return uintptr(math.Float32bits(float32(f))) }

type color uint32

func (c color) arg() uintptr { return uintptr(uint32(c) | 0xff000000) }
func blend(a, b color, t float64) color {
	var result color
	for _, shift := range []uint{0, 8, 16} {
		x, y := float64((a>>shift)&255), float64((b>>shift)&255)
		result |= color(math.Round(x+(y-x)*t)) << shift
	}
	return result
}

type palette struct {
	bg, text, muted, hover, divider, card, cardText, cardMuted, track, accent, knob, off, sun, moon color
}

func colors(light bool) palette {
	if light {
		return palette{0xf7f8f6, 0x1d2b2d, 0x526467, 0xe8eeeb, 0xdce3df, 0xe0efea, 0x183c34, 0x3f655a, 0xc1d6ce, 0x287965, 0xffffff, 0x82918f, 0xa65b0e, 0x555eaa}
	}
	return palette{0x182122, 0xf1f4f0, 0xabbcb8, 0x273333, 0x35403e, 0x253c37, 0xe7f6ed, 0xb1cec0, 0x405c51, 0x84d7ad, 0x172a22, 0x5c6b69, 0xffc675, 0xc0bcff}
}

type drawing struct {
	token uintptr
	fonts map[fontKey]uintptr
}

func (d *drawing) start() bool {
	input := struct {
		Version            uint32
		Callback           uintptr
		NoThread, NoCodecs int32
	}{Version: 1}
	status, _, _ := gdStart.Call(uintptr(unsafe.Pointer(&d.token)), uintptr(unsafe.Pointer(&input)), 0)
	d.fonts = make(map[fontKey]uintptr)
	return status == 0
}
func (d *drawing) stop() {
	for _, f := range d.fonts {
		deleteObject.Call(f)
	}
	if d.token != 0 {
		gdStop.Call(d.token)
	}
}

type penKey struct {
	c     color
	width float64
}
type canvas struct {
	*drawing
	g, dc   uintptr
	scale   float64
	brushes map[color]uintptr
	pens    map[penKey]uintptr
	labels  []textRun
}

func (d *drawing) begin(dc uintptr, scale float64) *canvas {
	c := &canvas{drawing: d, dc: dc, scale: scale, brushes: make(map[color]uintptr), pens: make(map[penKey]uintptr)}
	newGraphics.Call(dc, uintptr(unsafe.Pointer(&c.g)))
	pageUnit.Call(c.g, 2) // UnitPixel
	smoothGraphics.Call(c.g, 4)
	return c
}
func (c *canvas) end() {
	delGraphics.Call(c.g)
	for _, p := range c.pens {
		delPen.Call(p)
	}
	for _, b := range c.brushes {
		delBrush.Call(b)
	}
	// GDI takes over the back buffer after GDI+ releases its Graphics object.
	c.paintText()
}
func (c *canvas) px(v float64) uintptr { return uintptr(int(math.Round(v * c.scale))) }
func (c *canvas) brush(cl color) uintptr {
	if b := c.brushes[cl]; b != 0 {
		return b
	}
	var b uintptr
	newBrush.Call(cl.arg(), uintptr(unsafe.Pointer(&b)))
	c.brushes[cl] = b
	return b
}
func (c *canvas) pen(cl color, width float64) uintptr {
	key := penKey{cl, width}
	if p := c.pens[key]; p != 0 {
		return p
	}
	var p uintptr
	newPen.Call(cl.arg(), realArg(width*c.scale), 2, uintptr(unsafe.Pointer(&p)))
	penCaps.Call(p, 2, 2, 2)
	c.pens[key] = p
	return p
}
func (c *canvas) round(x, y, w, h, r float64, cl color) {
	if w <= 0 || h <= 0 {
		return
	}
	r = min(r, w/2, h/2)
	if r < 0.8 {
		fillRect.Call(c.g, c.brush(cl), c.px(x), c.px(y), c.px(w), c.px(h))
		return
	}
	var path uintptr
	newPath.Call(0, uintptr(unsafe.Pointer(&path)))
	d := 2 * r
	for i, xy := range [][2]float64{{x, y}, {x + w - d, y}, {x + w - d, y + h - d}, {x, y + h - d}} {
		pathArc.Call(path, c.px(xy[0]), c.px(xy[1]), c.px(d), c.px(d), realArg(float64(180+i*90)), realArg(90))
	}
	closePath.Call(path)
	fillPath.Call(c.g, c.brush(cl), path)
	delPath.Call(path)
}
func (c *canvas) line(x1, y1, x2, y2, width float64, cl color) {
	drawLine.Call(c.g, c.pen(cl, width), c.px(x1), c.px(y1), c.px(x2), c.px(y2))
}
func (c *canvas) disc(x, y, r float64, cl color) {
	fillEllipse.Call(c.g, c.brush(cl), c.px(x-r), c.px(y-r), c.px(2*r), c.px(2*r))
}
func (c *canvas) ring(x, y, r, width float64, cl color) {
	drawEllipse.Call(c.g, c.pen(cl, width), c.px(x-r), c.px(y-r), c.px(2*r), c.px(2*r))
}
