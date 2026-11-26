//go:build windows

package system

import (
	"os"
	"testing"

	"autolighter/internal/testutil"
	"golang.org/x/sys/windows/registry"
)

// Redirect HKCU in this test process. The production code sees a real registry
// with the usual paths, while Explorer and the user's settings stay independent.
func TestWindowsPreferences(t *testing.T) {
	sandbox := testutil.IsolateCurrentUser(t)

	for _, light := range []bool{false, true} {
		if err := WriteTheme(light); err != nil {
			t.Fatal(err)
		}
		got, err := ReadTheme()
		if err != nil || got != (Theme{light, light}) {
			t.Fatal("read-back", got, err)
		}
	}
	k, err := registry.OpenKey(sandbox, personalize, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	err = k.SetDWordValue("AppsUseLightTheme", 0)
	k.Close()
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadTheme()
	if err != nil || got != (Theme{false, true}) {
		t.Fatal("external theme change", got, err)
	}

	if StartupEnabled() {
		t.Fatal("unexpected initial startup")
	}
	if err := SetStartup(true); err != nil || !StartupEnabled() {
		t.Fatal("enable startup", err)
	}
	run, err := registry.OpenKey(sandbox, runKey, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	cmd, _, err := run.GetStringValue(valueName)
	run.Close()
	exe, _ := os.Executable()
	if err != nil || cmd != `"`+exe+`"` {
		t.Fatal("quoted startup command", cmd, err)
	}
	approval, _, err := registry.CreateKey(sandbox, approvalKey, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	err = approval.SetBinaryValue(valueName, []byte{3, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0})
	approval.Close()
	if err != nil {
		t.Fatal(err)
	}
	if StartupEnabled() {
		t.Fatal("ignored Task Manager disable")
	}
	if err := SetStartup(true); err != nil || !StartupEnabled() {
		t.Fatal("re-enable startup", err)
	}
	if err := SetStartup(false); err != nil || StartupEnabled() {
		t.Fatal("remove startup", err)
	}
}
