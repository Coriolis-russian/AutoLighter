// Package testutil provides isolated Windows resources for integration tests.
package testutil

import (
	"fmt"
	"os"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// IsolateCurrentUser redirects HKCU in this test process, including the Win32
// calls made by worker goroutines. Tests using it must run sequentially.
func IsolateCurrentUser(t *testing.T) registry.Key {
	t.Helper()
	path := fmt.Sprintf(`Software\AutoLighter-Test-%d-%d`, os.Getpid(), time.Now().UnixNano())
	sandbox, exists, err := registry.CreateKey(registry.CURRENT_USER, path, registry.ALL_ACCESS)
	if err != nil || exists {
		t.Fatal("create isolated registry key", err)
	}
	api := windows.NewLazySystemDLL("advapi32.dll")
	override := api.NewProc("RegOverridePredefKey")
	// RegOverridePredefKey takes the SDK's sign-extended predefined HKEY on x64.
	const currentUser = ^uintptr(0x7ffffffe)
	t.Cleanup(func() {
		sandbox.Close()
		name, _ := windows.UTF16PtrFromString(path)
		if rc, _, _ := api.NewProc("RegDeleteTreeW").Call(currentUser, uintptr(unsafe.Pointer(name))); rc != 0 {
			t.Errorf("remove temporary registry key: %d", rc)
		}
	})
	marker, _, err := registry.CreateKey(sandbox, "IsolationMarker", registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	marker.Close()
	if rc, _, _ := override.Call(currentUser, uintptr(sandbox)); rc != 0 {
		t.Fatalf("redirect HKCU: %d", rc)
	}
	t.Cleanup(func() {
		if rc, _, _ := override.Call(currentUser, 0); rc != 0 {
			t.Errorf("restore HKCU: %d", rc)
		}
	})
	marker, err = registry.OpenKey(registry.CURRENT_USER, "IsolationMarker", registry.QUERY_VALUE)
	if err != nil {
		t.Fatal("registry isolation check failed", err)
	}
	marker.Close()
	return sandbox
}
