package camera

import (
	"context"
	"time"
	"unsafe"

	"autolighter/internal/light"
	"golang.org/x/sys/windows"
)

const lightClass = "Windows.Devices.Sensors.LightSensor"

var (
	iidLightStatics   = guid("0ec0a650-ddc6-40ab-ace3-ec3359d42c51")
	iidDevices        = guid("c17f100e-3a46-4a78-8013-769dc9b97390")
	cfgMgr            = windows.NewLazySystemDLL("cfgmgr32.dll")
	interfaceProperty = cfgMgr.NewProc("CM_Get_Device_Interface_PropertyW")
	locateNode        = cfgMgr.NewProc("CM_Locate_DevNodeW")
	nodeProperty      = cfgMgr.NewProc("CM_Get_DevNode_PropertyW")
	instanceKey       = windows.DEVPROPKEY{FmtID: windows.DEVPROPGUID(guid("78c34fc8-104a-4aca-9ea4-52d4d2996e57")), PID: 256}
	containerKey      = windows.DEVPROPKEY{FmtID: windows.DEVPROPGUID(guid("8c7ed206-3f8a-4827-b3ab-ae9e1faefc6c")), PID: 2}
	systemContainer   = guid("00000000-0000-0000-ffff-ffffffffffff")
)

// Windows groups the interfaces of one physical peripheral by ContainerId.
// The generic system container is shared by unrelated internal devices.
func containerFor(path string) (windows.GUID, bool) {
	var container windows.GUID
	if path == "" {
		return container, false
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return container, false
	}
	var instance [512]uint16
	var node, kind uint32
	size := uint32(unsafe.Sizeof(instance))
	rc, _, _ := interfaceProperty.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&instanceKey)), uintptr(unsafe.Pointer(&kind)), uintptr(unsafe.Pointer(&instance[0])), uintptr(unsafe.Pointer(&size)), 0)
	if rc != 0 || kind != 0x12 {
		return container, false
	} // DEVPROP_TYPE_STRING
	rc, _, _ = locateNode.Call(uintptr(unsafe.Pointer(&node)), uintptr(unsafe.Pointer(&instance[0])), 0)
	if rc != 0 {
		return container, false
	}
	size = uint32(unsafe.Sizeof(container))
	rc, _, _ = nodeProperty.Call(uintptr(node), uintptr(unsafe.Pointer(&containerKey)), uintptr(unsafe.Pointer(&kind)), uintptr(unsafe.Pointer(&container)), uintptr(unsafe.Pointer(&size)), 0)
	return container, rc == 0 && kind == 0x0d && container != (windows.GUID{}) && container != systemContainer
}

func matchSensors(ctx context.Context, cameras []Camera) {
	factory, err := activate(lightClass, &iidLightStatics)
	if err != nil {
		return
	}
	defer factory.release()
	var selector hstring
	if err = factory.call(6, uintptr(unsafe.Pointer(&selector))); err != nil {
		return
	}
	defer selector.free()
	devices, err := activate("Windows.Devices.Enumeration.DeviceInformation", &iidDevices)
	if err != nil {
		return
	}
	defer devices.release()
	list, err := devices.async(ctx, 10, uintptr(selector)) // FindAllAsyncAqsFilter
	if err != nil {
		return
	}
	defer list.release()
	n, _ := list.number(7)
	matched := make(map[windows.GUID]string)
	for i := uint32(0); i < n; i++ {
		device, err := list.get(6, uintptr(i))
		if err != nil {
			continue
		}
		id, _ := device.string(6)
		device.release()
		if container, ok := containerFor(id); ok {
			matched[container] = id
		}
	}
	if len(matched) == 0 {
		return
	}
	for i := range cameras {
		container, ok := containerFor(cameras[i].deviceID)
		if !ok {
			container, ok = containerFor(cameras[i].ID)
		}
		if ok {
			cameras[i].sensorID = matched[container]
		}
	}
}

func readLux(ctx context.Context, id string) (light.Reading, error) {
	factory, err := activate(lightClass, &iidLightStatics)
	if err != nil {
		return light.Reading{}, err
	}
	defer factory.release()
	key, err := newString(id)
	if err != nil {
		return light.Reading{}, err
	}
	defer key.free()
	sensor, err := factory.async(ctx, 7, uintptr(key)) // LightSensor.FromIdAsync
	if err != nil {
		return light.Reading{}, err
	}
	if sensor == nil {
		return light.Reading{}, messageKey("camera.sensor")
	}
	defer sensor.release()
	// A newly opened sensor can briefly return a null reading while it wakes.
	tick := time.NewTicker(35 * time.Millisecond)
	defer tick.Stop()
	for {
		report, err := sensor.get(6) // GetCurrentReading
		if err != nil {
			return light.Reading{}, err
		}
		if report != nil {
			defer report.release()
			var lux float32
			if err = report.call(7, uintptr(unsafe.Pointer(&lux))); err != nil {
				return light.Reading{}, err
			}
			return light.FromLux(float64(lux))
		}
		select {
		case <-ctx.Done():
			return light.Reading{}, ctx.Err()
		case <-tick.C:
		}
	}
}
