package settings

import (
	"autolighter/internal/light"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func put(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestPortableRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.ini")
	cfg, err := Open(path, "")
	if err != nil || cfg != Defaults() {
		t.Fatal(cfg, err)
	}
	cfg.CameraID = `\\?\usb#vid_0023&mi_00;{alpha}=B`
	cfg.Interval, cfg.Automatic, cfg.Language, cfg.Band = 60, true, "ru", light.NewBand(65, 12)
	for _, n := range []int{20, 300} {
		cfg.Interval = n
		if err := cfg.Save(path); err != nil {
			t.Fatal(err)
		}
		got, err := Load(path)
		if err != nil || got != cfg {
			t.Fatalf("%+v, %v", got, err)
		}
	}
}

func TestLoadConstrainsEditedINI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.ini")
	put(t, path, "\ufeff; settings\r\n# sample\r\nlanguage = DE\r\nthreshold=99\r\ntolerance=90\r\ninterval_seconds=12\r\nautomatic=true\r\n")
	cfg, err := Load(path)
	if err != nil || cfg.Language != "auto" || cfg.Interval != 5 || !cfg.Automatic || cfg.Band != (light.Band{Threshold: 99, Tolerance: 90}) {
		t.Fatal(cfg, err)
	}
	put(t, path, "threshold=105\ntolerance=110\n")
	if cfg, err := Load(path); err != nil || cfg.Band != (light.Band{Threshold: 100, Tolerance: 100}) {
		t.Fatal(cfg, err)
	}
	put(t, path, "threshold=text\ntolerance=-2\n")
	if cfg, err := Load(path); err != nil || cfg.Band != Defaults().Band {
		t.Fatal(cfg, err)
	}
}

func TestFirstRunImportsLegacyOnlyOnce(t *testing.T) {
	dir := t.TempDir()
	path, legacy := filepath.Join(dir, "settings.ini"), filepath.Join(dir, "old.json")
	data := `{"automatic":true,"interval_seconds":60,"camera_id":"CAM","calibration":{"cam":{"frame":[2,80,32.6,101,70]},"other":{"frame":[10]}}}`
	put(t, legacy, data)
	cfg, err := Open(path, legacy)
	if err != nil || cfg.Band != light.NewBand(65, 5) || !cfg.Automatic || cfg.CameraID != "CAM" || cfg.Interval != 60 || cfg.Language != "auto" {
		t.Fatal(cfg, err)
	}
	cfg.Language, cfg.Band = "en", light.NewBand(70, 15)
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	if got, err := Open(path, legacy); err != nil || got != cfg {
		t.Fatal(got, err)
	}
	if content, _ := os.ReadFile(legacy); string(content) != data {
		t.Fatal("legacy file modified")
	}
	put(t, path, "broken line")
	if _, err := Open(path, legacy); err == nil {
		t.Fatal("invalid portable file silently replaced")
	}
	if contents, _ := os.ReadFile(path); string(contents) != "broken line" {
		t.Fatal("overwrote invalid INI")
	}
}

func TestLegacySensorMarksKeepTheirScale(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "old.json")
	put(t, legacy, `{"calibration":{"cam":{"frame":[30],"sensor":[42]}}}`)
	cfg, err := Open(filepath.Join(dir, "settings.ini"), legacy)
	if err != nil || cfg.Band != light.NewBand(42, 5) {
		t.Fatal(cfg, err)
	}
}

func TestFailedSavePreservesFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.ini")
	cfg := Defaults()
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	cfg.CameraID = "invalid\nlanguage=en"
	if err := cfg.Save(path); err == nil {
		t.Fatal("multiline camera ID accepted")
	}
	got, err := Load(path)
	if err != nil || got != Defaults() {
		t.Fatal(got, err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || !strings.HasSuffix(files[0].Name(), ".ini") {
		t.Fatal(files, err)
	}
}

func TestFirstRunWithBrokenLegacyFile(t *testing.T) {
	dir := t.TempDir()
	path, legacy := filepath.Join(dir, "settings.ini"), filepath.Join(dir, "settings.json")
	put(t, legacy, "{")
	if cfg, err := Open(path, legacy); err == nil || cfg != Defaults() {
		t.Fatal(cfg, err)
	}
	if cfg, err := Open(path, legacy); err != nil || cfg != Defaults() {
		t.Fatal(cfg, err)
	}
}
