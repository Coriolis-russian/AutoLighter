package app

import (
	"context"
	"strings"
	"sync"
	"time"

	"autolighter/internal/camera"
	"autolighter/internal/light"
	"autolighter/internal/system"
)

type sampleMode uint8

const (
	noSample sampleMode = iota
	preferSensor
	webcamFrame
)

type captureJob struct {
	version  uint64
	cameraID string
	refresh  bool
	sample   sampleMode
}

type captured struct {
	captureJob
	devices  []camera.Camera
	selected camera.Camera
	reading  light.Reading
	err      error
}

func selectCamera(devices []camera.Camera, id string) camera.Camera {
	for _, d := range devices {
		if id == "" || strings.EqualFold(d.ID, id) {
			return d
		}
	}
	return camera.Camera{}
}

func cameraWorker(ctx context.Context, jobs <-chan captureJob, results chan<- captured) {
	finish, initErr := camera.Open()
	if finish != nil {
		defer finish()
	}
	var devices []camera.Camera
	refresh := true
	for {
		select {
		case <-ctx.Done():
			return
		case job := <-jobs:
			r := captured{captureJob: job, err: initErr}
			if r.err == nil && (refresh || job.refresh || len(devices) == 0) {
				probe, cancel := context.WithTimeout(ctx, 6*time.Second)
				devices, r.err = camera.List(probe)
				cancel()
			}
			r.devices, r.selected = devices, selectCamera(devices, job.cameraID)
			if r.err == nil && r.selected.ID != "" && job.sample != noSample {
				measure := camera.Measure
				if job.sample == webcamFrame {
					measure = camera.MeasureFrame
				}
				probe, cancel := context.WithTimeout(ctx, 8*time.Second)
				r.reading, r.err = measure(probe, r.selected)
				cancel()
			}
			refresh = (r.err != nil && !camera.Skipped(r.err)) || r.selected.ID == ""
			select {
			case results <- r:
			case <-ctx.Done():
				return
			}
		}
	}
}

type themeRequest struct {
	sequence     uint64
	apply, light bool
}
type themeResult struct {
	sequence uint64
	theme    system.Theme
	err      error
}

// Only the registry write is locked. A camera driver or a slow WM_SETTINGCHANGE
// recipient cannot hold up the final theme choice.
type themeWriter struct {
	mu       sync.Mutex
	finished bool
	write    func(bool) error
}

func (w *themeWriter) apply(light bool) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.finished {
		return false, nil
	}
	err := w.write(light)
	return err == nil, err
}

func (w *themeWriter) finish(forceDark bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.finished = true
	if forceDark {
		// Windows reloads these user settings at next sign-in. Broadcasting to
		// windows which are themselves shutting down would delay our reply.
		return w.write(false)
	}
	return nil
}

func themeWorker(ctx context.Context, requests <-chan themeRequest, probe <-chan struct{}, results chan<- themeResult, writer *themeWriter) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		var request themeRequest
		var current system.Theme
		var err error
		var changed bool
		select {
		case <-ctx.Done():
			return
		case request = <-requests:
			// Drain a superseded target before writing either registry value.
			select {
			case request = <-requests:
			default:
			}
			current, err = system.ReadTheme()
			if err == nil && request.apply && (current.AppsLight != request.light || current.SystemLight != request.light) {
				changed, err = writer.apply(request.light)
				if changed {
					current = system.Theme{AppsLight: request.light, SystemLight: request.light}
				}
			}
		case <-tick.C:
			current, err = system.ReadTheme()
		case <-probe:
			current, err = system.ReadTheme()
		}
		select {
		case results <- themeResult{request.sequence, current, err}:
		case <-ctx.Done():
			return
		}
		if changed {
			system.NotifyTheme()
		}
	}
}
