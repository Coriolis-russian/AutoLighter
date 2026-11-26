// Package camera takes short, video-only readings through Windows'
// camera frame server. A Camera contains identifiers only, never an open stream.
package camera

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"
	"unsafe"

	"autolighter/internal/light"
	"golang.org/x/sys/windows"
)

const (
	groupClass       = "Windows.Media.Capture.Frames.MediaFrameSourceGroup"
	captureClass     = "Windows.Media.Capture.MediaCapture"
	settingsClass    = "Windows.Media.Capture.MediaCaptureInitializationSettings"
	exclusiveControl = 0
	sharedReadOnly   = 1
)

var (
	iidGroups       = guid("1c48bfc5-436f-4508-94cf-d5d8b7326445")
	iidSettings5    = guid("d5a2e3b8-2626-4e94-b7b3-5308a0f64b1a")
	iidCapture5     = guid("da787c22-3a9b-4720-a71e-97900a316e5a")
	iidMemoryBuffer = guid("fbc4dd2a-245b-11e4-af98-689423260cf8")
	iidByteAccess   = guid("5b0d3235-4dba-4d44-865e-8f1d0e4fd04d")
	kernel32        = windows.NewLazySystemDLL("kernel32.dll")
	queryCounter    = kernel32.NewProc("QueryPerformanceCounter")
	queryFrequency  = kernel32.NewProc("QueryPerformanceFrequency")
)

type Camera struct {
	ID, Name                     string
	sourceID, deviceID, sensorID string
}

func List(ctx context.Context) ([]Camera, error) {
	factory, err := activate(groupClass, &iidGroups)
	if err != nil {
		return nil, err
	}
	defer factory.release()
	groups, err := factory.async(ctx, 6) // MediaFrameSourceGroup.FindAllAsync
	if err != nil {
		return nil, err
	}
	defer groups.release()
	count, err := groups.number(7)
	if err != nil {
		return nil, err
	}
	var cameras []Camera
	for i := uint32(0); i < count; i++ {
		group, err := groups.get(6, uintptr(i))
		if err != nil {
			return nil, err
		}
		cam, ok := colorCamera(group)
		group.release()
		if ok {
			cameras = append(cameras, cam)
		}
	}
	if len(cameras) > 0 {
		matchSensors(ctx, cameras)
	}
	sort.Slice(cameras, func(i, j int) bool {
		if cameras[i].Name == cameras[j].Name {
			return cameras[i].ID < cameras[j].ID
		}
		return cameras[i].Name < cameras[j].Name
	})
	return cameras, nil
}

func colorCamera(group *object) (Camera, bool) {
	id, err := group.string(6)
	if err != nil || id == "" {
		return Camera{}, false
	}
	name, _ := group.string(7)
	infos, err := group.get(8) // SourceInfos
	if err != nil {
		return Camera{}, false
	}
	defer infos.release()
	count, _ := infos.number(7)
	result := Camera{ID: id, Name: name}
	best := uint32(0xffffffff)
	for i := uint32(0); i < count; i++ {
		info, err := infos.get(6, uintptr(i))
		if err != nil {
			continue
		}
		kind, kindErr := info.number(8)
		stream, streamErr := info.number(7)
		// Prefer the color preview stream (0), followed by video record (1).
		if kindErr == nil && streamErr == nil && kind == 1 && stream < best {
			if sourceID, err := info.string(6); err == nil && sourceID != "" {
				best, result.sourceID, result.deviceID = stream, sourceID, ""
				if device, err := info.get(10); err == nil && device != nil {
					result.deviceID, _ = device.string(6)
					if result.Name == "" {
						result.Name, _ = device.string(7)
					}
					device.release()
				}
			}
		}
		info.release()
	}
	return result, result.sourceID != ""
}

func Measure(ctx context.Context, cam Camera) (light.Reading, error) {
	if cam.sensorID != "" {
		sensorCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		reading, err := readLux(sensorCtx, cam.sensorID)
		cancel()
		if err == nil {
			return reading, nil
		}
	}
	return MeasureFrame(ctx, cam)
}

// MeasureFrame measures a fresh webcam frame even when a paired light sensor is available.
func MeasureFrame(ctx context.Context, cam Camera) (light.Reading, error) {
	watch := watchActivity(cam.deviceID)
	defer watch.close()
	shared, err := openSharedStream(ctx, cam)
	if err != nil {
		return light.Reading{}, err
	}
	defer shared.close()
	sample := func() (light.Reading, error) { return freshFrame(ctx, shared.reader) }
	reading, err := verifiedReading(shared.controls, sample)
	if !Skipped(err) || !watch.waitAlone(ctx) {
		return reading, err
	}
	// ExclusiveControl grants control of the driver, but Windows still permits
	// other shared readers. Keep monitoring them until rollback finishes.
	owner, err := openCapture(ctx, cam.ID, exclusiveControl)
	if err != nil {
		return verifiedReading(shared.controls, sample)
	}
	defer owner.close()
	controls, err := openControls(owner)
	if err != nil {
		return light.Reading{}, errSettings
	}
	defer controls.release()
	return controlledReading(ctx, controls, watch.alone, func() (light.Reading, error) {
		// Confirm the settings through the session that supplies the pixels.
		return verifiedReading(shared.controls, sample)
	})
}

type cameraStream struct {
	capture, reader *object
	controls        deviceControls
}

func openCapture(ctx context.Context, id string, mode uint32) (*object, error) {
	capture, err := activate(captureClass, nil)
	if err != nil {
		return nil, err
	}
	if err := initializeCapture(ctx, capture, id, mode); err != nil {
		capture.close()
		return nil, err
	}
	return capture, nil
}

func openSharedStream(ctx context.Context, cam Camera) (*cameraStream, error) {
	capture, err := openCapture(ctx, cam.ID, sharedReadOnly)
	if err != nil {
		return nil, err
	}
	reader, err := openReader(ctx, capture, cam.sourceID)
	if err != nil {
		capture.close()
		return nil, err
	}
	controls, err := openControls(capture)
	if err != nil {
		reader.close()
		capture.close()
		return nil, errSettings
	}
	return &cameraStream{capture, reader, controls}, nil
}

func (s *cameraStream) close() {
	s.controls.release()
	s.reader.close()
	s.capture.close()
}

func freshFrame(ctx context.Context, reader *object) (light.Reading, error) {
	// Wait for the controls to settle, then only accept a frame timestamped
	// after that point. Delivery time alone includes previously queued frames.
	warmup := time.NewTimer(150 * time.Millisecond)
	defer warmup.Stop()
	select {
	case <-ctx.Done():
		return light.Reading{}, ctx.Err()
	case <-warmup.C:
	}
	tick := time.NewTicker(16 * time.Millisecond)
	defer tick.Stop()
	cutoff, ok := frameClock()
	if !ok {
		return light.Reading{}, errSettings
	}
	for {
		frame, err := reader.get(8) // TryAcquireLatestFrame
		if err != nil {
			return light.Reading{}, err
		}
		if frame != nil {
			stamp, ok := frameTime(frame)
			if !ok {
				frame.close()
				return light.Reading{}, errSettings
			}
			if stamp >= cutoff {
				defer frame.close()
				return frameBrightness(frame)
			}
			frame.close()
		}
		select {
		case <-ctx.Done():
			return light.Reading{}, ctx.Err()
		case <-tick.C:
		}
	}
}

// MediaFrameReference.SystemRelativeTime uses QPC time in 100 ns units.
func frameClock() (int64, bool) {
	var counter, frequency int64
	countOK, _, _ := queryCounter.Call(uintptr(unsafe.Pointer(&counter)))
	freqOK, _, _ := queryFrequency.Call(uintptr(unsafe.Pointer(&frequency)))
	if countOK == 0 || freqOK == 0 || frequency <= 0 {
		return 0, false
	}
	const unitsPerSecond = 10_000_000
	// Divide whole seconds first to avoid overflow on long-running machines.
	return counter/frequency*unitsPerSecond + counter%frequency*unitsPerSecond/frequency, true
}

func frameTime(frame *object) (int64, bool) {
	stamp, err := frame.get(8) // IMediaFrameReference.SystemRelativeTime (IReference<TimeSpan>)
	if err != nil || stamp == nil {
		return 0, false
	}
	defer stamp.release()
	var ticks int64
	if err = stamp.call(6, uintptr(unsafe.Pointer(&ticks))); err != nil {
		return 0, false
	}
	return ticks, true
}

// messageKey identifies a localizable failure through wrapped WinRT errors.
type messageKey string

func (k messageKey) Error() string { return string(k) }

const errOutputFormat = messageKey("camera.format")

type readerStatus uint32

func (s readerStatus) Error() string { return fmt.Sprintf("reader status %d", uint32(s)) }

func openReader(ctx context.Context, capture *object, sourceID string) (*object, error) {
	streams, err := capture.query(&iidCapture5)
	if err != nil {
		return nil, err
	}
	defer streams.release()
	sources, err := streams.get(9) // FrameSources
	if err != nil {
		return nil, err
	}
	defer sources.release()
	key, err := newString(sourceID)
	if err != nil {
		return nil, err
	}
	defer key.free()
	source, err := sources.get(6, uintptr(key)) // IMapView.Lookup
	if err != nil {
		return nil, err
	}
	defer source.release()
	subtype, err := newString("BGRA8")
	if err != nil {
		return nil, err
	}
	defer subtype.free()
	// Scale the reader's output only. Some drivers accept a requested output
	// size at construction and reject it in StartAsync. Retry at native size.
	if size := thumbnailSize(source); size != 0 && unsafe.Sizeof(uintptr(0)) == 8 {
		reader, err := streams.async(ctx, 12, uintptr(unsafe.Pointer(source)), uintptr(subtype), uintptr(size))
		if err == nil {
			if err = startReader(ctx, reader); err == nil {
				return reader, nil
			}
			reader.close()
			if !errors.Is(err, errOutputFormat) {
				return nil, err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	reader, err := streams.async(ctx, 11, uintptr(unsafe.Pointer(source)), uintptr(subtype))
	if err != nil {
		return nil, err
	}
	if err = startReader(ctx, reader); err != nil {
		reader.close()
		return nil, err
	}
	return reader, nil
}

// BitmapSize packs two uint32s. Keep the current aspect ratio and even
// dimensions for cameras that convert from a subsampled YUV stream.
func thumbnailSize(source *object) uint64 {
	format, err := source.get(9) // CurrentFormat
	if err != nil || format == nil {
		return 0
	}
	defer format.release()
	video, err := format.get(10) // VideoFormat
	if err != nil || video == nil {
		return 0
	}
	defer video.release()
	width, werr := video.number(8)
	height, herr := video.number(9)
	if werr != nil || herr != nil || width == 0 || height == 0 {
		return 0
	}
	longest := uint64(max(width, height))
	if longest <= 160 {
		return 0
	}
	w := max(2, (160*uint64(width)/longest)&^1)
	h := max(2, (160*uint64(height)/longest)&^1)
	return w | h<<32
}

func startReader(ctx context.Context, reader *object) error {
	op, err := reader.get(9) // StartAsync
	if err != nil {
		return err
	}
	var status uint32
	if err = waitResult(ctx, op, unsafe.Pointer(&status)); err != nil {
		return err
	}
	if status == 3 {
		return errOutputFormat
	}
	if status != 0 {
		return readerStatus(status)
	}
	return nil
}

func initializeCapture(ctx context.Context, capture *object, id string, mode uint32) error {
	factory, err := activate(groupClass, &iidGroups)
	if err != nil {
		return err
	}
	defer factory.release()
	key, err := newString(id)
	if err != nil {
		return err
	}
	defer key.free()
	group, err := factory.async(ctx, 7, uintptr(key)) // FromIdAsync
	if err != nil {
		return err
	}
	if group == nil {
		return messageKey("camera.missing")
	}
	defer group.release()
	settings, err := activate(settingsClass, nil)
	if err != nil {
		return err
	}
	defer settings.release()
	if err = settings.call(10, 2); err != nil {
		return err
	} // StreamingCaptureMode.Video
	v5, err := settings.query(&iidSettings5)
	if err != nil {
		return err
	}
	defer v5.release()
	if err = v5.call(7, uintptr(unsafe.Pointer(group))); err != nil {
		return err
	} // SourceGroup
	if err = v5.call(9, uintptr(mode)); err != nil {
		return err
	} // SharingMode
	if err = v5.call(11, 1); err != nil {
		return err
	} // MemoryPreference.Cpu
	op, err := capture.get(7, uintptr(unsafe.Pointer(settings))) // InitializeWithSettingsAsync
	if err != nil {
		return err
	}
	return waitResult(ctx, op, nil)
}

func frameBrightness(frame *object) (light.Reading, error) {
	video, err := frame.get(12) // VideoMediaFrame
	if err != nil {
		return light.Reading{}, err
	}
	if video == nil {
		return light.Reading{}, messageKey("camera.empty_frame")
	}
	defer video.release()
	bitmap, err := video.get(8) // SoftwareBitmap
	if err != nil {
		return light.Reading{}, err
	}
	if bitmap == nil {
		return light.Reading{}, messageKey("camera.buffer")
	}
	defer bitmap.close()
	format, err := bitmap.number(6)
	if err != nil {
		return light.Reading{}, err
	}
	if format != 87 {
		return light.Reading{}, errOutputFormat
	}
	buffer, err := bitmap.get(15, 0) // LockBuffer(Read)
	if err != nil {
		return light.Reading{}, err
	}
	defer buffer.close()
	var plane struct{ Start, Width, Height, Stride int32 }
	if err = buffer.call(7, 0, uintptr(unsafe.Pointer(&plane))); err != nil {
		return light.Reading{}, err
	}
	memory, err := buffer.query(&iidMemoryBuffer)
	if err != nil {
		return light.Reading{}, err
	}
	defer memory.release()
	ref, err := memory.get(6) // CreateReference
	if err != nil {
		return light.Reading{}, err
	}
	defer ref.close()
	bytes, err := ref.query(&iidByteAccess)
	if err != nil {
		return light.Reading{}, err
	}
	defer bytes.release()
	var data *byte
	var size uint32
	if err = bytes.call(3, uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&size))); err != nil {
		return light.Reading{}, err
	}
	if data == nil {
		return light.Reading{}, messageKey("camera.empty_frame")
	}
	return light.MeanBGRA(unsafe.Slice(data, size), plane.Start, plane.Width, plane.Height, plane.Stride)
}

// Failure returns a translation key and any additional driver details.
func Failure(err error) (key, detail string) {
	if errors.Is(err, context.DeadlineExceeded) {
		return "camera.timeout", ""
	}
	if errors.Is(err, light.ErrIncompleteFrame) {
		return "camera.empty_frame", ""
	}
	var message messageKey
	if errors.As(err, &message) {
		return string(message), ""
	}
	var status readerStatus
	if errors.As(err, &status) {
		return "camera.unavailable", fmt.Sprint(uint32(status))
	}
	var hr hresult
	if errors.As(err, &hr) {
		switch uint32(hr) {
		case 0x80070005:
			return "camera.privacy", ""
		case 0x80070020, 0xc00d3704:
			return "camera.busy", ""
		}
		return "camera.failed", fmt.Sprintf("0x%08X", uint32(hr))
	}
	return "camera.failed", err.Error()
}
