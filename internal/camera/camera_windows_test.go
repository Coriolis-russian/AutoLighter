package camera

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"autolighter/internal/light"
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
		{"automatic exposure", errAutoExposure, "camera.auto_exposure"},
		{"unverified controls", errSettings, "camera.controls"},
		{"rollback failed", errRestore, "camera.restore"},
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

// The opt-in fixture is a camera with auto exposure enabled. Use the exact
// name when there are multiple cameras to avoid testing a different device.
func TestPhysicalCamera(t *testing.T) {
	if os.Getenv("AUTOLIGHTER_TEST_CAMERA") != "1" {
		t.Skip("set AUTOLIGHTER_TEST_CAMERA=1 for the hardware test")
	}
	finish, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	defer finish()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cam := testCamera(t, ctx)
	t.Log(cam.Name)

	snapshot := func() cameraSettings {
		t.Helper()
		s, err := openSharedStream(ctx, cam)
		if err != nil {
			t.Fatal(err)
		}
		defer s.close()
		state, err := readSettings(s.controls)
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	measure := func() {
		t.Helper()
		before := snapshot()
		if before[exposure].mode != auto {
			t.Fatal("the test camera must start in auto exposure mode")
		}
		r, err := MeasureFrame(ctx, cam)
		if err != nil || r.Source != light.Frame || r.Percent < 0 || r.Percent > 100 {
			t.Fatalf("idle sample: %+v, %v", r, err)
		}
		after := snapshot()
		if !sameUserSettings(before, after) {
			t.Fatalf("camera settings before %+v, after %+v", before, after)
		}
		t.Logf("idle reading %.1f%%; settings before %v, after %v (exposure, gain, backlight)", r.Percent, before, after)
	}
	measure()
	testBusyCamera(t, ctx, cam)
	measure() // Sampling resumes when the other application closes its stream.
}

func testCamera(t *testing.T, ctx context.Context) Camera {
	t.Helper()
	cameras, err := List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	name := os.Getenv("AUTOLIGHTER_TEST_CAMERA_NAME")
	if name == "" && len(cameras) == 1 {
		return cameras[0]
	}
	for _, cam := range cameras {
		if strings.EqualFold(name, cam.Name) {
			return cam
		}
	}
	t.Fatal("set AUTOLIGHTER_TEST_CAMERA_NAME to the webcam's exact name")
	return Camera{}
}

// Auto exposure can adjust exposure time and gain as soon as it is restored.
func sameUserSettings(before, after cameraSettings) bool {
	return before[exposure].mode == after[exposure].mode && before[gain].mode == after[gain].mode &&
		before[backlight] == after[backlight] &&
		(before[exposure].mode == auto || before == after)
}

func testBusyCamera(t *testing.T, ctx context.Context, cam Camera) {
	t.Helper()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCameraClient$")
	child.Env = append(os.Environ(), "AUTOLIGHTER_CAMERA_CHILD=1")
	var stderr bytes.Buffer
	child.Stderr = &stderr
	in, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = child.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewReader(out)
	defer func() {
		in.Close()
		tail, _ := io.ReadAll(lines)
		if err := child.Wait(); err != nil {
			t.Errorf("camera client: %v\n%s%s", err, tail, stderr.String())
		}
	}()
	line, err := lines.ReadString('\n')
	if err != nil || strings.TrimSpace(line) != "streaming" {
		t.Fatalf("camera client did not start: %s %v", line, err)
	}
	r, err := MeasureFrame(ctx, cam)
	if !errors.Is(err, errAutoExposure) || r != (light.Reading{}) {
		t.Fatalf("sample with a second process streaming: %+v, %v", r, err)
	}
	t.Log("auto-exposed frame skipped while another process streamed")
}

// A different PID is essential: two MediaCapture instances in one process
// are a single client in the Windows camera activity report.
func TestCameraClient(t *testing.T) {
	if os.Getenv("AUTOLIGHTER_CAMERA_CHILD") != "1" {
		t.Skip("started by TestPhysicalCamera")
	}
	finish, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	defer finish()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	s, err := openSharedStream(ctx, testCamera(t, ctx))
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	if _, err = freshFrame(ctx, s.reader); err != nil {
		t.Fatal(err)
	}
	original, err := readSettings(s.controls)
	if err != nil || original[exposure].mode != auto {
		t.Fatalf("expected auto exposure, got %+v, %v", original, err)
	}
	done := make(chan struct{})
	go func() { _, _ = io.Copy(io.Discard, os.Stdin); close(done) }()
	fmt.Println("streaming")
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		settings, err := readSettings(s.controls)
		if err != nil || !sameUserSettings(original, settings) {
			t.Fatalf("other client's settings changed: %+v, %v", settings, err)
		}
		select {
		case <-done:
			if _, err := freshFrame(ctx, s.reader); err != nil {
				t.Fatal("other client lost the stream", err)
			}
			return
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-tick.C:
		}
	}
}
