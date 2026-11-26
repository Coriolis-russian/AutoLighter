package tray

import (
	"math"
	"strconv"
	"time"

	"autolighter/internal/app"
	"autolighter/internal/settings"
)

const menuWidth = 368
const maxDevices = 6

type page int

const (
	home page = iota
	options
	cameras
	intervals
	languages
)

type itemID int

const (
	thresholdItem itemID = iota
	toleranceItem
	autoSwitch
	themeSwitch
	openSettings
	backItem
	openCameras
	openIntervals
	startupItem
	exitItem
	deviceItem
	intervalItem
	openLanguages
	languageItem
	refreshItem
)

type area struct{ x, y, w, h int }

func (r area) contains(x, y int) bool { return x >= r.x && y >= r.y && x < r.x+r.w && y < r.y+r.h }

type item struct {
	id itemID
	area
	title, detail     string
	icon              glyph
	checked, disabled bool
	value             int
	key               string
}
type motion struct {
	from, to float64
	start    time.Time
}

const slideTime = 190 * time.Millisecond

func (m motion) value(now time.Time) float64 {
	t := max(0, min(1, float64(now.Sub(m.start))/float64(slideTime)))
	ease := t * t * (3 - 2*t)
	return m.from + (m.to-m.from)*ease
}
func (m *motion) aim(on, animate bool, now time.Time) {
	target := 0.0
	if on {
		target = 1
	}
	if !animate {
		*m = motion{from: target, to: target}
		return
	}
	if m.to != target {
		*m = motion{from: m.value(now), to: target, start: now}
	}
}
func (m motion) moving(now time.Time) bool { return m.from != m.to && now.Sub(m.start) < slideTime }

type menu struct {
	page        page
	hot, scroll int
	view        app.View
	auto, theme motion
	editor      bandEditor
}

func (m *menu) update(view app.View, animate bool, now time.Time) {
	m.view = view
	if view.BandEdit >= m.editor.pending {
		m.editor.pending = 0
	}
	m.scroll = max(0, min(m.scroll, len(view.Devices)-maxDevices))
	m.auto.aim(view.Automatic, animate, now)
	m.theme.aim(!view.Light, animate, now)
}
func (m *menu) secondsLabel(n int) string {
	return m.view.Text.T("interval." + strconv.Itoa(n))
}
func (m *menu) height() int {
	switch m.page {
	case home:
		return 455
	case options:
		return 356
	case intervals:
		return 276
	case languages:
		return 228
	default:
		return 80 + max(1, min(maxDevices, len(m.view.Devices)))*48
	}
}
func (m *menu) items() []item {
	v := m.view
	t := v.Text.T
	if m.page == home {
		pred := t("prediction.wait")
		if target, known := v.Prediction(m.band()); known {
			pred = t(predictionKey(target))
		}
		theme := t("theme.dark")
		if v.Light {
			theme = t("theme.light")
		}
		if !v.ThemeKnown {
			theme = t("theme.reading")
		}
		return []item{
			{id: refreshItem, area: area{313, 72, 30, 30}, title: t("meter.refresh"), icon: refreshGlyph},
			{id: thresholdItem, area: area{25, 156, 151, 42}, title: t("meter.threshold")},
			{id: toleranceItem, area: area{182, 156, 160, 42}, title: t("meter.tolerance")},
			{id: autoSwitch, area: area{12, 245, 344, 51}, title: t("auto"), detail: pred, icon: automatic},
			{id: themeSwitch, area: area{12, 298, 344, 51}, title: t("theme"), detail: theme, icon: appearance, disabled: v.Automatic || !v.ThemeKnown},
			{id: openSettings, area: area{12, 361, 344, 42}, title: t("settings"), icon: gear},
			{id: exitItem, area: area{12, 405, 344, 42}, title: t("exit.program"), icon: powerGlyph},
		}
	}
	out := []item{{id: backItem, area: area{14, 14, 34, 34}, icon: leftArrow}}
	row := func(id itemID, y int, title, detail string, icon glyph) item {
		return item{id: id, area: area{12, y, 344, 48}, title: title, detail: detail, icon: icon}
	}
	switch m.page {
	case options:
		name := v.CameraName
		if name == "" {
			name = t("camera.choose")
		}
		lang := t("language.name")
		if v.Language == "auto" {
			lang = t("language.auto") + " · " + lang
		}
		boot := row(startupItem, 225, t("startup"), t("startup.detail"), startupGlyph)
		boot.checked = v.Startup
		out = append(out, row(openCameras, 63, t("camera"), name, cameraGlyph), row(openIntervals, 117, t("interval"), m.secondsLabel(v.Interval), clockGlyph),
			row(openLanguages, 171, t("language"), lang, globeGlyph), boot, row(exitItem, 296, t("exit"), "", powerGlyph))
	case cameras:
		for i := m.scroll; i < min(len(v.Devices), m.scroll+maxDevices); i++ {
			d := v.Devices[i]
			r := row(deviceItem, 63+(i-m.scroll)*48, d.Name, "", cameraGlyph)
			if r.title == "" {
				r.title = t("camera")
			}
			r.key, r.checked = d.ID, d.ID == v.CameraID
			out = append(out, r)
		}
	case intervals:
		for i, n := range settings.Intervals {
			r := row(intervalItem, 63+i*48, m.secondsLabel(n), "", clockGlyph)
			r.value, r.checked = n, n == v.Interval
			out = append(out, r)
		}
	case languages:
		for i, code := range []string{"auto", "en", "ru"} {
			r := row(languageItem, 63+i*48, t("language."+code), "", globeGlyph)
			r.key, r.checked = code, code == v.Language
			if code == "auto" && r.checked {
				r.detail = t("language.name")
			}
			out = append(out, r)
		}
	}
	return out
}
func (m *menu) hit(x, y int) int {
	handle, onTrack := m.handleAt(x, y)
	for i, r := range m.items() {
		if !r.disabled && (r.contains(x, y) || onTrack && r.id == handle) {
			return i
		}
	}
	return -1
}

func (m *menu) paint(c *canvas, now time.Time) {
	p := colors(m.view.Light)
	t := m.view.Text.T
	items := m.items()
	clearGraphics.Call(c.g, p.bg.arg())
	if m.page == home {
		c.logo(19, 16, 32)
		c.text("AutoLighter", 59, 7, 275, 30, 19, true, p.text, 0)
		cameraName := m.view.CameraName
		if cameraName == "" {
			cameraName = t("camera")
		}
		c.text(cameraName, 60, 32, 280, 18, 13, false, p.muted, 0)
		refreshHot := m.hot >= 0 && m.hot < len(items) && items[m.hot].id == refreshItem
		m.meter(c, p, refreshHot)
		c.line(23, 355, 345, 355, 1, p.divider)
	} else {
		title := t(map[page]string{options: "settings", cameras: "camera", intervals: "interval", languages: "language"}[m.page])
		c.text(title, 56, 10, 292, 41, 20, true, p.text, 0)
		c.line(20, 57, 348, 57, 1, p.divider)
		if m.page == options {
			c.line(23, 285, 345, 285, 1, p.divider)
		}
		if m.page == cameras && len(m.view.Devices) == 0 {
			c.text(t("camera.empty"), 24, 64, 320, 45, 14, false, p.muted, 0)
		}
		if m.page == cameras && len(m.view.Devices) > maxDevices {
			h := float64(maxDevices * 48)
			thumb := h * maxDevices / float64(len(m.view.Devices))
			y := 64 + (h-thumb)*float64(m.scroll)/float64(len(m.view.Devices)-maxDevices)
			c.round(360, 64, 3, h, 1.5, p.divider)
			c.round(360, y, 3, thumb, 1.5, p.muted)
		}
	}
	for i, r := range items {
		m.drawItem(c, p, r, i == m.hot, now)
	}
}
func (m *menu) drawItem(c *canvas, p palette, r item, hot bool, now time.Time) {
	x, y, w, h := float64(r.x), float64(r.y), float64(r.w), float64(r.h)
	ink, muted := p.text, p.muted
	if r.disabled {
		ink = blend(p.text, p.bg, 0.3)
		muted = blend(p.muted, p.bg, 0.22)
	}
	if r.id == thresholdItem || r.id == toleranceItem {
		m.drawHandleLabel(c, p, r, hot)
		return
	}
	if r.id == refreshItem {
		fill, fg := blend(p.card, p.accent, 0.09), p.cardMuted
		if hot {
			fill, fg = blend(p.card, p.accent, 0.23), p.cardText
		}
		if m.view.Measuring {
			fill, fg = p.accent, p.knob
		}
		c.round(x+2, y+2, w-4, h-4, 8, fill)
		const size = 16
		c.icon(r.icon, x+(w-size)/2, y+(h-size)/2, size, fg)
		return
	}
	if hot && !r.disabled {
		c.round(x, y, w, h, 9, p.hover)
	}
	if r.id == backItem {
		c.icon(leftArrow, x+7, y+7, 20, ink)
		return
	}
	const labelX = 58.0
	c.icon(r.icon, x+13, y+(h-21)/2, 21, muted)
	labelWidth := w - 92
	if r.id == autoSwitch {
		labelWidth = 187
	}
	if r.detail == "" {
		c.text(r.title, labelX, y, labelWidth, h, 14.5, true, ink, 0)
	} else {
		c.text(r.title, labelX, y+3, labelWidth, 24, 14.5, true, ink, 0)
		c.text(r.detail, labelX, y+26, labelWidth, 19, 13, false, muted, 0)
	}
	switch r.id {
	case autoSwitch:
		icon, cl := unknownGlyph, p.muted
		if target, known := m.view.Prediction(m.band()); known {
			if target {
				icon, cl = sun, p.sun
			} else {
				icon, cl = moon, p.moon
			}
		}
		c.icon(icon, 259, y+(h-21)/2, 21, cl)
		m.drawSwitch(c, p, 302, y+(h-23)/2, m.auto.value(now), false)
	case themeSwitch:
		m.drawSwitch(c, p, 302, y+(h-23)/2, m.theme.value(now), r.disabled)
	case startupItem, deviceItem, intervalItem, languageItem:
		if r.checked {
			c.round(316, y+(h-21)/2, 21, 21, 6, p.accent)
			c.icon(checkGlyph, 318, y+(h-17)/2, 17, p.knob)
		} else if r.id == startupItem {
			c.round(316, y+(h-21)/2, 21, 21, 6, p.muted)
			inside := p.bg
			if hot {
				inside = p.hover
			}
			c.round(317.5, y+(h-18)/2, 18, 18, 4.5, inside)
		}
	case openSettings, openIntervals, openCameras, openLanguages:
		c.icon(rightArrow, 319, y+(h-16)/2, 16, p.muted)
	}
}
func (m *menu) drawSwitch(c *canvas, p palette, x, y, t float64, disabled bool) {
	track := blend(p.off, p.accent, t)
	knob := blend(0xffffff, p.knob, t)
	if disabled {
		track = blend(track, p.bg, 0.35)
		knob = blend(knob, p.bg, 0.16)
	}
	c.round(x, y, 43, 23, 11.5, track)
	c.disc(x+11.5+math.Round(20*t), y+11.5, 8, knob)
}
