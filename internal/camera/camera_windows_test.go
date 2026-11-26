package camera

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestCameraFailureFeedback(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
		want string
	}{
		{"deadline", context.DeadlineExceeded, "camera.timeout"},
		{"privacy", hresult(0x80070005), "camera.privacy"},
		{"busy", hresult(0x80070020), "camera.busy"},
		{"busy media device", hresult(0xc00d3704), "camera.busy"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got, _ := Failure(fmt.Errorf("open camera: %w", test.err)); got != test.want {
				t.Errorf("got %q, want %q", got, test.want)
			}
		})
	}
	if got, code := Failure(errors.New("device unplugged")); got != "camera.failed" || code != "device unplugged" {
		t.Error(got, code)
	}
	if got, code := Failure(hresult(0x80004005)); got != "camera.failed" || code != "0x80004005" {
		t.Error("driver code lost", got, code)
	}
	if got, detail := Failure(readerStatus(2)); got != "camera.unavailable" || detail != "2" {
		t.Error("reader status lost", got, detail)
	}
	if got, detail := Failure(errOutputFormat); got != "camera.format" || detail != "" {
		t.Error("missing format translation", got, detail)
	}
}

// Opt in only when a real camera is available. No images leave memory.
func TestPhysicalCamera(t *testing.T) {
	if os.Getenv("AUTOLIGHTER_TEST_CAMERA") != "1" {
		t.Skip("set AUTOLIGHTER_TEST_CAMERA=1 for the hardware test")
	}
	closeApartment, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	defer closeApartment()
	ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
	defer cancel()
	devices, err := List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) == 0 {
		t.Fatal("no color camera found")
	}
	for i := 0; i < 2; i++ {
		start := time.Now()
		r, err := Measure(ctx, devices[0])
		if err != nil {
			t.Fatal(err)
		}
		if r.Percent < 0 || r.Percent > 100 {
			t.Fatalf("level %v", r.Percent)
		}
		t.Logf("%s: %.1f%% (%s), %s", devices[0].Name, r.Percent, r.Source, time.Since(start).Round(time.Millisecond))
	}
	t.Run("shared_stream", func(t *testing.T) {
		// t.Run uses a separate goroutine, so give it its own apartment.
		finish, err := Open()
		if err != nil {
			t.Fatal(err)
		}
		defer finish()
		cam := devices[0]
		other, err := activate(captureClass, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer other.close()
		if err = initializeCapture(ctx, other, cam.ID); err != nil {
			t.Fatal(err)
		}
		held, err := openReader(ctx, other, cam.sourceID)
		if err != nil {
			t.Fatal(err)
		}
		defer held.close()
		if _, err := MeasureFrame(ctx, cam); err != nil {
			t.Fatal("could not share a live camera", err)
		}
		frame, err := held.get(8)
		if err != nil || frame == nil {
			t.Fatal("other reader lost its stream", err)
		}
		frame.close()
	})
}
