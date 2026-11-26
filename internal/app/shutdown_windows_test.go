package app

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"autolighter/internal/settings"
	"autolighter/internal/system"
	"autolighter/internal/testutil"
)

func TestShutdownUsesLastModeSelection(t *testing.T) {
	testutil.IsolateCurrentUser(t)
	for _, tc := range []struct {
		name         string
		wasAutomatic bool
	}{
		{"enable automatic before shutdown", false},
		{"disable automatic before shutdown", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := settings.Defaults()
			cfg.Automatic, cfg.CameraID = tc.wasAutomatic, "missing-test-camera"
			if err := system.WriteTheme(true); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "settings.ini")
			e := Start(path, cfg, nil, nil, func() {})
			t.Cleanup(e.Close)
			e.Send(Command{Action: ToggleAuto})
			if err := e.EndSession(true); err != nil {
				t.Fatal(err)
			}
			theme, err := system.ReadTheme()
			wantLight := tc.wasAutomatic // Toggling off keeps the original light theme.
			if err != nil || theme.AppsLight != wantLight || theme.SystemLight != wantLight {
				t.Fatalf("theme after toggle and shutdown = %+v, err = %v, want both light settings = %v", theme, err, wantLight)
			}
		})
	}
}

func TestShutdownFinishesAfterPendingThemeWrite(t *testing.T) {
	var writes []bool
	started, release := make(chan struct{}), make(chan struct{})
	writer := themeWriter{write: func(light bool) error {
		if light {
			close(started)
			<-release
		}
		writes = append(writes, light)
		return nil
	}}

	go writer.apply(true)
	<-started
	finished := make(chan error, 1)
	go func() { finished <- writer.finish(true) }()
	close(release)
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	if applied, err := writer.apply(true); applied || err != nil {
		t.Fatalf("applied a late light request: applied=%v, err=%v", applied, err)
	}
	if !slices.Equal(writes, []bool{true, false}) {
		t.Fatalf("theme writes = %v, want light followed by dark", writes)
	}
}

func TestShutdownReportsRegistryFailure(t *testing.T) {
	want := errors.New("registry write failed")
	writer := themeWriter{write: func(bool) error { return want }}
	if err := writer.finish(true); !errors.Is(err, want) {
		t.Fatalf("finish returned %v, want %v", err, want)
	}
	if applied, err := writer.apply(true); applied || err != nil {
		t.Fatalf("writer accepted a request after shutdown: applied=%v, err=%v", applied, err)
	}
}
