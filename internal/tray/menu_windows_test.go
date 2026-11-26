package tray

import (
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"autolighter/internal/app"
	"autolighter/internal/camera"
	"autolighter/internal/i18n"
	"autolighter/internal/light"
)

func TestSwitchMotionAndMenuState(t *testing.T) {
	now := time.Now()
	m := menu{hot: -1}
	v := app.View{ThemeKnown: true, Light: true, CameraID: "A", Band: light.NewBand(50, 5)}
	m.update(v, false, now)
	v.Automatic = true
	m.update(v, true, now)
	mid := now.Add(slideTime / 2)
	if m.auto.value(now) != 0 || m.auto.value(mid) != 0.5 || m.auto.value(now.Add(slideTime)) != 1 {
		t.Fatal("switch motion")
	}
	v.Automatic = false
	m.update(v, true, mid)
	if m.auto.value(mid) != 0.5 || m.auto.value(mid.Add(slideTime)) != 0 {
		t.Fatal("switch did not reverse smoothly")
	}
	v.Automatic = true
	m.update(v, false, now)
	items := m.items()
	auto := m.hit(315, 269)
	if m.hit(306, 320) != -1 || auto < 0 || items[auto].id != autoSwitch {
		t.Fatal("manual/automatic hit testing")
	}
	for _, target := range []struct {
		x, y int
		want itemID
	}{{328, 87, refreshItem}, {130, 427, exitItem}} {
		i := m.hit(target.x, target.y)
		if i < 0 || items[i].id != target.want {
			t.Errorf("missing home control at %d,%d", target.x, target.y)
		}
	}
	if m.hit(301, 88) != -1 || items[len(items)-1].id != exitItem {
		t.Fatal("refresh overlaps the reading or exit is not last")
	}
	m.page = intervals
	m.view.Interval = 60
	rows := m.items()
	if len(rows) != 5 || !rows[3].checked || rows[1].checked {
		t.Fatal(rows)
	}
}

func TestSliderDragAndAcknowledgment(t *testing.T) {
	v := app.View{Band: light.NewBand(50, 12)}
	m := menu{page: home}
	now := time.Now()
	m.update(v, false, now)
	at := func(n int) int { return int(math.Round(railX(float64(n)))) }
	if m.beginDrag(at(62), railY) {
		t.Fatal("found a handle to the right of the threshold")
	}
	if !m.beginDrag(at(38), railY) {
		t.Fatal("left handle missed")
	}
	m.dragTo(at(-10))
	if b := m.band(); b.Lower() != 0 || b.Threshold != 50 {
		t.Fatal("left handle did not stop at zero", b)
	}
	m.dragTo(at(67))
	if m.band() != light.NewBand(50, 5) {
		t.Fatal("handles merged", m.band())
	}
	m.dragTo(at(24))
	cmd, changed := m.commitBand(m.editor.draft)
	if !changed || cmd.Band != light.NewBand(50, 26) {
		t.Fatal(cmd)
	}
	m.update(v, false, now)
	if m.band() != cmd.Band {
		t.Fatal("old sensor update displaced the new band")
	}
	if !m.beginDrag(at(50), railY) {
		t.Fatal("threshold missed")
	}
	m.dragTo(at(110))
	if m.band() != (light.Band{Threshold: 100, Tolerance: 26}) {
		t.Fatal("right limit", m.band())
	}
	m.dragTo(at(-20))
	if m.band() != light.NewBand(5, 5) {
		t.Fatal("left limit", m.band())
	}
	m.dragTo(at(48))
	if m.band() != light.NewBand(48, 26) {
		t.Fatal("margin lost going back within the same drag", m.band())
	}
	m.editor.dragging = false // Capture lost. Discard just the active gesture.
	if m.band() != cmd.Band {
		t.Fatal("cancelled drag altered committed band")
	}
	latest, _ := m.commitBand(moveHandle(m.band(), thresholdItem, 1))
	v.Band, v.BandEdit = cmd.Band, cmd.Edit
	m.update(v, false, now)
	if m.band() != latest.Band {
		t.Fatal("late acknowledgement displaced newer edit")
	}
	v.Band, v.BandEdit = latest.Band, latest.Edit
	m.update(v, false, now)
	if m.editor.pending != 0 || m.band() != latest.Band {
		t.Fatal("edit never acknowledged")
	}
	if _, changed := m.commitBand(m.band()); changed {
		t.Fatal("click without a move wrote settings")
	}
}

func TestMeterLabelAtBufferEdges(t *testing.T) {
	for _, tc := range []struct {
		percent float64
		label   string
	}{
		{math.Nextafter(45, 0), "44 %"}, {45, "45 %"},
		{math.Nextafter(50, 0), "49 %"}, {50, "50 %"}, {100, "100 %"},
	} {
		if got := percentLabel(tc.percent); got != tc.label {
			t.Errorf("reading %v rendered as %q, want %q", tc.percent, got, tc.label)
		}
	}
}

func TestLanguageMenu(t *testing.T) {
	m := menu{page: languages, view: app.View{Language: "ru", Text: i18n.Load("../i18n/locales", "ru", "en-US")}}
	items := m.items()
	if len(items) != 4 || !items[3].checked || items[1].checked || items[1].title != "Как в Windows" {
		t.Fatal(items)
	}
	m.view.Language = "auto"
	m.view.Text = i18n.Load("../i18n/locales", "auto", "fr-FR")
	items = m.items()
	if !items[1].checked || items[1].title != "Use Windows language" || items[1].detail != "English" {
		t.Fatal(items)
	}
}

// Render through the same native entry point as WM_PAINT. This catches
// ABI/coordinate regressions that would otherwise leave a working but blank tray menu.
func TestRenderMenu(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var draw drawing
	if !draw.start() {
		t.Fatal("GDI+ startup")
	}
	defer draw.stop()
	now := time.Now()
	v := app.View{
		ThemeKnown: true, Startup: true, Interval: 20,
		CameraID: "A", CameraName: "Logi C270 HD WebCam",
		Devices:    []camera.Camera{{ID: "A", Name: "Logi C270 HD WebCam"}, {ID: "B", Name: "Встроенная камера"}},
		HasReading: true, Band: light.NewBand(50, 12), Language: "auto",
	}
	for _, lang := range []string{"ru", "en"} {
		v.Text = i18n.Load("../i18n/locales", lang, "")
		v.Devices[1].Name = "Встроенная камера"
		if lang == "en" {
			v.Devices[1].Name = "Integrated camera"
		}
		for _, tc := range []struct {
			name             string
			page             page
			light, automatic bool
			percent          float64
		}{
			// The two README screenshots show opposite themes at the same reading.
			{"light", home, true, true, 47},
			{"dark", home, false, true, 47},
			{"", home, true, false, 68}, // Also exercise the manual controls.
			{"settings", options, false, true, 27},
			{"cameras", cameras, true, false, 68},
			{"intervals", intervals, false, true, 27},
			{"language", languages, true, false, 68},
		} {
			v.Light, v.Automatic = tc.light, tc.automatic
			v.Reading = light.Reading{Source: light.Frame, Percent: tc.percent}
			m := menu{page: tc.page, hot: -1}
			m.update(v, false, now)
			for _, scale := range []float64{1, 1.25, 1.5, 2} {
				img := renderMenu(t, &draw, &m, scale)
				want := colors(tc.light)
				pixel := func(x, y int) color {
					p := img.RGBAAt(int(math.Round(float64(x)*scale)), int(math.Round(float64(y)*scale)))
					return color(p.R)<<16 | color(p.G)<<8 | color(p.B)
				}
				if pixel(2, 2) != want.bg {
					t.Fatalf("%s at %gx: background %x", tc.name, scale, pixel(2, 2))
				}
				if tc.page == home {
					rail := want.off
					if v.Automatic {
						rail = want.accent
					}
					if pixel(21, 94) != want.card || pixel(323, 270) != rail {
						t.Fatalf("%s at %gx: card or switch not painted", tc.name, scale)
					}
					if pixel(55, railY) != want.track || pixel(160, railY) != want.accent || pixel(207, railY) != want.track {
						t.Fatalf("%s at %gx: expected only the track between the two handles to be highlighted", tc.name, scale)
					}
					// A solid ink pixel inside this text-only region catches a
					// missing text pass on both a DIB and fractional DPI layouts.
					hasText := false
					minX, maxX := int(60*scale), int(187*scale)
					minY, maxY := int(10*scale), int(32*scale)
					for y := minY; y < maxY && !hasText; y++ {
						for x := minX; x < maxX; x++ {
							pt := img.RGBAAt(x, y)
							if (color(pt.R)<<16 | color(pt.G)<<8 | color(pt.B)) == want.text {
								hasText = true
								break
							}
						}
					}
					if !hasText {
						t.Fatalf("%s at %gx: no solid title glyphs", tc.name, scale)
					}
				}
				if dir := os.Getenv("AUTOLIGHTER_PREVIEW_DIR"); dir != "" && scale == 1 && tc.name != "" {
					if lang == "en" {
						dir = filepath.Join(dir, "en")
					}
					if err := os.MkdirAll(dir, 0755); err != nil {
						t.Fatal(err)
					}
					f, err := os.Create(filepath.Join(dir, tc.name+".png"))
					if err != nil {
						t.Fatal(err)
					}
					err = png.Encode(f, img)
					if closeErr := f.Close(); err == nil {
						err = closeErr
					}
					if err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	}
}

func renderMenu(t *testing.T, d *drawing, m *menu, scale float64) *image.RGBA {
	t.Helper()
	w, h := int(math.Round(menuWidth*scale)), int(math.Round(float64(m.height())*scale))
	dc, _, _ := createDC.Call(0)
	if dc == 0 {
		t.Fatal("CreateCompatibleDC")
	}
	defer deleteDC.Call(dc)
	header := struct {
		Size          uint32
		Width, Height int32
		Planes, Bits  uint16
		Rest          [6]uint32
	}{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, Bits: 32}
	var data *byte
	bmp, _, _ := gdi.NewProc("CreateDIBSection").Call(dc, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&data)), 0, 0)
	if bmp == 0 || data == nil {
		t.Fatal("CreateDIBSection")
	}
	defer deleteObject.Call(bmp)
	old, _, _ := selectObject.Call(dc, bmp)
	defer selectObject.Call(dc, old)
	c := d.begin(dc, scale)
	m.paint(c, time.Now())
	c.end()
	gdi.NewProc("GdiFlush").Call() // Complete GDI text writes before reading the DIB memory.
	pix := unsafe.Slice(data, w*h*4)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = pix[i+2], pix[i+1], pix[i], 255
	}
	return img
}
