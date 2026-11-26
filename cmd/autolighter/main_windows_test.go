package main

import (
	"encoding/binary"
	"testing"

	"golang.org/x/sys/windows"
)

// The tray loads icon group 1 from the executable. Moving the .syso out of
// the command package still compiles, but silently replaces the branded icon.
func TestEmbeddedTrayIcon(t *testing.T) {
	group, err := windows.FindResource(0, windows.ResourceID(1), windows.RT_GROUP_ICON)
	if err != nil {
		t.Fatal("missing tray icon group", err)
	}
	data, err := windows.LoadResourceData(0, group)
	if err != nil {
		t.Fatal(err)
	}
	const headerSize, entrySize = 6, 14
	if len(data) < headerSize || binary.LittleEndian.Uint16(data[2:4]) != 1 {
		t.Fatal("invalid icon group header")
	}
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	if count == 0 || len(data) < headerSize+count*entrySize {
		t.Fatalf("incomplete icon group (%d entries)", count)
	}
	for i := 0; i < count; i++ {
		entry := data[headerSize+i*entrySize:]
		id := windows.ResourceID(binary.LittleEndian.Uint16(entry[12:14]))
		image, err := windows.FindResource(0, id, windows.RT_ICON)
		if err != nil {
			t.Fatalf("missing icon %d: %v", id, err)
		}
		pixels, err := windows.LoadResourceData(0, image)
		if err != nil || len(pixels) == 0 || uint32(len(pixels)) != binary.LittleEndian.Uint32(entry[8:12]) {
			t.Fatalf("invalid icon %d: %d bytes, %v", id, len(pixels), err)
		}
	}
}
