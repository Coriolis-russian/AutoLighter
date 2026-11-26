package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"autolighter/internal/camera"
	"autolighter/internal/light"
	"autolighter/internal/settings"
)

func TestHysteresisUsesCurrentWindowsTheme(t *testing.T) {
	cfg := settings.Defaults()
	c := controller{cfg: cfg, path: filepath.Join(t.TempDir(), "settings.ini"), themes: make(chan themeRequest, 1),
		view: View{Band: cfg.Band, ThemeKnown: true, Light: true}, systemLight: true}
	r := captured{captureJob: captureJob{sample: preferSensor}, selected: camera.Camera{ID: "A"}}
	sample := func(value float64) { r.reading = light.Reading{Percent: value, Source: light.Frame}; c.accept(r) }
	target := func(want bool) {
		t.Helper()
		select {
		case req := <-c.themes:
			if !req.apply || req.light != want {
				t.Fatalf("unexpected theme %+v", req)
			}
			c.view.Light, c.systemLight, c.view.themePending = want, want, false
		default:
			t.Fatal("missing theme request")
		}
	}
	quiet := func() {
		t.Helper()
		if len(c.themes) != 0 {
			t.Fatal("unexpected theme request")
		}
	}
	sample(40)
	if pred, known := c.view.Prediction(c.cfg.Band); !known || pred {
		t.Fatal("manual preview", c.view)
	}
	quiet()
	c.command(Command{Action: ToggleAuto}, nil)
	target(false)
	for _, value := range []float64{45, 48, 49.99} {
		sample(value)
		quiet()
	}
	sample(50)
	target(true)
	for _, value := range []float64{53, 49, 45.01, 45} {
		sample(value)
		quiet()
	}
	sample(44.99)
	target(false)
	// A theme that the user changed in Windows is preserved inside the band.
	sample(47)
	c.view.Light, c.systemLight = true, true
	c.reconcile()
	quiet()
	if pred, known := c.view.Prediction(c.cfg.Band); !pred || !known {
		t.Fatal("external theme was lost")
	}
	c.command(Command{Action: ToggleTheme}, nil)
	quiet()
	c.command(Command{Action: SetBand, Band: light.NewBand(70, 10), Edit: 2}, nil)
	target(false)
	got, err := settings.Load(c.path)
	if err != nil || got.Band != light.NewBand(70, 10) || c.view.BandEdit != 2 {
		t.Fatal(got, err)
	}
}

func TestPendingThemeInBufferAndOnCameraLoss(t *testing.T) {
	cfg := settings.Defaults()
	cfg.Automatic = true
	c := controller{cfg: cfg, themes: make(chan themeRequest, 1), view: View{Band: cfg.Band, Automatic: true}}
	r := captured{captureJob: captureJob{sample: preferSensor}, selected: camera.Camera{ID: "A"}, reading: light.Reading{Percent: 47}}
	c.accept(r)
	if _, known := c.view.Prediction(cfg.Band); known || len(c.themes) != 0 {
		t.Fatal("guessed unknown theme")
	}
	// A slow Windows theme change must survive readings that return to the
	// buffer. Only crossing the opposite edge replaces that request.
	for _, crossing := range []struct {
		percent float64
		light   bool
	}{{44.99, false}, {50, true}} {
		r.reading.Percent = crossing.percent
		c.accept(r)
		r.reading.Percent = 45
		c.accept(r)
		if next, ok := c.view.Prediction(cfg.Band); !ok || next != crossing.light {
			t.Fatalf("lost the pending theme in the buffer after reading %v", crossing.percent)
		}
		select {
		case req := <-c.themes:
			if !req.apply || req.light != crossing.light {
				t.Fatal("wrong pending theme", req)
			}
		default:
			t.Fatal("missing theme request")
		}
	}
	r.err = errors.New("disconnected")
	c.accept(r)
	if c.view.HasReading || c.view.Problem != "camera.failed" {
		t.Fatal("missing camera failure", c.view)
	}
	select {
	case req := <-c.themes:
		if req.apply {
			t.Fatal("applied a queued theme after losing the camera", req)
		}
	default:
		t.Fatal("missing cancellation after camera loss")
	}
}

func TestLanguageChangePersistsAndUpdatesView(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "locales"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "locales", "ru.ini"), []byte("settings=С диска\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c := controller{cfg: settings.Defaults(), path: filepath.Join(dir, "settings.ini")}
	c.command(Command{Action: SelectLanguage, ID: "ru"}, nil)
	if c.view.Text.T("settings") != "С диска" || c.view.Language != "ru" {
		t.Fatal(c.view)
	}
	if cfg, err := settings.Load(c.path); err != nil || cfg.Language != "ru" {
		t.Fatal(cfg, err)
	}
	c.command(Command{Action: SelectLanguage, ID: "en"}, nil)
	if c.view.Text.T("settings") != "Settings" {
		t.Fatal("switch required a restart")
	}
	c.command(Command{Action: SelectLanguage, ID: "../../other"}, nil)
	if c.view.Language != "en" {
		t.Fatal("accepted an invalid preference")
	}
}
