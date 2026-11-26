//go:build windows

package system

import (
	"errors"
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	personalize = `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`
	runKey      = `Software\Microsoft\Windows\CurrentVersion\Run`
	approvalKey = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
	valueName   = "AutoLighter"
)

var sendTimeout = windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW")

type Theme struct{ AppsLight, SystemLight bool }

// RequestEarlyShutdownNotification gives this process the highest shutdown
// priority available to an application. Windows reserves higher levels for itself.
func RequestEarlyShutdownNotification() error {
	return windows.SetProcessShutdownParameters(0x3ff, 0)
}

func ReadTheme() (Theme, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, personalize, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return Theme{true, true}, nil
	}
	if err != nil {
		return Theme{}, err
	}
	defer key.Close()
	apps, err := lightValue(key, "AppsUseLightTheme")
	if err != nil {
		return Theme{}, err
	}
	system, err := lightValue(key, "SystemUsesLightTheme")
	return Theme{apps, system}, err
}

func lightValue(k registry.Key, name string) (bool, error) {
	value, _, err := k.GetIntegerValue(name)
	if errors.Is(err, registry.ErrNotExist) {
		return true, nil
	}
	return value != 0, err
}

func WriteTheme(light bool) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, personalize, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	return writeThemeValues(key, light)
}

func writeThemeValues(k registry.Key, light bool) error {
	old, _, oldErr := k.GetIntegerValue("AppsUseLightTheme")
	if oldErr != nil && !errors.Is(oldErr, registry.ErrNotExist) {
		return oldErr
	}
	var value uint32
	if light {
		value = 1
	}
	if err := k.SetDWordValue("AppsUseLightTheme", value); err != nil {
		return err
	}
	if err := k.SetDWordValue("SystemUsesLightTheme", value); err != nil {
		if oldErr == nil {
			_ = k.SetDWordValue("AppsUseLightTheme", uint32(old))
		} else {
			_ = k.DeleteValue("AppsUseLightTheme")
		}
		return err
	}
	return nil
}

func NotifyTheme() {
	name, _ := windows.UTF16PtrFromString("ImmersiveColorSet")
	// HWND_BROADCAST, WM_SETTINGCHANGE, SMTO_ABORTIFHUNG. Run off the UI thread.
	sendTimeout.Call(0xffff, 0x001a, 0, uintptr(unsafe.Pointer(name)), 2, 200, 0)
}

func StartupEnabled() bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	command, _, err := key.GetStringValue(valueName)
	exe, exeErr := os.Executable()
	if err != nil || exeErr != nil || !strings.EqualFold(strings.Trim(strings.TrimSpace(command), `"`), exe) {
		return false
	}
	approval, err := registry.OpenKey(registry.CURRENT_USER, approvalKey, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer approval.Close()
	data, _, err := approval.GetBinaryValue(valueName)
	return err != nil || len(data) == 0 || data[0]&1 == 0
}

func SetStartup(enabled bool) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	if !enabled {
		err = key.DeleteValue(valueName)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err = key.SetStringValue(valueName, `"`+exe+`"`); err != nil {
		return err
	}
	// Re-enabling our own entry also clears a previous Task Manager disable.
	approval, err := registry.OpenKey(registry.CURRENT_USER, approvalKey, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer approval.Close()
	err = approval.DeleteValue(valueName)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	return err
}
