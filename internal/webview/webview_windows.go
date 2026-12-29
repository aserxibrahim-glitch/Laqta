// Package webview نافذة الواجهة. تشتغل في عملية منفصلة وتنقفل بالكامل لما تسكّرها،
// فما يبقى بالخلفية إلا المحرك الخفيف.
package webview

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"laqta/internal/com"
	"laqta/internal/lang"
	"laqta/internal/win"
)

const (
	Class      = "LaqtaWindow" // نافذة المكتبة والإعدادات
	PanelClass = "LaqtaPanel"  // الشريط الجانبي فوق اللعبة

	panelWidth = 400       // عرض الشريط بالبكسل المنطقي
	panelIdle  = 90 * 1000 // بعد هذا الوقت وهو مخفي ينقفل بالكامل ويفضّي الذاكرة (ms)
	msgToggle  = win.MsgPanelToggle
	msgClose   = win.MsgPanelClose
)

var (
	user32  = syscall.NewLazyDLL("user32.dll")
	kernel  = syscall.NewLazyDLL("kernel32.dll")
	gdi     = syscall.NewLazyDLL("gdi32.dll")
	dwm     = syscall.NewLazyDLL("dwmapi.dll")
	defProc = user32.NewProc("DefWindowProcW")
)

type rect struct{ L, T, R, B int32 }

type window struct {
	hwnd       uintptr
	controller uintptr
	url        string
	err        error
	scale      float64
	envH, ctlH *handler
	create     uintptr

	panel   bool
	debug   bool
	visible bool
	shownAt time.Time
	hidAt   time.Time
	prev    uintptr // النافذة (اللعبة) اللي كانت بالأمام قبل ما يطلع الشريط
}

var self *window

type monitorInfo struct {
	Size          uint32
	Monitor, Work rect
	Flags         uint32
}

// place يحط الشريط على يسار الشاشة اللي فيها المستخدم، بطولها كامل.
func (w *window) place() {
	mon, _, _ := user32.NewProc("MonitorFromWindow").Call(w.prev, 1)
	mi := monitorInfo{}
	mi.Size = uint32(unsafe.Sizeof(mi))
	user32.NewProc("GetMonitorInfoW").Call(mon, uintptr(unsafe.Pointer(&mi)))
	w.scale = win.MonitorScale(mon) * win.TextScale()
	m := mi.Monitor
	width := min(int32(panelWidth*w.scale), m.R-m.L)
	const topmost = ^uintptr(0)
	user32.NewProc("SetWindowPos").Call(w.hwnd, topmost, uintptr(m.L), uintptr(m.T), uintptr(width), uintptr(m.B-m.T), 0x10)
}

func (w *window) show() {
	fg, _, _ := user32.NewProc("GetForegroundWindow").Call()
	if fg != w.hwnd {
		w.prev = fg
	}
	w.place()
	user32.NewProc("KillTimer").Call(w.hwnd, 1)
	w.visible, w.shownAt = true, time.Now()
	affinity := uintptr(0x11) // الشريط ما يطلع في الكليبات
	if w.debug {
		affinity = 0
	}
	user32.NewProc("SetWindowDisplayAffinity").Call(w.hwnd, affinity)
	if w.controller != 0 {
		com.Call(w.controller, 4, 1)
	}
	user32.NewProc("ShowWindow").Call(w.hwnd, 5)
	user32.NewProc("SetForegroundWindow").Call(w.hwnd)
	if w.controller != 0 {
		com.Call(w.controller, 12, 0)
	}
}

// بعد الإخفاء: وين يروح التركيز.
const (
	focusNothing = iota
	focusGame    // نرجّعه للعبة
	focusMain    // نسلّمه لنافذة المكتبة
)

func (w *window) hide(focus uintptr) {
	if !w.visible {
		return
	}
	w.visible, w.hidAt = false, time.Now()
	switch focus {
	case focusGame:
		if w.prev != 0 {
			user32.NewProc("SetForegroundWindow").Call(w.prev)
		}
	case focusMain:
		if !win.FocusUI(Class) {
			win.AllowForeground(-1)
		}
	}
	user32.NewProc("ShowWindow").Call(w.hwnd, 0)
	if w.controller != 0 {
		com.Call(w.controller, 4, 0) // يوقف الرسم والتحديث
	}
	user32.NewProc("SetTimer").Call(w.hwnd, 1, panelIdle, 0)
}

// handler كائن COM بسيط يستقبل نتيجة عملية غير متزامنة.
type handler struct {
	vtbl *[4]uintptr
	fn   func(hr, obj uintptr)
}

var (
	handlerVtbl [4]uintptr
	alive       []*handler // نمنع جامع القمامة من حذفها
	refused     = []com.GUID{
		{A: 0x00000003, D: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}},                                         // IMarshal
		{A: 0x94EA2B94, B: 0xE9CC, C: 0x49E0, D: [8]byte{0xC0, 0xFF, 0xEE, 0x64, 0xCA, 0x8F, 0x5B, 0x90}}, // IAgileObject
		{A: 0xECC8691B, B: 0xC1DB, C: 0x4DC0, D: [8]byte{0x85, 0x5E, 0x65, 0xF6, 0xC5, 0x51, 0xAF, 0x49}}, // INoMarshal
		{A: 0x0000001B, D: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}},                                         // IdentityUnmarshal
	}
	iidController2 = com.GUID{A: 0xC979903E, B: 0xD4CA, C: 0x4228, D: [8]byte{0x92, 0xEB, 0x47, 0xEE, 0x3F, 0xA9, 0x6E, 0xAB}}
)

func newHandler(fn func(hr, obj uintptr)) *handler {
	if handlerVtbl[0] == 0 {
		handlerVtbl[0] = syscall.NewCallback(func(this, iid, out uintptr) uintptr {
			id := *(*com.GUID)(com.Ptr(iid))
			for _, r := range refused {
				if id == r {
					*(*uintptr)(com.Ptr(out)) = 0
					return 0x80004002 // E_NOINTERFACE
				}
			}
			*(*uintptr)(com.Ptr(out)) = this
			return 0
		})
		one := syscall.NewCallback(func(this uintptr) uintptr { return 1 })
		handlerVtbl[1], handlerVtbl[2] = one, one
		handlerVtbl[3] = syscall.NewCallback(func(this, hr, obj uintptr) uintptr {
			(*handler)(com.Ptr(this)).fn(hr, obj)
			return 0
		})
	}
	h := &handler{vtbl: &handlerVtbl, fn: fn}
	alive = append(alive, h)
	return h
}

// runtimeDLL يلقى WebView2 المثبت مع ويندوز.
func runtimeDLL() (string, error) {
	const key = `SOFTWARE\Microsoft\EdgeUpdate\ClientState\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
	for _, root := range []syscall.Handle{syscall.HKEY_LOCAL_MACHINE, syscall.HKEY_CURRENT_USER} {
		dir := win.RegString(root, key, "EBWebView", 0x0200)
		if dir == "" {
			continue
		}
		arch := map[string]string{"amd64": "x64", "arm64": "arm64", "386": "x86"}[runtime.GOARCH]
		p := filepath.Join(dir, "EBWebView", arch, "EmbeddedBrowserWebView.dll")
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", errors.New("WebView2 غير موجود")
}

// Open يفتح النافذة وينتظر لين تنقفل. لو WebView2 غير متوفر يفتح الواجهة بنافذة Edge.
func Open(url, dataDir string) error {
	if err := open(&window{url: url, scale: 1}, dataDir); err != nil {
		return edge(url)
	}
	return nil
}

// OpenPanel يفتح الشريط الجانبي. يبقى جاهز بالخلفية فترة قصيرة بعد إخفائه ثم ينقفل.
func OpenPanel(url, dataDir string, debug bool) error {
	return open(&window{url: url, scale: 1, panel: true, debug: debug}, dataDir)
}

func edge(url string) error {
	for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles")} {
		p := filepath.Join(base, `Microsoft\Edge\Application\msedge.exe`)
		if _, err := os.Stat(p); err == nil {
			return exec.Command(p, "--app="+url, "--window-size=1240,800").Start()
		}
	}
	win.OpenPath(url)
	return nil
}

func open(w *window, dataDir string) error {
	dll, err := runtimeDLL()
	if err != nil {
		return err
	}
	runtime.LockOSThread()
	com.Init(com.STA)
	self = w
	if p := user32.NewProc("GetDpiForSystem"); p.Find() == nil {
		if d, _, _ := p.Call(); d > 0 {
			w.scale = float64(d) / 96
		}
	}
	if w.panel {
		w.makePanel()
	} else {
		w.makeWindow()
	}
	if w.hwnd == 0 {
		return errors.New("window")
	}

	w.ctlH = newHandler(func(hr, ctl uintptr) {
		if com.Failed(hr) || ctl == 0 {
			w.fail(com.Err("controller", hr))
			return
		}
		com.Call(ctl, 1) // AddRef
		w.controller = ctl
		if c2 := com.Query(ctl, &iidController2); c2 != 0 {
			com.Call(c2, 27, 0xFF|0x07<<8|0x08<<16|0x0A<<24) // خلفية سوداء بدل الوميض الأبيض
			com.Release(&c2)
		}
		w.resize()
		var view, set uintptr
		com.Call(ctl, 25, uintptr(unsafe.Pointer(&view)))
		if view == 0 {
			w.fail(errors.New("view"))
			return
		}
		com.Call(view, 3, uintptr(unsafe.Pointer(&set)))
		if set != 0 {
			com.Call(set, 10, 0) // شريط الحالة
			com.Call(set, 12, 0) // أدوات المطور
			com.Call(set, 14, 0) // قائمة الزر الأيمن
			com.Release(&set)
		}
		u, _ := syscall.UTF16PtrFromString(w.url)
		if hr := com.Call(view, 5, uintptr(unsafe.Pointer(u))); com.Failed(hr) {
			w.fail(com.Err("navigate", hr))
		}
		if w.panel && !w.visible {
			com.Call(ctl, 4, 0)
		}
		com.Call(ctl, 12, 0) // التركيز
	})
	w.envH = newHandler(func(hr, env uintptr) {
		if com.Failed(hr) || env == 0 {
			w.fail(com.Err("environment", hr))
			return
		}
		if hr := com.Call(env, 3, w.hwnd, uintptr(unsafe.Pointer(w.ctlH))); com.Failed(hr) {
			w.fail(com.Err("create controller", hr))
		}
	})

	lib := syscall.NewLazyDLL(dll)
	create := lib.NewProc("CreateWebViewEnvironmentWithOptionsInternal")
	if err := create.Find(); err != nil {
		user32.NewProc("DestroyWindow").Call(w.hwnd)
		return err
	}
	dir, _ := syscall.UTF16PtrFromString(filepath.Join(dataDir, "webview"))
	hr, _, _ := create.Call(1, 0, uintptr(unsafe.Pointer(dir)), 0, uintptr(unsafe.Pointer(w.envH)))
	if com.Failed(hr) {
		user32.NewProc("DestroyWindow").Call(w.hwnd)
		return com.Err("CreateWebViewEnvironment", hr)
	}

	var m struct {
		Hwnd           uintptr
		Message        uint32
		WParam, LParam uintptr
		Time           uint32
		X, Y           int32
		_              uint32
	}
	get, tr, disp := user32.NewProc("GetMessageW"), user32.NewProc("TranslateMessage"), user32.NewProc("DispatchMessageW")
	for {
		r, _, _ := get.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		tr.Call(uintptr(unsafe.Pointer(&m)))
		disp.Call(uintptr(unsafe.Pointer(&m)))
	}
	return w.err
}

func (w *window) fail(err error) {
	w.err = err
	user32.NewProc("DestroyWindow").Call(w.hwnd)
}

// register يسجّل نوع النافذة ويرجع اسمه ومقبض البرنامج.
func register(class string) (name *uint16, inst uintptr) {
	inst, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	name, _ = syscall.UTF16PtrFromString(class)
	icon, _, _ := user32.NewProc("LoadImageW").Call(inst, 1, 1, 0, 0, 0x8040)
	cursor, _, _ := user32.NewProc("LoadCursorW").Call(0, 32512)
	bg, _, _ := gdi.NewProc("CreateSolidBrush").Call(0x0A0807)
	wc := struct {
		Size, Style                                    uint32
		Proc                                           uintptr
		ClsExtra, WndExtra                             int32
		Instance, Icon, Cursor, Bg, Menu, Name, IconSm uintptr
	}{Proc: syscall.NewCallback(proc), Instance: inst, Icon: icon, Cursor: cursor, Bg: bg, Name: uintptr(unsafe.Pointer(name)), IconSm: icon}
	wc.Size = uint32(unsafe.Sizeof(wc))
	user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc)))
	runtime.KeepAlive(name)
	return name, inst
}

func (w *window) makePanel() {
	name, inst := register(PanelClass)
	title, _ := syscall.UTF16PtrFromString(lang.T("لقطة"))
	// TOPMOST | TOOLWINDOW: فوق اللعبة وبدون زر في شريط المهام. POPUP | CLIPCHILDREN.
	w.hwnd, _, _ = user32.NewProc("CreateWindowExW").Call(0x8|0x80, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(title)),
		0x80000000|0x02000000, 0, 0, 10, 10, 0, 0, inst, 0)
	if w.hwnd != 0 {
		w.show()
	}
}

func (w *window) makeWindow() {
	name, inst := register(Class)
	title, _ := syscall.UTF16PtrFromString(lang.T("لقطة"))

	sw, _, _ := user32.NewProc("GetSystemMetrics").Call(0)
	sh, _, _ := user32.NewProc("GetSystemMetrics").Call(1)
	place := func() (x, y, W, H uintptr) {
		ww := min(int(1240*w.scale), int(sw)*94/100)
		hh := min(int(800*w.scale), int(sh)*90/100)
		return uintptr((int(sw) - ww) / 2), uintptr((int(sh) - hh) / 2), uintptr(ww), uintptr(hh)
	}
	x, y, W, H := place()
	w.hwnd, _, _ = user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(title)),
		0x00CF0000, x, y, W, H, 0, 0, inst, 0)
	// التكبير الفعلي للشاشة (مثل 125%) ما ينعرف بدقة إلا بعد إنشاء النافذة.
	if p := user32.NewProc("GetDpiForWindow"); p.Find() == nil {
		if d, _, _ := p.Call(w.hwnd); d > 0 {
			w.scale = float64(d) / 96 * win.TextScale()
			x, y, W, H = place()
			user32.NewProc("SetWindowPos").Call(w.hwnd, 0, x, y, W, H, 0x14)
		}
	}
	attr := func(id uintptr, v uint32) {
		dwm.NewProc("DwmSetWindowAttribute").Call(w.hwnd, id, uintptr(unsafe.Pointer(&v)), 4)
	}
	attr(20, 1)        // شريط عنوان داكن
	attr(35, 0x0A0807) // لون الشريط (ويندوز 11)
	user32.NewProc("ShowWindow").Call(w.hwnd, 5)
	user32.NewProc("SetForegroundWindow").Call(w.hwnd)
}

func (w *window) resize() {
	if w.controller == 0 {
		return
	}
	var r rect
	user32.NewProc("GetClientRect").Call(w.hwnd, uintptr(unsafe.Pointer(&r)))
	com.Call(w.controller, 6, uintptr(unsafe.Pointer(&r)))
}

func proc(hwnd, msg, wp, lp uintptr) uintptr {
	w := self
	msg &= 0xFFFFFFFF
	if w.panel {
		switch msg {
		case 0x0006: // ACTIVATE: ضغط برا الشريط أو رجع للعبة
			if wp&0xFFFF == 0 && time.Since(w.shownAt) > 500*time.Millisecond {
				w.hide(focusNothing)
			}
		case msgToggle:
			if w.visible {
				w.hide(focusGame)
			} else if time.Since(w.hidAt) > 350*time.Millisecond { // ضغطة الأيقونة نفسها تخفيه، ما نرجّع نفتحه
				w.show()
			}
			return 0
		case msgClose:
			w.hide(wp)
			return 0
		case 0x0113: // TIMER
			user32.NewProc("KillTimer").Call(hwnd, 1)
			if !w.visible {
				msg = 0x0010
			}
		case 0x0024, 0x02E0:
			return 0
		}
	}
	switch msg {
	case 0x0005: // SIZE
		w.resize()
		if w.controller != 0 {
			v := uintptr(1)
			if wp == 1 { // مصغّرة: نوقف الرسم
				v = 0
			}
			com.Call(w.controller, 4, v)
		}
		return 0
	case 0x0003: // MOVE
		if w.controller != 0 {
			com.Call(w.controller, 23)
		}
	case 0x0007: // SETFOCUS
		if w.controller != 0 {
			com.Call(w.controller, 12, 0)
		}
		return 0
	case 0x0024: // GETMINMAXINFO
		mm := (*[10]int32)(com.Ptr(lp))
		mm[6], mm[7] = int32(900*w.scale), int32(600*w.scale)
		return 0
	case 0x02E0: // DPICHANGED
		w.scale = float64(wp&0xFFFF) / 96 * win.TextScale()
		r := (*rect)(com.Ptr(lp))
		user32.NewProc("SetWindowPos").Call(hwnd, 0, uintptr(r.L), uintptr(r.T), uintptr(r.R-r.L), uintptr(r.B-r.T), 0x14)
		return 0
	case 0x0010: // CLOSE
		if w.controller != 0 {
			com.Call(w.controller, 24)
			com.Release(&w.controller)
		}
		user32.NewProc("DestroyWindow").Call(hwnd)
		return 0
	case 0x0002: // DESTROY
		user32.NewProc("PostQuitMessage").Call(0)
		return 0
	}
	r, _, _ := defProc.Call(hwnd, msg, wp, lp)
	return r
}
