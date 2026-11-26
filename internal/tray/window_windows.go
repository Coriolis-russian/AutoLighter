package tray

import (
	"errors"
	"fmt"
	"log"
	"math"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"autolighter/internal/app"
	"autolighter/internal/i18n"
	"autolighter/internal/light"
	"autolighter/internal/settings"
	"autolighter/internal/system"
	"golang.org/x/sys/windows"
)

var (
	user             = windows.NewLazySystemDLL("user32.dll")
	gdi              = windows.NewLazySystemDLL("gdi32.dll")
	shell            = windows.NewLazySystemDLL("shell32.dll")
	registerClass    = user.NewProc("RegisterClassExW")
	unregisterClass  = user.NewProc("UnregisterClassW")
	createWindow     = user.NewProc("CreateWindowExW")
	defaultProc      = user.NewProc("DefWindowProcW")
	loadCursor       = user.NewProc("LoadCursorW")
	setCursor        = user.NewProc("SetCursor")
	loadImage        = user.NewProc("LoadImageW")
	systemMetrics    = user.NewProc("GetSystemMetrics")
	destroyIcon      = user.NewProc("DestroyIcon")
	getMessage       = user.NewProc("GetMessageW")
	translateMessage = user.NewProc("TranslateMessage")
	dispatchMessage  = user.NewProc("DispatchMessageW")
	postMessage      = user.NewProc("PostMessageW")
	postQuit         = user.NewProc("PostQuitMessage")
	destroyWindow    = user.NewProc("DestroyWindow")
	showWindow       = user.NewProc("ShowWindow")
	setPosition      = user.NewProc("SetWindowPos")
	foreground       = user.NewProc("SetForegroundWindow")
	setFocus         = user.NewProc("SetFocus")
	invalidate       = user.NewProc("InvalidateRect")
	beginPaint       = user.NewProc("BeginPaint")
	endPaint         = user.NewProc("EndPaint")
	clientRect       = user.NewProc("GetClientRect")
	getCursor        = user.NewProc("GetCursorPos")
	getMonitor       = user.NewProc("MonitorFromRect")
	monitorInfo      = user.NewProc("GetMonitorInfoW")
	dpiMonitor       = windows.NewLazySystemDLL("shcore.dll").NewProc("GetDpiForMonitor")
	dpiAwareness     = user.NewProc("SetProcessDpiAwarenessContext")
	registerMessage  = user.NewProc("RegisterWindowMessageW")
	setTimer         = user.NewProc("SetTimer")
	killTimer        = user.NewProc("KillTimer")
	captureMouse     = user.NewProc("SetCapture")
	releaseMouse     = user.NewProc("ReleaseCapture")
	trackMouse       = user.NewProc("TrackMouseEvent")
	findWindow       = user.NewProc("FindWindowW")
	setRegion        = user.NewProc("SetWindowRgn")
	createRegion     = gdi.NewProc("CreateRoundRectRgn")
	createDC         = gdi.NewProc("CreateCompatibleDC")
	createBitmap     = gdi.NewProc("CreateCompatibleBitmap")
	selectObject     = gdi.NewProc("SelectObject")
	deleteObject     = gdi.NewProc("DeleteObject")
	deleteDC         = gdi.NewProc("DeleteDC")
	bitBlt           = gdi.NewProc("BitBlt")
	notifyIcon       = shell.NewProc("Shell_NotifyIconW")
	iconRect         = shell.NewProc("Shell_NotifyIconGetRect")
	moduleHandle     = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW")
)

const (
	windowClass        = "AutoLighter.TrayWindow"
	wmTray             = 0x8001
	wmUpdate           = 0x8002
	wmOpen             = 0x8003
	wmClose            = 0x0010
	wmQueryEndSession  = 0x0011
	wmEndSession       = 0x0016
	endSessionCloseApp = 0x00000001
	endSessionLogoff   = 0x80000000
	timerAnimation     = 1
	timerTray          = 2
)

type point struct{ X, Y int32 }
type rect struct{ Left, Top, Right, Bottom int32 }
type winClass struct {
	Size, Style                   uint32
	Proc                          uintptr
	ClassExtra, WindowExtra       int32
	Instance, Icon, Cursor, Brush uintptr
	Menu, Name                    *uint16
	SmallIcon                     uintptr
}
type message struct {
	Window  uintptr
	ID      uint32
	W, L    uintptr
	Time    uint32
	Point   point
	Private uint32
}
type paintStruct struct {
	DC                 uintptr
	Erase              int32
	Rect               rect
	Restore, IncUpdate int32
	Reserved           [32]byte
}
type iconData struct {
	Size                uint32
	Window              uintptr
	ID, Flags, Callback uint32
	Icon                uintptr
	Tip                 [128]uint16
	State, StateMask    uint32
	Info                [256]uint16
	Version             uint32
	InfoTitle           [64]uint16
	InfoFlags           uint32
	GUID                windows.GUID
	BalloonIcon         uintptr
}
type iconIdentifier struct {
	Size   uint32
	Window uintptr
	ID     uint32
	GUID   windows.GUID
}

type window struct {
	hwnd, instance, taskbarCreated uintptr
	icon                           iconData
	draw                           drawing
	menu                           menu
	engine                         *app.Engine
	scale                          float64
	anchor, work                   rect
	visible, tracking              bool
	pressed                        int
	slideCursor                    uintptr
}

var currentWindow *window // Only accessed by the locked message-loop thread.
var callback = syscall.NewCallback(windowProc)

func Run(configPath string) error {
	lock, err := windows.CreateMutex(nil, false, wide(`Local\AutoLighter.Tray`))
	if lock != 0 {
		defer windows.CloseHandle(lock)
	}
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		hwnd, _, _ := findWindow.Call(uintptr(unsafe.Pointer(wide(windowClass))), 0)
		if hwnd != 0 {
			postMessage.Call(hwnd, wmOpen, 0, 0)
		}
		return nil
	}
	if err != nil {
		return err
	}
	return runWindow(configPath)
}

func runWindow(configPath string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := system.RequestEarlyShutdownNotification(); err != nil {
		log.Printf("could not set the Windows shutdown priority: %v", err)
	}
	cfg, configErr := settings.Open(configPath, settings.LegacyPath())
	catalog := i18n.Load(filepath.Join(filepath.Dir(configPath), "locales"), cfg.Language, i18n.WindowsLanguage())
	if dpiAwareness.Find() == nil {
		dpiAwareness.Call(^uintptr(3))
	} // PER_MONITOR_AWARE_V2
	w := &window{scale: 1, pressed: -1, menu: menu{hot: -1}}
	currentWindow = w
	defer func() { currentWindow = nil }()
	if !w.draw.start() {
		w.draw.stop()
		return errors.New(catalog.T("error.graphics"))
	}
	defer w.draw.stop()
	w.instance, _, _ = moduleHandle.Call(0)
	cursor, _, _ := loadCursor.Call(0, 32512)
	w.slideCursor, _, _ = loadCursor.Call(0, 32644) // IDC_SIZEWE
	className := wide(windowClass)
	wc := winClass{Style: 0x20000, Proc: callback, Instance: w.instance, Cursor: cursor, Name: className} // CS_DROPSHADOW
	wc.Size = uint32(unsafe.Sizeof(wc))
	if result, _, err := registerClass.Call(uintptr(unsafe.Pointer(&wc))); result == 0 {
		return fmt.Errorf("%s: %w", catalog.T("error.register"), err)
	}
	defer unregisterClass.Call(uintptr(unsafe.Pointer(className)), w.instance)
	hwnd, _, err := createWindow.Call(0x88, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(wide("AutoLighter"))), 0x80000000, 0, 0, menuWidth, uintptr(w.menu.height()), 0, 0, w.instance, 0)
	if hwnd == 0 {
		return fmt.Errorf("%s: %w", catalog.T("error.window"), err)
	}
	w.hwnd = hwnd
	w.engine = app.Start(configPath, cfg, configErr, catalog, func() { postMessage.Call(hwnd, wmUpdate, 0, 0) })
	defer w.engine.Close()
	w.taskbarCreated, _, _ = registerMessage.Call(uintptr(unsafe.Pointer(wide("TaskbarCreated"))))
	// The first icon group contains the logo rendered at native tray sizes.
	iconWidth, _, _ := systemMetrics.Call(49) // SM_CXSMICON
	iconHeight, _, _ := systemMetrics.Call(50)
	hIcon, _, _ := loadImage.Call(w.instance, 1, 1, iconWidth, iconHeight, 0)
	if hIcon == 0 {
		hIcon, _, _ = user.NewProc("LoadIconW").Call(0, 32512)
	} else {
		defer destroyIcon.Call(hIcon)
	}
	w.icon = iconData{Window: hwnd, ID: 1, Flags: 1 | 2 | 4 | 0x80, Callback: wmTray, Icon: hIcon}
	w.icon.Size = uint32(unsafe.Sizeof(w.icon))
	w.setTooltip("AutoLighter")
	w.addIcon()
	for {
		var msg message
		result, _, err := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(result) == -1 {
			return err
		}
		if result == 0 {
			return nil
		}
		translateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		dispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
	}
}
func (w *window) setTooltip(s string) {
	chars, _ := windows.UTF16FromString(s)
	w.icon.Tip = [128]uint16{}
	copy(w.icon.Tip[:127], chars)
}
func (w *window) addIcon() {
	ok, _, _ := notifyIcon.Call(0, uintptr(unsafe.Pointer(&w.icon)))
	if ok == 0 {
		setTimer.Call(w.hwnd, timerTray, 2000, 0)
		return
	}
	w.icon.Version = 4
	notifyIcon.Call(4, uintptr(unsafe.Pointer(&w.icon)))
	killTimer.Call(w.hwnd, timerTray)
}
func (w *window) syncView(animate bool) {
	now := time.Now()
	view := w.engine.View()
	oldHeight := w.menu.height()
	w.menu.update(view, animate, now)
	tip := "AutoLighter"
	if view.HasReading {
		tip += fmt.Sprintf(" · %.0f %%", view.Reading.Percent)
	}
	if target, known := view.Prediction(view.Band); known {
		tip += " · " + view.Text.T(predictionKey(target))
	}
	oldTip := w.icon.Tip
	w.setTooltip(tip)
	if w.icon.Tip != oldTip {
		notifyIcon.Call(1, uintptr(unsafe.Pointer(&w.icon)))
	}
	if !w.visible {
		return
	}
	if oldHeight != w.menu.height() {
		w.place()
	}
	if w.menu.auto.moving(now) || w.menu.theme.moving(now) {
		setTimer.Call(w.hwnd, timerAnimation, 15, 0)
	}
	w.repaint()
}
func (w *window) repaint() { invalidate.Call(w.hwnd, 0, 0) }
func (w *window) show(keyboard bool) {
	if w.engine == nil {
		return
	}
	w.menu.page, w.menu.hot, w.menu.scroll = home, -1, 0
	w.syncView(false)
	if keyboard {
		w.step(1)
	}
	id := iconIdentifier{Window: w.hwnd, ID: 1}
	id.Size = uint32(unsafe.Sizeof(id))
	status, _, _ := iconRect.Call(uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&w.anchor)))
	if int32(status) < 0 {
		var cursor point
		getCursor.Call(uintptr(unsafe.Pointer(&cursor)))
		w.anchor = rect{cursor.X, cursor.Y, cursor.X + 1, cursor.Y + 1}
	}
	w.place()
	if !w.visible {
		w.visible = true
		w.engine.Send(app.Command{Action: app.MenuOpened})
	}
	showWindow.Call(w.hwnd, 5)
	foreground.Call(w.hwnd)
	setFocus.Call(w.hwnd)
	w.repaint()
	w.engine.Send(app.Command{Action: app.RefreshSystem})
}
func (w *window) hide() {
	if !w.visible {
		return
	}
	w.visible, w.tracking, w.pressed = false, false, -1
	w.engine.Send(app.Command{Action: app.MenuClosed})
	w.menu.editor.dragging = false
	releaseMouse.Call()
	killTimer.Call(w.hwnd, timerAnimation)
	showWindow.Call(w.hwnd, 0)
}
func (w *window) place() {
	mon, _, _ := getMonitor.Call(uintptr(unsafe.Pointer(&w.anchor)), 2)
	info := struct {
		Size         uint32
		Screen, Work rect
		Flags        uint32
	}{}
	info.Size = uint32(unsafe.Sizeof(info))
	monitorInfo.Call(mon, uintptr(unsafe.Pointer(&info)))
	w.work = info.Work
	var dx, dy uint32
	if dpiMonitor.Find() == nil {
		if hr, _, _ := dpiMonitor.Call(mon, 0, uintptr(unsafe.Pointer(&dx)), uintptr(unsafe.Pointer(&dy))); hr == 0 && dx != 0 {
			w.scale = float64(dx) / 96
		}
	}
	workW, workH := int(w.work.Right-w.work.Left), int(w.work.Bottom-w.work.Top)
	if workW > 0 && workH > 0 {
		w.scale = min(w.scale, float64(workW-12)/menuWidth, float64(workH-12)/float64(w.menu.height()))
	}
	pixels := func(v int) int { return int(math.Round(float64(v) * w.scale)) }
	width, height, gap := pixels(menuWidth), pixels(w.menu.height()), pixels(7)
	x := int(w.anchor.Right) - width
	y := int(w.anchor.Top) - height - gap
	if (w.anchor.Top+w.anchor.Bottom)/2 < (info.Screen.Top+info.Screen.Bottom)/2 {
		y = int(w.anchor.Bottom) + gap
	}
	x = max(int(w.work.Left)+gap, min(x, int(w.work.Right)-width-gap))
	y = max(int(w.work.Top)+gap, min(y, int(w.work.Bottom)-height-gap))
	setPosition.Call(w.hwnd, ^uintptr(0), uintptr(x), uintptr(y), uintptr(width), uintptr(height), 0x10)
	r := pixels(22)
	region, _, _ := createRegion.Call(0, 0, uintptr(width+1), uintptr(height+1), uintptr(r), uintptr(r))
	if region != 0 {
		if ok, _, _ := setRegion.Call(w.hwnd, region, 1); ok == 0 {
			deleteObject.Call(region)
		}
	}
}
func (w *window) navigate(p page) {
	w.menu.page, w.menu.hot, w.menu.scroll = p, -1, 0
	if p == cameras {
		for i, d := range w.menu.view.Devices {
			if d.ID == w.menu.view.CameraID {
				w.menu.scroll = max(0, min(i, len(w.menu.view.Devices)-maxDevices))
				break
			}
		}
		w.engine.Send(app.Command{Action: app.RefreshDevices})
	}
	if p == options {
		w.engine.Send(app.Command{Action: app.RefreshSystem})
	}
	w.place()
	w.repaint()
}
func (w *window) back() {
	switch w.menu.page {
	case home:
		w.hide()
	case options:
		w.navigate(home)
	default:
		w.navigate(options)
	}
}
func (w *window) step(direction int) {
	items := w.menu.items()
	if len(items) == 0 {
		return
	}
	if w.menu.page == cameras {
		if direction > 0 && w.menu.hot == len(items)-1 && w.menu.scroll+maxDevices < len(w.menu.view.Devices) {
			w.menu.scroll++
			w.repaint()
			return
		}
		if direction < 0 && w.menu.hot == 1 && w.menu.scroll > 0 {
			w.menu.scroll--
			w.repaint()
			return
		}
	}
	next := w.menu.hot
	if next < 0 && direction < 0 {
		next = 0
	}
	for range items {
		next = (next + direction + len(items)) % len(items)
		if !items[next].disabled {
			w.menu.hot = next
			w.repaint()
			return
		}
	}
}
func (w *window) activate(index int) {
	items := w.menu.items()
	if index < 0 || index >= len(items) || items[index].disabled {
		return
	}
	r := items[index]
	var cmd app.Command
	switch r.id {
	case thresholdItem, toleranceItem:
		return
	case refreshItem:
		cmd.Action = app.RefreshReading
	case autoSwitch:
		cmd.Action = app.ToggleAuto
	case themeSwitch:
		cmd.Action = app.ToggleTheme
	case startupItem:
		cmd.Action = app.ToggleStartup
	case deviceItem:
		cmd = app.Command{Action: app.SelectCamera, ID: r.key}
	case intervalItem:
		cmd = app.Command{Action: app.SelectInterval, Seconds: r.value}
	case languageItem:
		cmd = app.Command{Action: app.SelectLanguage, ID: r.key}
	case openSettings:
		w.navigate(options)
		return
	case openCameras:
		w.navigate(cameras)
		return
	case openIntervals:
		w.navigate(intervals)
		return
	case openLanguages:
		w.navigate(languages)
		return
	case backItem:
		w.back()
		return
	case exitItem:
		destroyWindow.Call(w.hwnd)
		return
	}
	w.engine.Send(cmd)
}

func (w *window) submitBand(b light.Band) {
	if cmd, changed := w.menu.commitBand(b); changed {
		w.engine.Send(cmd)
	}
	w.repaint()
}

func (w *window) adjustKey(delta int) bool {
	items := w.menu.items()
	i := w.menu.hot
	if i < 0 || i >= len(items) {
		return false
	}
	id := items[i].id
	if id != thresholdItem && id != toleranceItem {
		return false
	}
	w.submitBand(moveHandle(w.menu.band(), id, delta))
	return true
}
func (w *window) paint() {
	var paint paintStruct
	dc, _, _ := beginPaint.Call(w.hwnd, uintptr(unsafe.Pointer(&paint)))
	defer endPaint.Call(w.hwnd, uintptr(unsafe.Pointer(&paint)))
	var r rect
	clientRect.Call(w.hwnd, uintptr(unsafe.Pointer(&r)))
	if dc == 0 || r.Right < 1 || r.Bottom < 1 {
		return
	}
	mem, _, _ := createDC.Call(dc)
	if mem == 0 {
		return
	}
	defer deleteDC.Call(mem)
	bmp, _, _ := createBitmap.Call(dc, uintptr(r.Right), uintptr(r.Bottom))
	if bmp == 0 {
		return
	}
	defer deleteObject.Call(bmp)
	old, _, _ := selectObject.Call(mem, bmp)
	defer selectObject.Call(mem, old)
	c := w.draw.begin(mem, w.scale)
	w.menu.paint(c, time.Now())
	c.end()
	bitBlt.Call(dc, 0, 0, uintptr(r.Right), uintptr(r.Bottom), mem, 0, 0, 0xcc0020)
}
func windowProc(hwnd, msg, wp, lp uintptr) uintptr {
	w := currentWindow
	if w != nil && w.hwnd == hwnd {
		if msg == w.taskbarCreated && msg != 0 {
			w.addIcon()
			return 0
		}
		switch msg {
		case wmQueryEndSession:
			return 1 // Windows may still cancel. Consent without doing any work.
		case wmEndSession:
			if wp != 0 {
				// A sign-out or a Restart Manager app close is not a PC shutdown.
				shuttingDownPC := lp&(endSessionLogoff|endSessionCloseApp) == 0
				if w.engine != nil {
					if err := w.engine.EndSession(shuttingDownPC); err != nil {
						log.Printf("could not save the dark Windows theme at shutdown: %v", err)
					}
				}
				postMessage.Call(hwnd, wmClose, 0, 0)
			}
			return 0
		case wmTray:
			switch uint16(lp) {
			case 0x400, 0x401, 0x7b: // NIN_SELECT, NIN_KEYSELECT, WM_CONTEXTMENU
				if w.visible {
					w.hide()
				} else {
					w.show(uint16(lp) == 0x401)
				}
			}
			return 0
		case wmOpen:
			w.show(true)
			return 0
		case wmUpdate:
			if w.engine != nil {
				w.syncView(w.visible)
			}
			return 0
		case 0x000f:
			w.paint()
			return 0 // WM_PAINT
		case 0x0014:
			return 1 // WM_ERASEBKGND
		case 0x0006:
			if uint16(wp) == 0 {
				w.hide()
			}
			return 0 // WM_ACTIVATE
		case 0x001a, 0x031a:
			if w.engine != nil {
				w.engine.Send(app.Command{Action: app.RefreshSystem})
				if msg == 0x001a {
					w.engine.Send(app.Command{Action: app.RefreshLanguage})
				}
			}
			return 0
		case 0x0219, 0x0218:
			if w.engine != nil {
				w.engine.Send(app.Command{Action: app.RefreshDevices})
			}
			return 0
		case 0x02e0:
			if w.visible {
				w.place()
				w.repaint()
			}
			return 0 // WM_DPICHANGED
		case 0x0113:
			if wp == timerTray {
				w.addIcon()
				return 0
			}
			now := time.Now()
			if !w.menu.auto.moving(now) && !w.menu.theme.moving(now) {
				killTimer.Call(hwnd, timerAnimation)
			}
			w.repaint()
			return 0
		case 0x0200, 0x0201, 0x0202:
			x := int(float64(int16(lp)) / w.scale)
			y := int(float64(int16(lp>>16)) / w.scale)
			if w.menu.editor.dragging && msg != 0x0201 {
				w.menu.dragTo(x)
				if msg == 0x0202 {
					w.submitBand(w.menu.editor.draft)
					releaseMouse.Call()
				} else {
					setCursor.Call(w.slideCursor)
					w.repaint()
				}
				return 0
			}
			hit := w.menu.hit(x, y)
			if w.menu.hot != hit {
				w.menu.hot = hit
				w.repaint()
			}
			switch msg {
			case 0x0200:
				if _, ok := w.menu.handleAt(x, y); ok {
					setCursor.Call(w.slideCursor)
				}
				if !w.tracking {
					event := struct {
						Size, Flags uint32
						Window      uintptr
						Hover       uint32
					}{Flags: 2, Window: hwnd}
					event.Size = uint32(unsafe.Sizeof(event))
					trackMouse.Call(uintptr(unsafe.Pointer(&event)))
					w.tracking = true
				}
			case 0x0201:
				w.pressed = hit
				w.menu.beginDrag(x, y)
				captureMouse.Call(hwnd)
			case 0x0202:
				pressed := w.pressed
				w.pressed = -1
				releaseMouse.Call()
				if pressed == hit {
					w.activate(hit)
				}
			}
			return 0
		case 0x001f, 0x0215: // WM_CANCELMODE, WM_CAPTURECHANGED
			w.pressed = -1
			w.menu.editor.dragging = false
			if msg == 0x001f {
				releaseMouse.Call()
			}
			w.repaint()
			return 0
		case 0x02a3:
			w.tracking = false
			if !w.menu.editor.dragging {
				w.menu.hot = -1
			}
			w.repaint()
			return 0
		case 0x020a:
			if w.menu.page == cameras {
				delta := int(int16(wp >> 16))
				if delta != 0 {
					step := 1
					if delta > 0 {
						step = -1
					}
					w.menu.scroll = max(0, min(w.menu.scroll+step, len(w.menu.view.Devices)-maxDevices))
					w.menu.hot = -1
					w.repaint()
				}
			}
			return 0
		case 0x0100:
			if w.menu.editor.dragging {
				if wp == 0x1b {
					w.menu.editor.dragging = false
					releaseMouse.Call()
					w.repaint()
				}
				return 0
			}
			switch wp {
			case 0x1b:
				w.back()
			case 0x25:
				if !w.adjustKey(-1) {
					w.back()
				}
			case 0x26:
				w.step(-1)
			case 0x28, 0x09:
				w.step(1)
			case 0x20, 0x0d:
				w.activate(w.menu.hot)
			case 0x27:
				if w.adjustKey(1) {
					return 0
				}
				if i := w.menu.hot; i >= 0 && i < len(w.menu.items()) {
					switch w.menu.items()[i].id {
					case openSettings, openCameras, openIntervals, openLanguages:
						w.activate(i)
						w.step(1)
					}
				}
			}
			return 0
		case wmClose:
			destroyWindow.Call(hwnd)
			return 0
		case 0x0002:
			notifyIcon.Call(2, uintptr(unsafe.Pointer(&w.icon)))
			postQuit.Call(0)
			return 0
		}
	}
	result, _, _ := defaultProc.Call(hwnd, msg, wp, lp)
	return result
}
