package tray

import (
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"autolighter/internal/settings"
	"autolighter/internal/system"
	"autolighter/internal/testutil"
	"golang.org/x/sys/windows"
)

func TestWindowsSessionShutdown(t *testing.T) {
	testutil.IsolateCurrentUser(t)
	var originalLevel, originalFlags uint32
	if err := windows.GetProcessShutdownParameters(&originalLevel, &originalFlags); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := windows.SetProcessShutdownParameters(originalLevel, originalFlags); err != nil {
			t.Error(err)
		}
	})

	const critical = 0x40000000
	for _, tc := range []struct {
		name      string
		automatic bool
		flags     uintptr
		quit      bool
		wantLight bool
	}{
		{name: "shutdown or restart", automatic: true},
		{name: "critical shutdown", automatic: true, flags: critical},
		{name: "manual mode", wantLight: true},
		{name: "sign out", automatic: true, flags: endSessionLogoff, wantLight: true},
		{name: "Restart Manager", automatic: true, flags: critical | endSessionCloseApp, wantLight: true},
		{name: "quit from tray", automatic: true, quit: true, wantLight: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := settings.Defaults()
			cfg.Automatic, cfg.Interval, cfg.CameraID = tc.automatic, 300, "missing-test-camera"
			path := filepath.Join(t.TempDir(), "settings.ini")
			if err := cfg.Save(path); err != nil {
				t.Fatal(err)
			}
			if err := system.WriteTheme(true); err != nil {
				t.Fatal(err)
			}
			hwnd, stopped := startSessionTestWindow(t, path)
			var level, flags uint32
			if err := windows.GetProcessShutdownParameters(&level, &flags); err != nil || level != 0x3ff || flags != 0 {
				t.Fatalf("shutdown priority = %#x, flags = %#x, err = %v", level, flags, err)
			}
			if consent := sendSessionMessage(t, hwnd, wmQueryEndSession, 0, tc.flags); consent != 1 {
				t.Fatalf("shutdown query returned %d, want consent", consent)
			}
			checkSessionTheme(t, true)
			sendSessionMessage(t, hwnd, wmEndSession, 0, tc.flags)
			checkSessionTheme(t, true)
			if tc.quit {
				sendSessionMessage(t, hwnd, wmClose, 0, 0)
			} else {
				if consent := sendSessionMessage(t, hwnd, wmQueryEndSession, 0, tc.flags); consent != 1 {
					t.Fatal("window stopped responding after a cancelled shutdown")
				}
				sendSessionMessage(t, hwnd, wmEndSession, 1, tc.flags)
			}
			// The preferences must be saved before Windows gets the reply.
			checkSessionTheme(t, tc.wantLight)
			select {
			case <-stopped:
			case <-time.After(8 * time.Second):
				t.Fatal("tray message loop did not exit")
			}
		})
	}
}

func checkSessionTheme(t *testing.T, wantLight bool) {
	t.Helper()
	got, err := system.ReadTheme()
	if err != nil || got.AppsLight != wantLight || got.SystemLight != wantLight {
		t.Fatalf("theme = %+v, err = %v, want both light settings = %v", got, err, wantLight)
	}
}

// An installed copy may already be running on the desktop. Only return a
// window belonging to this test process, never the user's running instance.
func sessionTestWindow() uintptr {
	find := user.NewProc("FindWindowExW")
	name := wide(windowClass)
	var hwnd uintptr
	for {
		hwnd, _, _ = find.Call(0, hwnd, uintptr(unsafe.Pointer(name)), 0)
		if hwnd == 0 {
			return 0
		}
		var pid uint32
		if _, err := windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid); err == nil && pid == uint32(os.Getpid()) {
			return hwnd
		}
	}
}

func startSessionTestWindow(t *testing.T, path string) (uintptr, <-chan struct{}) {
	t.Helper()
	done := make(chan struct{})
	var runErr error
	go func() {
		runErr = runWindow(path)
		close(done)
	}()
	t.Cleanup(func() {
		if hwnd := sessionTestWindow(); hwnd != 0 {
			postMessage.Call(hwnd, wmClose, 0, 0)
		}
		select {
		case <-done:
			if runErr != nil {
				t.Error(runErr)
			}
		case <-time.After(8 * time.Second):
			t.Error("test window did not close")
		}
	})
	for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); {
		if hwnd := sessionTestWindow(); hwnd != 0 {
			return hwnd, done
		}
		select {
		case <-done:
			t.Fatalf("test window exited during startup: %v", runErr)
		case <-time.After(10 * time.Millisecond):
		}
	}
	t.Fatal("test window did not open")
	return 0, nil
}

func sendSessionMessage(t *testing.T, hwnd, msg, wp, lp uintptr) uintptr {
	t.Helper()
	var reply uintptr
	ok, _, err := user.NewProc("SendMessageTimeoutW").Call(hwnd, msg, wp, lp, 3, 5000, uintptr(unsafe.Pointer(&reply)))
	if ok == 0 {
		t.Fatalf("send window message %#x: %v", msg, err)
	}
	return reply
}
