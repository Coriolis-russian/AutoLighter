package app

import (
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"autolighter/internal/camera"
	"autolighter/internal/light"
	"autolighter/internal/settings"
	"autolighter/internal/system"
)

// Drive the production event loop with two cameras and a virtual clock.
// No camera, registry write, or wall-clock delay is needed.
func TestCameraSwitchWhileSampleIsInFlight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		first := camera.Camera{ID: "A", Name: "First"}
		second := camera.Camera{ID: "B", Name: "Second"}
		devices := []camera.Camera{first, second}
		cfg := settings.Defaults()
		cfg.CameraID, cfg.Automatic = first.ID, true
		cfg.Band = light.NewBand(60, 5)
		cfgPath := filepath.Join(t.TempDir(), "settings.ini")
		jobs := make(chan captureJob, 1)
		results := make(chan captured, 1)
		themes := make(chan themeRequest, 1)
		c := controller{
			cfg: cfg, path: cfgPath, jobs: jobs, themes: themes,
			view: View{Automatic: true, Interval: cfg.Interval, Band: cfg.Band, ThemeKnown: true, Light: true}, systemLight: true,
			next: captureJob{refresh: true},
		}
		engine := &Engine{commands: make(chan Command, 4), done: make(chan struct{})}
		engine.view.Store(&View{})
		go func() {
			defer close(engine.done)
			engine.eventLoop(&c, results, nil, func() {})
		}()
		defer engine.Close()

		nextJob := func() captureJob {
			t.Helper()
			synctest.Wait()
			select {
			case job := <-jobs:
				return job
			default:
				t.Fatal("expected a camera job")
				return captureJob{}
			}
		}
		finish := func(job captureJob, device camera.Camera, percent float64) {
			results <- captured{captureJob: job, devices: devices, selected: device,
				reading: light.Reading{Source: light.Frame, Percent: percent}}
			synctest.Wait()
		}

		finish(nextJob(), first, 0) // Discovery completes, starting the first sample.
		initial := nextJob()
		engine.Send(Command{Action: SelectCamera, ID: second.ID})
		synctest.Wait()
		finish(initial, first, 95) // The old camera answers after the switch.
		next := nextJob()
		v := engine.View()
		if next.cameraID != second.ID || v.CameraID != second.ID || v.HasReading {
			t.Fatalf("stale sample reached the new camera: job=%+v view=%+v", next, v)
		}
		saved, err := settings.Load(cfgPath)
		if err != nil || saved.CameraID != second.ID || saved.Band != cfg.Band {
			t.Fatalf("camera switch did not persist: %+v, %v", saved, err)
		}
		finish(next, second, 54.99)
		v = engine.View()
		if target, known := v.Prediction(v.Band); !known || target {
			t.Fatalf("prediction just below 55%%: %+v", v)
		}
		select {
		case req := <-themes:
			if !req.apply || req.light {
				t.Fatalf("expected dark theme: %+v", req)
			}
		default:
			t.Fatal("missing theme request")
		}

		engine.Send(Command{Action: SelectInterval, Seconds: 20})
		synctest.Wait()
		time.Sleep(19 * time.Second)
		synctest.Wait()
		if len(jobs) != 0 {
			t.Fatal("polled before the selected interval")
		}
		time.Sleep(time.Second)
		next = nextJob()
		if next.sample != preferSensor || next.cameraID != second.ID {
			t.Fatalf("periodic job: %+v", next)
		}
		time.Sleep(20 * time.Second)
		synctest.Wait()
		if len(jobs) != 0 {
			t.Fatal("started a second read while the camera was busy")
		}
		finish(next, second, 60)
		v = engine.View()
		if target, known := v.Prediction(v.Band); !known || !target {
			t.Fatalf("prediction at the 60%% threshold: %+v", v)
		}
	})
}

func TestManualSwitchReplacesPendingTarget(t *testing.T) {
	c := controller{view: View{Light: true}, themes: make(chan themeRequest, 1)}
	c.command(Command{Action: ToggleTheme}, nil)
	if len(c.themes) != 0 {
		t.Fatal("switched before reading the Windows theme")
	}
	c.view.ThemeKnown = true
	c.command(Command{Action: ToggleTheme}, nil)
	c.command(Command{Action: ToggleTheme}, nil)
	select {
	case req := <-c.themes:
		if !req.apply || !req.light || req.sequence != 2 {
			t.Fatalf("expected the second click to restore light: %+v", req)
		}
	default:
		t.Fatal("missing manual theme request")
	}
}

func TestTraySamplingCadenceAndManualRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := settings.Defaults()
		cfg.Interval = 60
		c := controller{cfg: cfg, view: View{Interval: cfg.Interval},
			path: filepath.Join(t.TempDir(), "settings.ini"), jobs: make(chan captureJob, 1)}
		results := make(chan captured, 1)
		engine := &Engine{commands: make(chan Command, 8), done: make(chan struct{})}
		engine.view.Store(&View{})
		go func() {
			defer close(engine.done)
			engine.eventLoop(&c, results, nil, func() {})
		}()
		defer engine.Close()

		send := func(action Action) { engine.Send(Command{Action: action}); synctest.Wait() }
		take := func(mode sampleMode) captureJob {
			t.Helper()
			synctest.Wait()
			select {
			case job := <-c.jobs:
				if job.sample != mode || !engine.View().Measuring {
					t.Fatalf("unexpected sample %+v", job)
				}
				return job
			default:
				t.Fatal("camera did not start")
				return captureJob{}
			}
		}
		complete := func(job captureJob) {
			results <- captured{captureJob: job, selected: camera.Camera{ID: "A"}, reading: light.Reading{Source: light.Frame, Percent: 63}}
			synctest.Wait()
		}
		quiet := func() {
			t.Helper()
			synctest.Wait()
			if len(c.jobs) != 0 {
				t.Fatal("unexpected camera job")
			}
		}

		send(MenuOpened)
		complete(take(webcamFrame))
		if v := engine.View(); !v.HasReading || v.Measuring || v.Reading.Percent != 63 {
			t.Fatal(v)
		}
		time.Sleep(2 * time.Second)
		send(MenuOpened) // Re-activating an already visible window keeps the clock.
		engine.Send(Command{Action: SelectInterval, Seconds: 300})
		quiet()
		time.Sleep(time.Second)
		complete(take(webcamFrame))
		time.Sleep(500 * time.Millisecond)
		send(RefreshReading)
		slow := take(webcamFrame)
		for range 4 {
			send(RefreshReading)
		}
		time.Sleep(4 * time.Second) // Includes a timer tick during the slow exposure.
		quiet()
		complete(slow)
		complete(take(webcamFrame)) // All extra clicks coalesced into one follow-up.
		quiet()

		send(MenuClosed)
		time.Sleep(299 * time.Second)
		quiet()
		time.Sleep(time.Second)
		background := take(preferSensor)
		send(MenuOpened)
		quiet() // Opening while the background camera worker is busy.
		complete(background)
		complete(take(webcamFrame))
		if saved, err := settings.Load(c.path); err != nil || saved.Interval != 300 || engine.View().Interval != 300 {
			t.Fatal("lost the configured background interval", saved, err)
		}
	})
}

func TestWindowsThemeChangesInsideBand(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := settings.Defaults()
		cfg.Automatic = true
		c := controller{cfg: cfg, themes: make(chan themeRequest, 1), view: View{
			Automatic: true, Band: cfg.Band, HasReading: true, Reading: light.Reading{Percent: 45},
		}}
		engine := &Engine{commands: make(chan Command, 1), done: make(chan struct{})}
		engine.view.Store(&View{})
		observations := make(chan themeResult, 1)
		go func() {
			defer close(engine.done)
			engine.eventLoop(&c, nil, observations, func() {})
		}()
		defer engine.Close()
		for _, lightTheme := range []bool{false, true, false} {
			observations <- themeResult{theme: system.Theme{AppsLight: lightTheme, SystemLight: !lightTheme}}
			synctest.Wait()
			v := engine.View()
			if next, ok := v.Prediction(v.Band); !ok || next != lightTheme || len(c.themes) != 0 {
				t.Fatal("overrode Windows theme within tolerance", v)
			}
		}
	})
}
