package camera

import (
	"context"
	"errors"
	"fmt"
	"unsafe"

	"autolighter/internal/light"
	"golang.org/x/sys/windows"
)

// Both KS property sets use the same Windows SDK layout. KSPROPERTY has
// eight-byte alignment, including four trailing padding bytes in this struct.
type ksControl struct {
	Set                          windows.GUID
	ID, Operation                uint32
	Value                        int32
	Flags, Capabilities, Padding uint32
}

const (
	manual = 2
	auto   = 1
)

const (
	exposure = iota
	gain
	backlight
)

type setting struct {
	value int32
	mode  uint32
}

type cameraSettings [3]setting

// Exposure is in log2(seconds), gain is in the driver's native units and
// zero disables backlight compensation. Never learn these from an auto frame.
var referenceSettings = cameraSettings{exposure: {-6, manual}, gain: {0, manual}, backlight: {0, manual}}

var (
	cameraControlSet       = guid("c6e13370-30ac-11d0-a18c-00a0c9118956")
	videoProcAmpSet        = guid("c6e13360-30ac-11d0-a18c-00a0c9118956")
	iidAdvancedController5 = guid("33512b17-b9cb-4a23-b875-f9eaab535492")
	iidPropertyValue       = guid("4bd682dd-7554-40e9-9a9b-82654ede7e62")
	controlIDs             = [...]ksControl{
		exposure:  {Set: cameraControlSet, ID: 4},
		gain:      {Set: videoProcAmpSet, ID: 9},
		backlight: {Set: videoProcAmpSet, ID: 8},
	}
)

const (
	errAutoExposure = messageKey("camera.auto_exposure")
	errSettings     = messageKey("camera.controls")
	errRestore      = messageKey("camera.restore")
)

// Skipped distinguishes an untrustworthy frame from a disconnected device.
func Skipped(err error) bool {
	return errors.Is(err, errAutoExposure) || errors.Is(err, errSettings)
}

type controls interface {
	read(int) (setting, error)
	write(int, setting) error
}

type deviceControls struct{ *object }

func openControls(cap *object) (deviceControls, error) {
	controller, err := cap.get(25) // IMediaCapture.VideoDeviceController
	if err != nil {
		return deviceControls{}, err
	}
	if controller == nil {
		return deviceControls{}, errSettings
	}
	defer controller.release()
	advanced, err := controller.query(&iidAdvancedController5)
	return deviceControls{advanced}, err
}

func (d deviceControls) read(index int) (setting, error) {
	request := controlIDs[index]
	request.Operation = 1 // KSPROPERTY_TYPE_GET
	size := unsafe.Sizeof(request)
	result, err := d.get(9, size, uintptr(unsafe.Pointer(&request)), 0) // GetDevicePropertyByExtendedId
	if err != nil {
		return setting{}, err
	}
	if result == nil {
		return setting{}, errSettings
	}
	defer result.release()
	status, err := result.number(6)
	if err != nil {
		return setting{}, err
	}
	if status != 0 {
		return setting{}, fmt.Errorf("get camera control %d: status %d", index, status)
	}
	value, err := result.get(7)
	if err != nil || value == nil {
		return setting{}, errSettings
	}
	defer value.release()
	property, err := value.query(&iidPropertyValue)
	if err != nil {
		return setting{}, err
	}
	defer property.release()
	var n uint32
	var data *ksControl
	if err := property.call(26, uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&data))); err != nil {
		return setting{}, err
	} // GetUInt8Array
	if data == nil {
		return setting{}, errSettings
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(data))
	if n < uint32(unsafe.Offsetof(request.Capabilities)+4) || (data.Flags != auto && data.Flags != manual) || data.Capabilities&manual == 0 {
		return setting{}, errSettings
	}
	return setting{data.Value, data.Flags}, nil
}

func (d deviceControls) write(index int, s setting) error {
	request := controlIDs[index]
	request.Operation = 2 // KSPROPERTY_TYPE_SET
	request.Value, request.Flags = s.value, s.mode
	size := unsafe.Sizeof(request)
	var status uint32
	if err := d.call(10, size, uintptr(unsafe.Pointer(&request)), size, uintptr(unsafe.Pointer(&request)), uintptr(unsafe.Pointer(&status))); err != nil {
		return err
	}
	if status != 0 {
		return fmt.Errorf("set camera control %d: status %d", index, status)
	}
	return nil
}

func readSettings(d controls) (cameraSettings, error) {
	var s cameraSettings
	for i := range s {
		v, err := d.read(i)
		if err != nil {
			return cameraSettings{}, err
		}
		s[i] = v
	}
	return s, nil
}

func checkedSettings(d controls) error {
	for i, want := range referenceSettings {
		s, err := d.read(i)
		if err != nil {
			return errSettings
		}
		if i == exposure && s.mode == auto {
			return errAutoExposure
		}
		if s != want {
			return errSettings
		}
	}
	return nil
}

// Read-only sessions never write controls, even when the driver cannot
// report them. The same check brackets the frame in both sharing modes.
func verifiedReading(d controls, capture func() (light.Reading, error)) (light.Reading, error) {
	if err := checkedSettings(d); err != nil {
		return light.Reading{}, err
	}
	reading, err := capture()
	if err != nil {
		return light.Reading{}, err
	}
	if err := checkedSettings(d); err != nil {
		return light.Reading{}, err
	}
	return reading, nil
}

func restoreSetting(d controls, i int, want setting) error {
	matches := func(s setting) bool { return s.mode == want.mode && (want.mode == auto || s.value == want.value) }
	current, err := d.read(i)
	if err == nil && matches(current) {
		return nil
	}
	if err := d.write(i, want); err != nil {
		return err
	}
	current, err = d.read(i)
	if err != nil {
		return err
	}
	if !matches(current) {
		return errRestore
	}
	return nil
}

func restoreSettings(d controls, original cameraSettings) error {
	var failures []error
	// Restore gain and backlight before re-enabling automatic exposure.
	// Auto exposure can immediately choose another exposure or gain value.
	for _, i := range []int{backlight, gain, exposure} {
		if err := restoreSetting(d, i, original[i]); err != nil {
			// Retry while exposure is still fixed, before gain can drift.
			if retry := restoreSetting(d, i, original[i]); retry != nil {
				failures = append(failures, retry)
			}
		}
	}
	return errors.Join(failures...)
}

// Stop using a frame if another client arrives or any control changes. Keep
// the exclusive session open through rollback, even if the sample is cancelled.
func controlledReading(ctx context.Context, d controls, alone func() bool, capture func() (light.Reading, error)) (reading light.Reading, err error) {
	original, err := readSettings(d)
	if err != nil {
		return light.Reading{}, errSettings
	}
	changed := false
	defer func() {
		if !changed {
			return
		}
		if restoreErr := restoreSettings(d, original); restoreErr != nil {
			reading, err = light.Reading{}, fmt.Errorf("%w: %v", errRestore, restoreErr)
		} else if err == nil && !alone() {
			reading, err = light.Reading{}, errSettings
		}
	}()
	for i, want := range referenceSettings {
		if err = ctx.Err(); err != nil {
			return light.Reading{}, err
		}
		if !alone() {
			return light.Reading{}, errSettings
		}
		// Changing exposure may change gain as a side effect.
		current, readErr := d.read(i)
		if readErr != nil {
			return light.Reading{}, errSettings
		}
		if current == want {
			continue
		}
		changed = true // Even a failed write can have reached the driver.
		if err := d.write(i, want); err != nil {
			return light.Reading{}, errSettings
		}
	}
	if !alone() {
		return light.Reading{}, errSettings
	}
	reading, err = verifiedReading(d, capture)
	if err != nil {
		return light.Reading{}, err
	}
	if !alone() {
		return light.Reading{}, errSettings
	}
	if err = ctx.Err(); err != nil {
		return light.Reading{}, err
	}
	return reading, nil
}
