// AutoLighter is a Windows notification-area utility.
package main

//go:generate go run github.com/akavel/rsrc@v0.10.2 -arch amd64 -ico ../../assets/autolighter.ico -o resource_windows_amd64.syso

import (
	"os"
	"path/filepath"
	"unsafe"

	"autolighter/internal/tray"
	"golang.org/x/sys/windows"
)

func main() {
	exe, err := os.Executable()
	if err == nil {
		err = tray.Run(filepath.Join(filepath.Dir(exe), "settings.ini"))
	}
	if err != nil {
		msg, _ := windows.UTF16PtrFromString(err.Error())
		title, _ := windows.UTF16PtrFromString("AutoLighter")
		windows.NewLazySystemDLL("user32.dll").NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(msg)), uintptr(unsafe.Pointer(title)), 0x10)
		os.Exit(1)
	}
}
