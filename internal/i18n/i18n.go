// Package i18n loads menu text from portable language files.
package i18n

import (
	_ "embed"
	"os"
	"path/filepath"
	"strings"

	"autolighter/internal/ini"
)

//go:embed locales/en.ini
var englishFile []byte

var english = func() map[string]string {
	values, err := ini.Parse(englishFile)
	if err != nil {
		panic(err)
	}
	return values
}()

// Catalog is immutable after publication to the window thread.
type Catalog struct {
	Code   string
	values map[string]string
}

func (c *Catalog) T(key string) string {
	if c != nil && c.values[key] != "" {
		return c.values[key]
	}
	return english[key]
}

func read(dir, tag string) (map[string]string, bool) {
	data, err := os.ReadFile(filepath.Join(dir, tag+".ini"))
	if err != nil {
		return nil, false
	}
	entries, err := ini.Parse(data)
	return entries, err == nil && len(entries) != 0
}

func ValidPreference(value string) bool {
	return value == "auto" || value == "en" || value == "ru"
}

// Load layers regional translations over their parent language and English.
// A missing translation or key falls back to English, even with no files.
func Load(dir, preference, windowsTag string) *Catalog {
	entries, _ := read(dir, "en")
	if entries == nil {
		entries = make(map[string]string)
	}
	c := &Catalog{Code: "en", values: entries}
	tag := strings.ToLower(preference)
	if tag == "auto" {
		tag = strings.ToLower(windowsTag)
	}
	parts := strings.Split(tag, "-")
	for _, part := range parts {
		if len(part) == 0 || len(part) > 8 {
			return c
		}
		for _, ch := range part {
			if !(ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9') {
				return c
			}
		}
	}
	for i := range parts {
		candidate := strings.Join(parts[:i+1], "-")
		if candidate == "en" {
			continue
		}
		if values, ok := read(dir, candidate); ok {
			for k, v := range values {
				if v != "" {
					entries[k] = v
				}
			}
			c.Code = candidate
		}
	}
	return c
}
