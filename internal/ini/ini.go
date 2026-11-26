// Package ini reads AutoLighter's flat UTF-8 INI files. Values are literal:
// camera IDs may contain backslashes, equals signs and comment characters.
package ini

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

func Parse(data []byte) (map[string]string, error) {
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("invalid UTF-8")
	}
	values := make(map[string]string)
	for i, line := range strings.Split(strings.TrimPrefix(string(data), "\ufeff"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == ';' || line[0] == '#' {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			return nil, fmt.Errorf("invalid INI entry on line %d", i+1)
		}
		values[key] = strings.TrimSpace(value)
	}
	return values, nil
}
