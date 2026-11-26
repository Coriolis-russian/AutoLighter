package app

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"sync/atomic"
	"time"

	"autolighter/internal/camera"
	"autolighter/internal/i18n"
	"autolighter/internal/light"
	"autolighter/internal/settings"
	"autolighter/internal/system"
)

type Action uint8

const (
	NoAction Action = iota
	SetBand
	SelectLanguage
	ToggleAuto
	ToggleTheme
	ToggleStartup
	SelectInterval
	SelectCamera
	RefreshDevices
	RefreshSystem
	RefreshLanguage
	MenuOpened
	MenuClosed
	RefreshReading
	systemShutdown
	stopEngine
)

type Command struct {
	Action  Action
	ID      string
	Seconds int
	Band    light.Band
	Edit    uint64
}

// View and its slices are immutable after publication. The window never waits
// on a camera driver, a settings write or a Windows theme broadcast.
type View struct {
	Automatic, Light, ThemeKnown, Startup         bool
	Interval                                      int
	Devices                                       []camera.Camera
	CameraID, CameraName                          string
	Reading                                       light.Reading
	HasReading, Measuring                         bool
	Band                                          light.Band
	BandEdit                                      uint64
	Language                                      string
	Text                                          *i18n.Catalog
	Problem, ProblemDetail, Notice, ConfigProblem string
	themePending, themeTarget                     bool
}

func (v View) Prediction(b light.Band) (bool, bool) {
	if !v.HasReading {
		return false, false
	}
	if target, decided := b.Target(v.Reading.Percent); decided {
		return target, true
	}
	if v.Automatic && v.themePending {
		return v.themeTarget, true
	}
	return v.Light, v.ThemeKnown
}

type Engine struct {
	view     atomic.Pointer[View]
	commands chan Command
	done     chan struct{}
	// Closed as soon as the last theme write finishes, before waiting for the camera.
	themeDone   chan struct{}
	shutdownErr error
}

func Start(path string, cfg settings.Config, configErr error, catalog *i18n.Catalog, notify func()) *Engine {
	e := &Engine{commands: make(chan Command, 64), done: make(chan struct{}), themeDone: make(chan struct{})}
	v := View{Light: true, Automatic: cfg.Automatic, Interval: cfg.Interval,
		Band: cfg.Band, Language: cfg.Language, Text: catalog}
	if configErr != nil {
		v.ConfigProblem = "notice.settings.read"
		if errors.Is(configErr, settings.ErrWrite) {
			v.ConfigProblem = "notice.settings.write"
		}
	}
	e.view.Store(&v)
	go e.run(path, cfg, notify)
	return e
}

func (e *Engine) View() View { return *e.view.Load() }
func (e *Engine) Send(command Command) {
	select {
	case e.commands <- command:
	case <-e.done:
	}
}
func (e *Engine) Close() { e.Send(Command{Action: stopEngine}); <-e.done }

// EndSession is called only after Windows confirms the session is ending.
// Going through the command queue honors any mode change made just before shutdown.
func (e *Engine) EndSession(shuttingDownPC bool) error {
	action := stopEngine
	if shuttingDownPC {
		action = systemShutdown
	}
	select {
	case e.commands <- Command{Action: action}:
	case <-e.themeDone:
	}
	<-e.themeDone
	return e.shutdownErr
}

type controller struct {
	path                   string
	cfg                    settings.Config
	view                   View
	noticeUntil            time.Time
	version, themeSequence uint64
	systemLight            bool
	windowsTag             string
	capturing              bool
	menuOpen               bool
	next                   captureJob
	jobs                   chan captureJob
	themes                 chan themeRequest
	probe                  chan struct{}
}

const menuInterval = 3 * time.Second

func (e *Engine) run(path string, cfg settings.Config, notify func()) {
	defer close(e.done)
	ctx, cancel := context.WithCancel(context.Background())
	c := controller{path: path, cfg: cfg, view: e.View(), jobs: make(chan captureJob, 1), themes: make(chan themeRequest, 1), probe: make(chan struct{}, 1)}
	c.view.Startup = system.StartupEnabled()
	results, themeResults := make(chan captured, 1), make(chan themeResult, 1)
	cameraDone := make(chan struct{})
	go func() { defer close(cameraDone); cameraWorker(ctx, c.jobs, results) }()
	writer := &themeWriter{write: system.WriteTheme}
	go themeWorker(ctx, c.themes, c.probe, themeResults, writer)
	c.probe <- struct{}{}
	c.next = captureJob{refresh: true}
	reason := e.eventLoop(&c, results, themeResults, notify)
	cancel()
	e.shutdownErr = writer.finish(reason == systemShutdown && c.cfg.Automatic)
	close(e.themeDone)
	// Let WinRT release the open stream. A stalled driver must not trap Exit.
	select {
	case <-cameraDone:
	case <-time.After(2 * time.Second):
	}
}

func (e *Engine) eventLoop(c *controller, results <-chan captured, themeResults <-chan themeResult, notify func()) Action {
	timer := time.NewTicker(time.Duration(c.cfg.Interval) * time.Second)
	defer timer.Stop()
	for {
		c.dispatch()
		if c.view.Notice != "" && time.Now().After(c.noticeUntil) {
			c.view.Notice = ""
		}
		snapshot := c.view
		if !reflect.DeepEqual(e.view.Load(), &snapshot) {
			e.view.Store(&snapshot)
			notify()
		}
		select {
		case cmd := <-e.commands:
			if cmd.Action == stopEngine || cmd.Action == systemShutdown {
				return cmd.Action
			}
			c.command(cmd, timer)
		case <-timer.C:
			if !c.capturing {
				c.queueSample()
			}
		case r := <-results:
			c.capturing = false
			c.view.Measuring = false
			if r.version == c.version {
				c.accept(r)
			}
		case r := <-themeResults:
			if r.sequence != 0 && r.sequence == c.themeSequence {
				c.view.themePending = false
			}
			if r.err == nil {
				c.view.Light, c.view.ThemeKnown = r.theme.AppsLight, true
				c.systemLight = r.theme.SystemLight
				c.reconcile()
			} else if r.sequence != 0 {
				c.notice("notice.theme", 6*time.Second)
			}
		}
	}
}

func (c *controller) dispatch() {
	if c.capturing || (!c.next.refresh && c.next.sample == noSample) {
		return
	}
	job := c.next
	job.version, job.cameraID = c.version, c.cfg.CameraID
	c.next, c.capturing = captureJob{}, true
	c.view.Measuring = job.sample != noSample
	c.jobs <- job
}

func (c *controller) queueSample() {
	if c.menuOpen {
		c.next.sample = webcamFrame
	} else if c.next.sample == noSample {
		c.next.sample = preferSensor
	}
}

func (c *controller) notice(text string, duration time.Duration) {
	c.view.Notice, c.noticeUntil = text, time.Now().Add(duration)
}

func (c *controller) save() {
	if err := c.cfg.Save(c.path); err != nil {
		c.view.ConfigProblem = "notice.settings.write"
	} else {
		c.view.ConfigProblem = ""
	}
}

func (c *controller) requestTheme(apply, light bool) {
	c.themeSequence++
	c.view.themePending, c.view.themeTarget = apply, light
	select {
	case <-c.themes:
	default:
	}
	c.themes <- themeRequest{c.themeSequence, apply, light}
}

func (c *controller) reconcile() {
	if !c.cfg.Automatic {
		return
	}
	if !c.view.HasReading {
		if c.view.themePending {
			c.requestTheme(false, false)
		}
		return
	}
	// A reading back inside the buffer keeps the last crossing, even while
	// the worker is still applying that theme to Windows.
	target, decided := c.cfg.Band.Target(c.view.Reading.Percent)
	if !decided || (c.view.themePending && c.view.themeTarget == target) {
		return
	}
	if !c.view.themePending && c.view.ThemeKnown && c.view.Light == target && c.systemLight == target {
		return
	}
	c.requestTheme(true, target)
}

func (c *controller) command(cmd Command, timer *time.Ticker) {
	switch cmd.Action {
	case MenuOpened:
		if !c.menuOpen {
			c.menuOpen = true
			timer.Reset(menuInterval)
			c.queueSample()
		}
	case MenuClosed:
		if c.menuOpen {
			c.menuOpen = false
			timer.Reset(time.Duration(c.cfg.Interval) * time.Second)
		}
	case RefreshReading:
		// Several clicks during one exposure request just one fresh follow-up frame.
		c.next.sample = webcamFrame
	case SetBand:
		c.cfg.Band = light.NewBand(cmd.Band.Threshold, cmd.Band.Tolerance)
		c.view.Band, c.view.BandEdit = c.cfg.Band, cmd.Edit
		c.reconcile()
		c.save()
	case SelectLanguage:
		if !i18n.ValidPreference(cmd.ID) {
			return
		}
		c.cfg.Language, c.view.Language = cmd.ID, cmd.ID
		c.reloadLanguage()
		c.save()
	case ToggleAuto:
		c.cfg.Automatic = !c.cfg.Automatic
		c.view.Automatic = c.cfg.Automatic
		if c.cfg.Automatic {
			c.queueSample()
			c.reconcile()
		} else if c.view.themePending {
			c.requestTheme(false, false)
		}
		c.save()
	case ToggleTheme:
		if c.cfg.Automatic || !c.view.ThemeKnown {
			return
		}
		current := c.view.Light
		if c.view.themePending {
			current = c.view.themeTarget
		}
		c.requestTheme(true, !current)
	case ToggleStartup:
		if err := system.SetStartup(!system.StartupEnabled()); err != nil {
			c.notice("notice.startup", 8*time.Second)
		}
		c.view.Startup = system.StartupEnabled()
	case SelectInterval:
		if !slices.Contains(settings.Intervals, cmd.Seconds) {
			return
		}
		c.cfg.Interval, c.view.Interval = cmd.Seconds, cmd.Seconds
		if !c.menuOpen {
			timer.Reset(time.Duration(cmd.Seconds) * time.Second)
		}
		c.save()
	case SelectCamera:
		if selectCamera(c.view.Devices, cmd.ID).ID == "" || cmd.ID == "" {
			return
		}
		c.cfg.CameraID = cmd.ID
		c.version++ // Any pending frame belongs to the previous selection.
		c.view.CameraID, c.view.CameraName = cmd.ID, selectCamera(c.view.Devices, cmd.ID).Name
		c.clearReading()
		c.view.Notice, c.view.Problem = "", ""
		c.next = captureJob{}
		c.queueSample()
		c.reconcile()
		c.save()
	case RefreshDevices:
		c.next.refresh = true
	case RefreshLanguage:
		if c.cfg.Language == "auto" && i18n.WindowsLanguage() != c.windowsTag {
			c.reloadLanguage()
		}
	case RefreshSystem:
		c.view.Startup = system.StartupEnabled()
		select {
		case c.probe <- struct{}{}:
		default:
		}
	}
}

func (c *controller) reloadLanguage() {
	c.windowsTag = i18n.WindowsLanguage()
	c.view.Text = i18n.Load(filepath.Join(filepath.Dir(c.path), "locales"), c.cfg.Language, c.windowsTag)
}

func (c *controller) clearReading() {
	c.view.Reading, c.view.HasReading = light.Reading{}, false
	c.view.ProblemDetail = ""
}

func (c *controller) accept(r captured) {
	c.view.Devices = r.devices
	if c.view.CameraID != r.selected.ID {
		c.clearReading()
		c.reconcile()
	}
	c.view.CameraID, c.view.CameraName = r.selected.ID, r.selected.Name
	if r.err != nil || r.selected.ID == "" {
		c.clearReading()
		switch {
		case r.err != nil:
			c.view.Problem, c.view.ProblemDetail = camera.Failure(r.err)
		case c.cfg.CameraID != "":
			c.view.Problem = "camera.missing"
		default:
			c.view.Problem = "camera.connect"
		}
		c.reconcile()
		return
	}
	if r.sample == noSample {
		if !c.view.HasReading {
			c.queueSample()
		}
		return
	}
	c.view.Problem, c.view.ProblemDetail, c.view.Reading, c.view.HasReading = "", "", r.reading, true
	c.reconcile()
}
