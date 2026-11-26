// The camera worker is the only caller of these Windows Runtime interfaces.
// Method numbers follow the SDK's IInspectable vtables (six base methods).
package camera

import (
	"context"
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	combase        = windows.NewLazySystemDLL("combase.dll")
	roInitialize   = combase.NewProc("RoInitialize")
	roUninitialize = combase.NewProc("RoUninitialize")
	roActivate     = combase.NewProc("RoActivateInstance")
	roFactory      = combase.NewProc("RoGetActivationFactory")
	createString   = combase.NewProc("WindowsCreateString")
	deleteString   = combase.NewProc("WindowsDeleteString")
	stringData     = combase.NewProc("WindowsGetStringRawBuffer")
	copyMemory     = windows.NewLazySystemDLL("ntdll.dll").NewProc("RtlMoveMemory")
	iidAsyncInfo   = guid("00000036-0000-0000-c000-000000000046")
	iidClosable    = guid("30d5a829-7fa4-4026-83bb-d75bae4ea99e")
)

func guid(id string) windows.GUID {
	g, err := windows.GUIDFromString("{" + id + "}")
	if err != nil {
		panic(err)
	}
	return g
}

type hresult uint32

func (e hresult) Error() string { return fmt.Sprintf("Windows 0x%08X", uint32(e)) }
func checkHR(value uintptr) error {
	if int32(value) < 0 {
		return hresult(value)
	}
	return nil
}

// Open binds the caller to a COM apartment until the returned function runs.
func Open() (func(), error) {
	runtime.LockOSThread()
	hr, _, _ := roInitialize.Call(1) // RO_INIT_MULTITHREADED
	if err := checkHR(hr); err != nil {
		runtime.UnlockOSThread()
		return nil, err
	}
	return func() { roUninitialize.Call(); runtime.UnlockOSThread() }, nil
}

type hstring uintptr

func newString(s string) (hstring, error) {
	u, err := windows.UTF16FromString(s)
	if err != nil {
		return 0, err
	}
	var out hstring
	hr, _, _ := createString.Call(uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&out)))
	return out, checkHR(hr)
}

func (s hstring) free() { deleteString.Call(uintptr(s)) }

type object struct{ vtable *[64]uintptr }

// The arguments can include pointers to Go output variables. This directive
// keeps them alive at their original addresses across the native call.
//
//go:uintptrescapes
func (o *object) call(index int, args ...uintptr) error {
	native := append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)
	hr, _, _ := syscall.SyscallN(o.vtable[index], native...)
	return checkHR(hr)
}

func (o *object) release() {
	if o != nil {
		syscall.SyscallN(o.vtable[2], uintptr(unsafe.Pointer(o)))
	}
}

func (o *object) query(iid *windows.GUID) (*object, error) {
	return o.get(0, uintptr(unsafe.Pointer(iid)))
}

func (o *object) close() {
	if o == nil {
		return
	}
	if closer, err := o.query(&iidClosable); err == nil {
		_ = closer.call(6)
		closer.release()
	}
	o.release()
}

//go:uintptrescapes
func (o *object) get(index int, args ...uintptr) (*object, error) {
	var out *object
	var pinned runtime.Pinner
	pinned.Pin(&out)
	defer pinned.Unpin()
	err := o.call(index, append(args, uintptr(unsafe.Pointer(&out)))...)
	return out, err
}

func (o *object) number(index int) (uint32, error) {
	var n uint32
	err := o.call(index, uintptr(unsafe.Pointer(&n)))
	return n, err
}

func (o *object) string(index int) (string, error) {
	var s hstring
	if err := o.call(index, uintptr(unsafe.Pointer(&s))); err != nil {
		return "", err
	}
	defer s.free()
	var n uint32
	ptr, _, _ := stringData.Call(uintptr(s), uintptr(unsafe.Pointer(&n)))
	if ptr == 0 || n == 0 {
		return "", nil
	}
	chars := make([]uint16, n)
	copyMemory.Call(uintptr(unsafe.Pointer(&chars[0])), ptr, uintptr(n)*2)
	return windows.UTF16ToString(chars), nil
}

func activate(class string, factory *windows.GUID) (*object, error) {
	name, err := newString(class)
	if err != nil {
		return nil, err
	}
	defer name.free()
	var out *object
	var hr uintptr
	if factory == nil {
		hr, _, _ = roActivate.Call(uintptr(name), uintptr(unsafe.Pointer(&out)))
	} else {
		hr, _, _ = roFactory.Call(uintptr(name), uintptr(unsafe.Pointer(factory)), uintptr(unsafe.Pointer(&out)))
	}
	return out, checkHR(hr)
}

// waitResult handles IAsyncAction and IAsyncOperation on the worker thread.
// GetResults is called only when the operation reaches a terminal state.
func waitResult(ctx context.Context, op *object, result unsafe.Pointer) error {
	if op == nil {
		return messageKey("camera.operation")
	}
	defer op.release()
	info, err := op.query(&iidAsyncInfo)
	if err != nil {
		return err
	}
	defer info.release()
	tick := time.NewTicker(12 * time.Millisecond)
	defer tick.Stop()
	for {
		status, err := info.number(7) // IAsyncInfo.Status
		if err != nil {
			return err
		}
		if status != 0 {
			defer info.call(10) // IAsyncInfo.Close
			if result == nil {
				return op.call(8)
			}
			return op.call(8, uintptr(result))
		}
		select {
		case <-ctx.Done():
			_ = info.call(9) // Cancel
			return ctx.Err()
		case <-tick.C:
		}
	}
}

//go:uintptrescapes
func (o *object) async(ctx context.Context, index int, args ...uintptr) (*object, error) {
	op, err := o.get(index, args...)
	if err != nil {
		return nil, err
	}
	var out *object
	err = waitResult(ctx, op, unsafe.Pointer(&out))
	return out, err
}
