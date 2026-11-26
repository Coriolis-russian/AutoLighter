// Package settings stores the user's preferences beside the executable.
package settings

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"autolighter/internal/i18n"
	"autolighter/internal/ini"
	"autolighter/internal/light"
)

var Intervals = []int{5, 20, 60, 300}

type Config struct {
	Automatic bool
	Interval  int
	CameraID  string
	Language  string
	Band      light.Band
}

func Defaults() Config {
	return Config{Interval: 5, Language: "auto", Band: light.NewBand(50, 5)}
}

func Load(path string) (Config, error) {
	cfg := Defaults()
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	values, err := ini.Parse(data)
	if err != nil {
		return cfg, err
	}
	cfg.CameraID = values["camera_id"]
	cfg.Automatic, _ = strconv.ParseBool(values["automatic"])
	if n, err := strconv.Atoi(values["interval_seconds"]); err == nil && slices.Contains(Intervals, n) {
		cfg.Interval = n
	}
	if lang := strings.ToLower(values["language"]); i18n.ValidPreference(lang) {
		cfg.Language = lang
	}
	number := func(key string, fallback int) int {
		n, err := strconv.Atoi(values[key])
		if err != nil {
			return fallback
		}
		return n
	}
	cfg.Band = light.NewBand(number("threshold", cfg.Band.Threshold), number("tolerance", cfg.Band.Tolerance))
	return cfg, nil
}

// Open initializes the portable file once. An existing INI always takes priority.
func Open(path, legacyPath string) (Config, error) {
	cfg, err := Load(path)
	if !errors.Is(err, os.ErrNotExist) {
		return cfg, err
	}
	var importErr error
	if legacyPath != "" {
		cfg, importErr = importLegacy(legacyPath)
		if errors.Is(importErr, os.ErrNotExist) {
			importErr = nil
		}
	}
	if err := cfg.Save(path); err != nil {
		return cfg, fmt.Errorf("%w: %w", ErrWrite, err)
	}
	return cfg, importErr
}

var ErrWrite = errors.New("could not save settings")

func (c Config) Save(path string) error {
	if strings.ContainsAny(c.CameraID, "\r\n\x00") {
		return errors.New("invalid camera ID")
	}
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".autolighter-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = fmt.Fprintf(f, "# AutoLighter (UTF-8)\nautomatic=%t\ninterval_seconds=%d\ncamera_id=%s\nlanguage=%s\nthreshold=%d\ntolerance=%d\n",
		c.Automatic, c.Interval, c.CameraID, c.Language, c.Band.Threshold, c.Band.Tolerance)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
