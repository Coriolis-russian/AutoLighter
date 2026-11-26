package i18n

import (
	"os"
	"path/filepath"
	"testing"
)

func TestShippedCatalogs(t *testing.T) {
	en, ok := read("locales", "en")
	if !ok {
		t.Fatal("missing English")
	}
	ru, ok := read("locales", "ru")
	if !ok {
		t.Fatal("missing Russian")
	}
	if len(ru) != len(en) {
		t.Fatal(len(ru), len(en))
	}
	for k := range en {
		if ru[k] == "" {
			t.Errorf("missing Russian entry %s", k)
		}
	}
	for _, tc := range []struct{ pref, tag, code, settings string }{
		{"auto", "ru-RU", "ru", "Настройки"}, {"auto", "en-GB", "en", "Settings"}, {"auto", "de-DE", "en", "Settings"},
		{"en", "ru-RU", "en", "Settings"}, {"ru", "en-US", "ru", "Настройки"},
	} {
		c := Load("locales", tc.pref, tc.tag)
		if c.Code != tc.code || c.T("settings") != tc.settings {
			t.Errorf("%+v: %s, %s", tc, c.Code, c.T("settings"))
		}
	}
}

func TestDiskOverridesAndFallback(t *testing.T) {
	dir := t.TempDir()
	put := func(file, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if c := Load(dir, "auto", "ru-RU"); c.Code != "en" || c.T("settings") != "Settings" {
		t.Fatal(c)
	}
	put("en.ini", "\ufeffsettings=Edited on disk\r\n")
	if c := Load(dir, "auto", "ru"); c.Code != "en" || c.T("settings") != "Edited on disk" {
		t.Fatal(c)
	}
	put("ru.ini", "settings=Настройки с диска\n")
	put("ru-ru.ini", "language.name=Региональный\n")
	if c := Load(dir, "auto", "RU-ru"); c.Code != "ru-ru" || c.T("language.name") != "Региональный" || c.T("settings") != "Настройки с диска" {
		t.Fatal(c)
	}
	if c := Load(dir, "ru", "en-US"); c.Code != "ru" || c.T("settings") != "Настройки с диска" || c.T("exit") != "Exit" {
		t.Fatal(c)
	}
	put("ru.ini", "bad line")
	if c := Load(dir, "ru", ""); c.Code != "en" || c.T("settings") != "Edited on disk" {
		t.Fatal(c)
	}
	if c := Load(dir, "auto", "../ru"); c.Code != "en" {
		t.Fatal(c)
	}
}
