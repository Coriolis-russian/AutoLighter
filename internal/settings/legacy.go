package settings

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"autolighter/internal/light"
)

func LegacyPath() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "AutoLighter", "settings.json")
}

func importLegacy(path string) (Config, error) {
	cfg := Defaults()
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	var old struct {
		Automatic bool                                  `json:"automatic"`
		Interval  int                                   `json:"interval_seconds"`
		CameraID  string                                `json:"camera_id"`
		Profiles  map[string]map[light.Source][]float64 `json:"calibration"`
	}
	if err := json.Unmarshal(data, &old); err != nil {
		return cfg, err
	}
	cfg.CameraID, cfg.Automatic = old.CameraID, old.Automatic
	if slices.Contains(Intervals, old.Interval) {
		cfg.Interval = old.Interval
	}
	for id, sources := range old.Profiles {
		if !strings.EqualFold(cfg.CameraID, id) && !(cfg.CameraID == "" && len(old.Profiles) == 1) {
			continue
		}
		// The old app preferred the paired sensor whenever it was available.
		for _, source := range []light.Source{light.Sensor, light.Frame} {
			var marks []float64
			for _, value := range sources[source] {
				if value >= 0 && value <= 100 {
					marks = append(marks, value)
				}
			}
			if len(marks) != 0 {
				last := marks[max(0, len(marks)-3):]
				threshold := slices.Min(last)
				if source == light.Frame {
					threshold = light.FramePercent(threshold)
				}
				cfg.Band = light.NewBand(int(math.Round(threshold)), light.MinTolerance)
				return cfg, nil
			}
		}
	}
	return cfg, nil
}
