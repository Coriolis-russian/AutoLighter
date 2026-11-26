package i18n

import "golang.org/x/sys/windows"

// WindowsLanguage returns the user's first preferred Windows display language.
func WindowsLanguage() string {
	tags, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	if err == nil && len(tags) > 0 {
		return tags[0]
	}
	return "en"
}
