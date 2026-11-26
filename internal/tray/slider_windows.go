package tray

import (
	"math"
	"strconv"
	"strings"

	"autolighter/internal/app"
	"autolighter/internal/light"
)

const (
	railStart = 36
	railWidth = menuWidth - 2*railStart
	railY     = 127
)

// A drag stays local to the window. Only its final value is sent to the
// controller. Pending keeps it on screen until the controller acknowledges it.
type bandEditor struct {
	dragging     bool
	handle       itemID
	anchorX      int
	start, draft light.Band
	pending      uint64
	sent         light.Band
}

func (m *menu) band() light.Band {
	if m.editor.dragging {
		return m.editor.draft
	}
	if m.editor.pending != 0 {
		return m.editor.sent
	}
	return m.view.Band
}

func railX(percent float64) float64 { return railStart + percent*railWidth/100 }

func percentLabel(percent float64) string {
	// Both edges are whole percentages. Rounding up could display a crossing
	// before the reading actually reaches the edge.
	return strconv.Itoa(int(percent)) + " %"
}

func (m *menu) handleAt(x, y int) (itemID, bool) {
	if m.page != home || y < railY-13 || y > railY+13 {
		return 0, false
	}
	b := m.band()
	threshold := math.Abs(float64(x) - railX(float64(b.Threshold)))
	left := math.Abs(float64(x) - railX(float64(b.Lower())))
	switch {
	case threshold <= 11 && threshold <= left:
		return thresholdItem, true
	case left <= 10:
		return toleranceItem, true
	default:
		return 0, false
	}
}

func (m *menu) beginDrag(x, y int) bool {
	handle, ok := m.handleAt(x, y)
	if !ok {
		return false
	}
	b := m.band()
	m.editor.start, m.editor.draft, m.editor.handle = b, b, handle
	m.editor.anchorX, m.editor.dragging = x, true
	return true
}

func moveHandle(b light.Band, handle itemID, delta int) light.Band {
	if handle == toleranceItem {
		return light.NewBand(b.Threshold, b.Tolerance-delta)
	}
	return light.NewBand(b.Threshold+delta, b.Tolerance)
}

func (m *menu) dragTo(x int) {
	delta := int(math.Round(float64(x-m.editor.anchorX) * 100 / railWidth))
	m.editor.draft = moveHandle(m.editor.start, m.editor.handle, delta)
}

func (m *menu) commitBand(b light.Band) (app.Command, bool) {
	m.editor.dragging = false
	if b == m.band() {
		return app.Command{}, false
	}
	m.editor.pending = max(m.view.BandEdit, m.editor.pending) + 1
	m.editor.sent = b
	return app.Command{Action: app.SetBand, Band: b, Edit: m.editor.pending}, true
}

func predictionKey(light bool) string {
	if light {
		return "prediction.light"
	}
	return "prediction.dark"
}

func (m *menu) meter(c *canvas, p palette, refreshHot bool) {
	v, b := m.view, m.band()
	t := v.Text.T
	c.round(16, 62, 336, 170, 15, p.card)
	label := t("meter")
	if v.HasReading && v.Reading.Source == light.Sensor {
		label = strings.ReplaceAll(t("meter.lux"), "{lux}", strconv.FormatFloat(v.Reading.Lux, 'f', 0, 64))
	}
	c.text(label, 31, 72, 173, 29, 14, true, p.cardText, 0)
	value := "—"
	if v.HasReading {
		value = percentLabel(v.Reading.Percent)
		// The live reading sits above the rail, clear of both draggable handles.
		x := railX(v.Reading.Percent)
		c.triangle(x, railY-10, 4, p.sun)
	}
	c.text(value, 208, 65, 96, 44, 24, true, p.cardText, 2)

	left := railX(float64(b.Lower()))
	threshold := railX(float64(b.Threshold))
	c.round(railStart, railY-3, railWidth, 6, 3, p.track)
	c.round(left, railY-4, threshold-left, 8, 4, p.accent)
	c.round(left-4, railY-7, 8, 14, 3, p.cardText)
	c.line(left, railY-3, left, railY+3, 1.4, p.card)
	c.disc(threshold, railY, 9, p.card)
	c.disc(threshold, railY, 7.4, p.accent)
	c.disc(threshold, railY, 2.3, p.knob)
	c.text("0%", 29, 138, 53, 18, 11, false, p.cardMuted, 0)
	c.text("100%", 281, 138, 57, 18, 11, false, p.cardMuted, 2)
	c.line(181, 164, 181, 191, 1, p.track)

	status := t("meter.hint")
	switch {
	case v.ConfigProblem != "":
		status = t(v.ConfigProblem)
	case v.Notice != "":
		status = t(v.Notice)
	case v.Measuring && (refreshHot || !v.HasReading):
		status = t("meter.measuring")
	case v.Problem != "":
		status = t(v.Problem)
		if v.ProblemDetail != "" {
			status += " · " + v.ProblemDetail
		}
	case !v.HasReading:
		status = t("camera.wait")
	case refreshHot:
		status = t("meter.refresh")
	}
	c.text(status, 29, 199, 311, 28, 12, false, p.cardMuted, 0)
}

func (m *menu) drawHandleLabel(c *canvas, p palette, r item, hot bool) {
	x, y := float64(r.x), float64(r.y)
	if hot {
		c.round(x, y, float64(r.w), float64(r.h), 8, blend(p.card, p.accent, 0.12))
	}
	b := m.band()
	value := percentLabel(float64(b.Threshold))
	if r.id == thresholdItem {
		c.disc(x+13, y+21, 5.5, p.accent)
		c.disc(x+13, y+21, 1.8, p.knob)
	} else {
		value = strings.ReplaceAll(m.view.Text.T("meter.tolerance.value"), "{points}", strconv.Itoa(b.Tolerance))
		c.round(x+10, y+16, 6, 10, 2, p.cardText)
	}
	c.text(r.title, x+25, y+2, float64(r.w)-27, 17, 11.5, false, p.cardMuted, 0)
	c.text(value, x+24, y+17, float64(r.w)-27, 24, 16, true, p.cardText, 0)
}
