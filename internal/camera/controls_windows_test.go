package camera

import (
	"context"
	"errors"
	"testing"

	"autolighter/internal/light"
)

type testControls struct {
	settings cameraSettings
	failRead func(int) bool
	onWrite  func(int, setting) error
	writes   []int
}

func (d *testControls) read(i int) (setting, error) {
	if d.failRead != nil && d.failRead(i) {
		return setting{}, errors.New("unreadable control")
	}
	return d.settings[i], nil
}

func (d *testControls) write(i int, s setting) error {
	d.writes = append(d.writes, i)
	if d.onWrite != nil {
		if err := d.onWrite(i, s); err != nil {
			return err
		}
	}
	d.settings[i] = s
	return nil
}

func TestSharedFrameRequiresStableManualSettings(t *testing.T) {
	for _, tc := range []struct {
		name  string
		index int
		value setting
		want  error
	}{
		{"matches", exposure, referenceSettings[exposure], nil},
		{"auto exposure", exposure, setting{-6, auto}, errAutoExposure},
		{"different exposure", exposure, setting{-5, manual}, errSettings},
		{"different gain", gain, setting{20, manual}, errSettings},
		{"automatic gain", gain, setting{0, auto}, errSettings},
		{"backlight on", backlight, setting{1, manual}, errSettings},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, changeDuringFrame := range []bool{false, true} {
				d := &testControls{settings: referenceSettings}
				if !changeDuringFrame {
					d.settings[tc.index] = tc.value
				}
				sampled := false
				r, err := verifiedReading(d, func() (light.Reading, error) {
					sampled = true
					d.settings[tc.index] = tc.value
					return light.Reading{Source: light.Frame, Percent: 60}, nil
				})
				if !errors.Is(err, tc.want) || (r.Source != "") != (tc.want == nil) ||
					sampled != (changeDuringFrame || tc.want == nil) || len(d.writes) != 0 {
					t.Fatalf("change during frame=%v: reading %+v, error %v, sampled %v, writes %v", changeDuringFrame, r, err, sampled, d.writes)
				}
			}
		})
	}
	d := &testControls{settings: referenceSettings, failRead: func(i int) bool { return i == gain }}
	_, err := verifiedReading(d, func() (light.Reading, error) { t.Fatal("read a frame with unknown gain"); return light.Reading{}, nil })
	if !errors.Is(err, errSettings) || len(d.writes) != 0 {
		t.Fatal(err, d.writes)
	}
}

func TestControlledReadingRestoresOriginalSettings(t *testing.T) {
	want := light.Reading{Source: light.Frame, Percent: 15}
	for name, mode := range map[string]uint32{"auto": auto, "manual": manual} {
		original := cameraSettings{{-5, mode}, {20, manual}, {1, manual}}
		for _, scenario := range []string{"success", "frame failed", "cancelled", "client arrived", "never alone", "client during setup", "incomplete snapshot", "partial write", "restore retry", "restore failed"} {
			t.Run(name+"/"+scenario, func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				d := &testControls{settings: original}
				alone := scenario != "never alone"
				if scenario == "incomplete snapshot" {
					d.failRead = func(i int) bool { return i == backlight }
				}
				restoreAttempts := 0
				d.onWrite = func(i int, s setting) error {
					if i == exposure && s == referenceSettings[exposure] {
						d.settings[gain] = setting{13, manual} // exposure can change gain itself
						if scenario == "client during setup" {
							alone = false
						}
					}
					if scenario == "partial write" && i == gain && s == referenceSettings[gain] {
						d.settings[i] = s
						return errors.New("driver applied write and returned failure")
					}
					if i == backlight && s == original[backlight] {
						restoreAttempts++
						if scenario == "restore failed" || (scenario == "restore retry" && restoreAttempts == 1) {
							return errors.New("driver rejected restore")
						}
					}
					return nil
				}
				called := false
				r, err := controlledReading(ctx, d, func() bool { return alone }, func() (light.Reading, error) {
					called = true
					if d.settings != referenceSettings {
						t.Fatal("unverified controls at capture", d.settings)
					}
					switch scenario {
					case "frame failed":
						return light.Reading{}, errors.New("lost stream")
					case "cancelled":
						cancel()
					case "client arrived":
						alone = false
					}
					return want, nil
				})
				success := scenario == "success" || scenario == "restore retry"
				if success && (err != nil || r != want) || !success && (err == nil || r != (light.Reading{})) {
					t.Fatalf("unexpected result: %+v, %v", r, err)
				}
				switch scenario {
				case "never alone", "incomplete snapshot":
					if called || len(d.writes) != 0 {
						t.Fatal("attempted to use camera", d.writes)
					}
				case "partial write", "client during setup":
					if called {
						t.Fatal("sampled after interrupted setup")
					}
				default:
					if !called {
						t.Fatal("failed before reaching the frame")
					}
				}
				if scenario == "restore failed" {
					if !errors.Is(err, errRestore) || d.settings[exposure] != original[exposure] || d.settings[gain] != original[gain] || restoreAttempts != 2 {
						t.Fatal("incomplete restore was not reported", d.settings, err)
					}
				} else if d.settings != original {
					t.Fatalf("left camera at %+v; want %+v", d.settings, original)
				}
				if scenario == "cancelled" && !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			})
		}
	}
}
