package camera

import (
	"context"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	mfplat              = windows.NewLazySystemDLL("mfplat.dll")
	mfStartup           = mfplat.NewProc("MFStartup")
	mfShutdown          = mfplat.NewProc("MFShutdown")
	createMonitor       = windows.NewLazySystemDLL("mfsensorgroup.dll").NewProc("MFCreateSensorActivityMonitor")
	iidActivityCallback = guid("de5072ee-dbe3-46dc-8a87-b6f631194751")
	iidUnknown          = guid("00000000-0000-0000-c000-000000000046")
	iidMFShutdown       = guid("97ec2ea4-0e42-4937-97ac-9d6d328824e1")
	callbackTable       [4]uintptr
	callbacks           sync.Map // *activitySink -> *activityWatch, until COM releases its last reference
)

func init() {
	callbackTable = [4]uintptr{syscall.NewCallback(activityQuery), syscall.NewCallback(activityAddRef), syscall.NewCallback(activityRelease), syscall.NewCallback(activityReport)}
}

type activitySink struct {
	vtable *[4]uintptr
	refs   atomic.Int32
}

type activityWatch struct {
	name          *uint16
	sink          *activitySink
	pin           runtime.Pinner
	monitor       *object
	mu            sync.Mutex
	self, foreign bool
	update        chan struct{}
}

func activityQuery(s *activitySink, iid *windows.GUID, out **activitySink) uintptr {
	if iid == nil || out == nil {
		return 0x80004003
	}
	*out = nil
	if *iid != iidActivityCallback && *iid != iidUnknown {
		return 0x80004002
	}
	activityAddRef(s)
	*out = s
	return 0
}

func activityAddRef(s *activitySink) uintptr { return uintptr(s.refs.Add(1)) }

func activityRelease(s *activitySink) uintptr {
	n := s.refs.Add(-1)
	if n == 0 {
		w, _ := callbacks.LoadAndDelete(s)
		w.(*activityWatch).pin.Unpin()
	}
	return uintptr(n)
}

func activityReport(s *activitySink, reports *object) uintptr {
	entry, _ := callbacks.Load(s)
	w := entry.(*activityWatch)
	w.mu.Lock()
	defer w.mu.Unlock()
	self, foreign := false, false
	if reports != nil {
		device, err := reports.get(5, uintptr(unsafe.Pointer(w.name))) // GetActivityReportByDeviceName
		if err == nil && device != nil {
			self, foreign = streamingClients(device)
			device.release()
		}
	}
	w.self = self
	w.foreign = w.foreign || foreign // A client seen during this sample disqualifies it.
	select {
	case w.update <- struct{}{}:
	default:
	}
	return 0
}

func streamingClients(device *object) (self, foreign bool) {
	n, err := device.number(5) // GetProcessCount
	if err != nil {
		return false, false
	}
	for i := uint32(0); i < n; i++ {
		p, err := device.get(6, uintptr(i))
		if err != nil || p == nil {
			return false, foreign
		}
		pid, pidErr := p.number(3)
		streaming, streamErr := p.number(4)
		p.release()
		if pidErr != nil || streamErr != nil || pid == 0 {
			return false, foreign
		}
		if streaming != 0 {
			if pid != uint32(os.Getpid()) {
				return false, true
			}
			self = true
		}
	}
	return self, foreign
}

// Start before opening the reader so the first report can identify our own
// stream. An empty report or an unavailable monitor never grants write access.
func watchActivity(deviceID string) *activityWatch {
	name, err := windows.UTF16PtrFromString(deviceID)
	if err != nil || deviceID == "" || createMonitor.Find() != nil || mfStartup.Find() != nil {
		return nil
	}
	hr, _, _ := mfStartup.Call(0x00020070, 0) // MF_VERSION, MFSTARTUP_FULL
	if checkHR(hr) != nil {
		return nil
	}
	s := &activitySink{vtable: &callbackTable}
	s.refs.Store(1)
	w := &activityWatch{name: name, sink: s, update: make(chan struct{}, 1)}
	w.pin.Pin(s)
	callbacks.Store(s, w)
	var monitor *object
	hr, _, _ = createMonitor.Call(uintptr(unsafe.Pointer(s)), uintptr(unsafe.Pointer(&monitor)))
	w.monitor = monitor
	if checkHR(hr) != nil || monitor == nil || monitor.call(3) != nil {
		w.close()
		return nil
	}
	return w
}

func (w *activityWatch) close() {
	if w == nil {
		return
	}
	if w.monitor != nil {
		_ = w.monitor.call(4) // Stop
		if shutdown, err := w.monitor.query(&iidMFShutdown); err == nil {
			_ = shutdown.call(3)
			shutdown.release()
		}
		w.monitor.release()
	}
	activityRelease(w.sink)
	mfShutdown.Call()
}

func (w *activityWatch) state() (bool, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.self, w.foreign
}

func (w *activityWatch) alone() bool {
	self, foreign := w.state()
	return self && !foreign
}

func (w *activityWatch) waitAlone(ctx context.Context) bool {
	if w == nil {
		return false
	}
	timeout := time.NewTimer(time.Second)
	defer timeout.Stop()
	for {
		self, foreign := w.state()
		if self || foreign {
			return self && !foreign
		}
		select {
		case <-ctx.Done():
			return false
		case <-timeout.C:
			return false
		case <-w.update:
		}
	}
}
