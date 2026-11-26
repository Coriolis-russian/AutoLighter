package tray

import (
	"math"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	createFont   = gdi.NewProc("CreateFontIndirectW")
	saveDC       = gdi.NewProc("SaveDC")
	restoreDC    = gdi.NewProc("RestoreDC")
	setBkMode    = gdi.NewProc("SetBkMode")
	setTextColor = gdi.NewProc("SetTextColor")
	drawText     = user.NewProc("DrawTextW")
)

type logFont struct {
	Height, Width, Escapement, Orientation, Weight int32
	Italic, Underline, StrikeOut, CharSet          byte
	OutPrecision, ClipPrecision, Quality, Pitch    byte
	FaceName                                       [32]uint16
}

type fontKey struct {
	pixels int32
	bold   bool
}

func (d *drawing) font(key fontKey) uintptr {
	if f := d.fonts[key]; f != 0 {
		return f
	}
	// Negative height requests the character height in pixels. DEFAULT_QUALITY
	// lets GDI use the user's font smoothing settings, including ClearType.
	spec := logFont{Height: -key.pixels, Weight: 400, CharSet: 1}
	face := "Segoe UI"
	if key.bold {
		spec.Weight, face = 600, "Segoe UI Semibold"
	}
	name, _ := windows.UTF16FromString(face)
	copy(spec.FaceName[:], name)
	f, _, _ := createFont.Call(uintptr(unsafe.Pointer(&spec)))
	if f != 0 {
		d.fonts[key] = f
	}
	return f
}

type textRun struct {
	value  string
	bounds rect
	font   fontKey
	ink    color
	align  int
}

func (c *canvas) text(value string, x, y, w, h, size float64, bold bool, ink color, align int) {
	if value == "" || w <= 0 || h <= 0 {
		return
	}
	pixel := func(v float64) int32 { return int32(math.Round(v * c.scale)) }
	c.labels = append(c.labels, textRun{
		value: value, bounds: rect{pixel(x), pixel(y), pixel(x + w), pixel(y + h)},
		font: fontKey{max(1, pixel(size)), bold}, ink: ink, align: align,
	})
}

func (c *canvas) paintText() {
	saved, _, _ := saveDC.Call(c.dc)
	if saved == 0 {
		return
	}
	defer restoreDC.Call(c.dc, saved)
	setBkMode.Call(c.dc, 1)                      // TRANSPARENT
	const format = 0x20 | 0x04 | 0x0800 | 0x8000 // SINGLELINE, VCENTER, NOPREFIX, END_ELLIPSIS
	for _, run := range c.labels {
		if font := c.font(run.font); font != 0 {
			selectObject.Call(c.dc, font)
		}
		rgb := uint32(run.ink)
		setTextColor.Call(c.dc, uintptr((rgb&0xff)<<16|rgb&0xff00|rgb>>16))
		drawText.Call(c.dc, uintptr(unsafe.Pointer(wide(run.value))), ^uintptr(0),
			uintptr(unsafe.Pointer(&run.bounds)), uintptr(format|run.align))
	}
}
