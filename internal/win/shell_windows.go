package win

import (
	"laqta/internal/lang"

	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

const (
	shellClass = "LaqtaShell"
	toastClass = "LaqtaToast"

	wmDestroy     = 0x0002
	wmPaint       = 0x000F
	wmClose       = 0x0010
	wmTimer       = 0x0113
	wmHotkey      = 0x0312
	wmLButtonUp   = 0x0202
	wmLButtonDbl  = 0x0203
	wmRButtonUp   = 0x0205
	wmTray        = 0x8001
	wmInvoke      = 0x8002
	wmOpenRequest = 0x8003
	wmEndSession  = 0x0016
	wmPower       = 0x0218
)

type platform struct {
	hwnd, toast  uintptr
	mu           sync.Mutex
	queue        []func()
	icons        [3]uintptr
	state        int
	tip          string
	taskbarMsg   uintptr
	toastTitle   string
	toastBody    string
	toastKind    int
	scale        float64
	registered   map[int]bool
	ready        chan struct{}
	fontT, fontB uintptr
}

var (
	theShell          *Shell
	procDefWindowProc = user32.NewProc("DefWindowProcW")
	procPostMessage   = user32.NewProc("PostMessageW")
	procShellNotify   = shell32.NewProc("Shell_NotifyIconW")
	procSetWindowPos  = user32.NewProc("SetWindowPos")
	procShowWindow    = user32.NewProc("ShowWindow")

	procGetDpiForMonitor = syscall.NewLazyDLL("shcore.dll").NewProc("GetDpiForMonitor")
)

type wndClass struct {
	Size, Style                        uint32
	Proc                               uintptr
	ClsExtra, WndExtra                 int32
	Instance, Icon, Cursor, Background uintptr
	Menu, Name                         uintptr
	IconSm                             uintptr
}

type notifyIcon struct {
	Size            uint32
	Hwnd            uintptr
	ID, Flags, Msg  uint32
	Icon            uintptr
	Tip             [128]uint16
	State, StateMsk uint32
	Info            [256]uint16
	Version         uint32
	InfoTitle       [64]uint16
	InfoFlags       uint32
	GUID            [16]byte
	Balloon         uintptr
}

type msg struct {
	Hwnd           uintptr
	Message        uint32
	WParam, LParam uintptr
	Time           uint32
	Pt             point
	_              uint32
}

func moduleHandle() uintptr {
	h, _, _ := kernel32.NewProc("GetModuleHandleW").Call(0)
	return h
}

// FirstInstance يرجع false لو البرنامج شغال من قبل، ويطلب من النسخة الشغالة تفتح الواجهة.
func FirstInstance() bool {
	_, _, err := kernel32.NewProc("CreateMutexW").Call(0, 0, uintptr(w16(`Local\LaqtaSingleInstance`)))
	if err != syscall.Errno(183) { // ERROR_ALREADY_EXISTS
		return true
	}
	h, _, _ := user32.NewProc("FindWindowW").Call(uintptr(w16(shellClass)), 0)
	if h != 0 {
		user32.NewProc("AllowSetForegroundWindow").Call(^uintptr(0))
		procPostMessage.Call(h, wmOpenRequest, 0, 0)
	}
	return false
}

// FocusUI يجيب نافذة الواجهة للأمام لو كانت مفتوحة.
func FocusUI(class string) bool {
	h, _, _ := user32.NewProc("FindWindowW").Call(uintptr(w16(class)), 0)
	if h == 0 {
		return false
	}
	if r, _, _ := user32.NewProc("IsIconic").Call(h); r != 0 {
		procShowWindow.Call(h, 9)
	}
	user32.NewProc("SetForegroundWindow").Call(h)
	return true
}

// SendWindow يرسل رسالة لنافذة من نوع معيّن، ويرجع false لو مو موجودة.
func SendWindow(class string, msg uint32, arg uintptr) bool {
	h, _, _ := user32.NewProc("FindWindowW").Call(uintptr(w16(class)), 0)
	if h == 0 {
		return false
	}
	AllowForeground(-1)
	procPostMessage.Call(h, uintptr(msg), arg, 0)
	return true
}

// MonitorScale تكبير شاشة معيّنة (1.25 يعني 125%).
func MonitorScale(mon uintptr) float64 {
	var x, y uint32
	if hr, _, _ := procGetDpiForMonitor.Call(mon, 0, uintptr(unsafe.Pointer(&x)), uintptr(unsafe.Pointer(&y))); hr == 0 && x > 0 {
		return float64(x) / 96
	}
	return 1
}

// SetTitle يغيّر عنوان نافذة مفتوحة (لما تتغير اللغة).
func SetTitle(class, title string) {
	if h, _, _ := user32.NewProc("FindWindowW").Call(uintptr(w16(class)), 0); h != 0 {
		// WM_SETTEXT مع SMTO_ABORTIFHUNG
		user32.NewProc("SendMessageTimeoutW").Call(h, 0x000C, 0, uintptr(w16(title)), 0x2, 500, 0)
	}
}

// UIArabic هل واجهة ويندوز عربية.
func UIArabic() bool {
	id, _, _ := kernel32.NewProc("GetUserDefaultUILanguage").Call()
	return id&0x3FF == 0x01
}

// AllowForeground يسمح لعملية الواجهة تطلع للأمام.
func AllowForeground(pid int) {
	user32.NewProc("AllowSetForegroundWindow").Call(uintptr(pid))
}

// Run يشغّل دورة الرسائل على الـ thread الحالي ولا يرجع إلا بعد Quit.
func (s *Shell) Run() {
	runtime.LockOSThread()
	theShell = s
	s.registered = map[int]bool{}
	s.scale = 1
	if p := user32.NewProc("GetDpiForSystem"); p.Find() == nil {
		if d, _, _ := p.Call(); d > 0 {
			s.scale = float64(d) / 96
		}
	}
	inst := moduleHandle()
	for i := range s.icons {
		s.icons[i], _, _ = user32.NewProc("LoadImageW").Call(inst, uintptr(i+1), 1, 0, 0, 0x8040)
	}
	proc := syscall.NewCallback(wndProc)
	register := user32.NewProc("RegisterClassExW")
	create := user32.NewProc("CreateWindowExW")
	for _, name := range []string{shellClass, toastClass} {
		n := w16(name)
		wc := wndClass{Proc: proc, Instance: inst, Name: uintptr(n)}
		wc.Size = uint32(unsafe.Sizeof(wc))
		register.Call(uintptr(unsafe.Pointer(&wc)))
		runtime.KeepAlive(n)
	}
	s.hwnd, _, _ = create.Call(0, uintptr(w16(shellClass)), uintptr(w16("Laqta")), 0, 0, 0, 0, 0, 0, 0, inst, 0)
	// LAYERED | TRANSPARENT | TOPMOST | TOOLWINDOW | NOACTIVATE — ما تأخذ التركيز ولا الماوس من اللعبة.
	s.toast, _, _ = create.Call(0x00080000|0x20|0x8|0x80|0x08000000, uintptr(w16(toastClass)), 0, 0x80000000, 0, 0, 10, 10, 0, 0, inst, 0)
	user32.NewProc("SetLayeredWindowAttributes").Call(s.toast, 0, 240, 2)
	s.makeFonts()
	s.taskbarMsg, _, _ = user32.NewProc("RegisterWindowMessageW").Call(uintptr(w16("TaskbarCreated")))
	s.notify(0)
	// GUID_CONSOLE_DISPLAY_STATE: ويندوز يبلغنا لما تنطفي الشاشة أو تشتغل.
	display := syscall.GUID{Data1: 0x6fe69556, Data2: 0x704a, Data3: 0x47a0, Data4: [8]byte{0x8f, 0x24, 0xc2, 0x8d, 0x93, 0x6f, 0xda, 0x47}}
	user32.NewProc("RegisterPowerSettingNotification").Call(s.hwnd, uintptr(unsafe.Pointer(&display)), 0)
	close(s.ready)
	procPostMessage.Call(s.hwnd, wmInvoke, 0, 0)

	get, translate, dispatch := user32.NewProc("GetMessageW"), user32.NewProc("TranslateMessage"), user32.NewProc("DispatchMessageW")
	var m msg
	for {
		r, _, _ := get.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		translate.Call(uintptr(unsafe.Pointer(&m)))
		dispatch.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func (s *Shell) makeFonts() {
	font := func(px float64, weight uintptr) uintptr {
		h, _, _ := gdi32.NewProc("CreateFontW").Call(uintptr(int(-px*s.scale)), 0, 0, 0, weight, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(w16("Segoe UI")))
		return h
	}
	for _, f := range []uintptr{s.fontT, s.fontB} {
		if f != 0 {
			gdi32.NewProc("DeleteObject").Call(f)
		}
	}
	s.fontT, s.fontB = font(16, 600), font(13, 400)
}

// Prepare لازم تُستدعى قبل Run وقبل أي Invoke.
func (s *Shell) Prepare() { s.ready = make(chan struct{}) }

// Invoke ينفّذ الدالة على thread النوافذ.
func (s *Shell) Invoke(fn func()) {
	s.mu.Lock()
	s.queue = append(s.queue, fn)
	s.mu.Unlock()
	select {
	case <-s.ready:
		procPostMessage.Call(s.hwnd, wmInvoke, 0, 0)
	default:
	}
}

func (s *Shell) Quit() {
	s.Invoke(func() {
		s.notify(2)
		user32.NewProc("PostQuitMessage").Call(0)
	})
}

func (s *Shell) SetTray(state int, tip string) {
	s.Invoke(func() {
		if s.state == state && s.tip == tip {
			return
		}
		s.state, s.tip = state, tip
		s.notify(1)
	})
}

func (s *Shell) notify(op uintptr) { // 0 إضافة، 1 تعديل، 2 حذف
	n := notifyIcon{Hwnd: s.hwnd, ID: 1, Flags: 1 | 2 | 4, Msg: wmTray, Icon: s.icons[s.state]}
	n.Size = uint32(unsafe.Sizeof(n))
	tip := s.tip
	if tip == "" {
		tip = "Laqta"
	}
	t, _ := syscall.UTF16FromString(tip)
	copy(n.Tip[:127], t)
	if r, _, _ := procShellNotify.Call(op, uintptr(unsafe.Pointer(&n))); r == 0 && op == 1 {
		procShellNotify.Call(0, uintptr(unsafe.Pointer(&n)))
	}
}

// SetHotkeys يسجّل الاختصارات ويرجع خطأ لكل اختصار ما اشتغل.
func (s *Shell) SetHotkeys(keys map[string]string) map[string]string {
	done := make(chan map[string]string, 1)
	s.Invoke(func() {
		errs := map[string]string{}
		for id := range s.registered {
			user32.NewProc("UnregisterHotKey").Call(s.hwnd, uintptr(id))
		}
		s.registered = map[int]bool{}
		for name, combo := range keys {
			id := hotkeyIDs[name]
			if id == 0 || combo == "" {
				continue
			}
			mods, vk, err := ParseHotkey(combo)
			if err != nil {
				errs[name] = err.Error()
				continue
			}
			if r, _, _ := user32.NewProc("RegisterHotKey").Call(s.hwnd, uintptr(id), uintptr(mods|modNoRepeat), uintptr(vk)); r == 0 {
				errs[name] = "الاختصار محجوز لبرنامج ثاني"
				continue
			}
			s.registered[id] = true
		}
		done <- errs
	})
	return <-done
}

var displayOff atomic.Bool

// DisplayOff هل الشاشة مطفية الآن (توفير الطاقة أو غطا اللابتوب).
func DisplayOff() bool { return displayOff.Load() }

// Toast إشعار صغير فوق اللعبة. kind: 0 عادي، 1 تسجيل، 2 خطأ.
func (s *Shell) Toast(kind int, title, body string) {
	s.Invoke(func() {
		s.toastKind, s.toastTitle, s.toastBody = kind, title, body
		affinity := uintptr(0x11) // EXCLUDEFROMCAPTURE: الإشعار تشوفه أنت بس، وما يطلع في الكليب
		if s.Debug() {
			affinity = 0
		}
		user32.NewProc("SetWindowDisplayAffinity").Call(s.toast, affinity)
		// على الشاشة اللي فيها المستخدم حاليًا
		fg, _, _ := procGetForeground.Call()
		mon, _, _ := procMonitorFromWindow.Call(fg, 1)
		mi := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
		procGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi)))
		if sc := MonitorScale(mon) * TextScale(); sc != s.scale {
			s.scale = sc
			s.makeFonts()
		}
		w, h, gap := int32(320*s.scale), int32(68*s.scale), int32(20*s.scale)
		if body == "" {
			h = int32(46 * s.scale)
		}
		r := uintptr(int32(12 * s.scale))
		rgn, _, _ := gdi32.NewProc("CreateRoundRectRgn").Call(0, 0, uintptr(w+1), uintptr(h+1), r, r)
		user32.NewProc("SetWindowRgn").Call(s.toast, rgn, 1)
		x, y := mi.Monitor.R-w-gap, mi.Monitor.T+gap
		procSetWindowPos.Call(s.toast, ^uintptr(0), uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0x10|0x40) // NOACTIVATE | SHOWWINDOW
		user32.NewProc("InvalidateRect").Call(s.toast, 0, 1)
		ms := uintptr(2600)
		if kind == 2 { // التنبيهات والأخطاء تبقى أطول
			ms = 5000
		}
		user32.NewProc("SetTimer").Call(s.toast, 1, ms, 0)
	})
}

func (s *Shell) paintToast() {
	var ps [72]byte
	dc, _, _ := user32.NewProc("BeginPaint").Call(s.toast, uintptr(unsafe.Pointer(&ps[0])))
	defer user32.NewProc("EndPaint").Call(s.toast, uintptr(unsafe.Pointer(&ps[0])))
	var rc rect
	user32.NewProc("GetClientRect").Call(s.toast, uintptr(unsafe.Pointer(&rc)))
	fill := func(r rect, color uintptr) {
		b, _, _ := gdi32.NewProc("CreateSolidBrush").Call(color)
		user32.NewProc("FillRect").Call(dc, uintptr(unsafe.Pointer(&r)), b)
		gdi32.NewProc("DeleteObject").Call(b)
	}
	px := func(v float64) int32 { return int32(v * s.scale) }
	fill(rc, 0x14100E) // BGR
	accent := [3]uintptr{0xFFC47C, 0x5A5AFF, 0x4FB0FF}[s.toastKind]
	// العربي: الخط الملون والنص على اليمين. الإنجليزي: على اليسار.
	bar, left, right := rect{rc.R - px(4), 0, rc.R, rc.B}, px(14), rc.R-px(18)
	flags := uintptr(0x4 | 0x20 | 0x8000 | 0x800) // VCENTER | SINGLELINE | END_ELLIPSIS | NOPREFIX
	if lang.RTL() {
		flags |= 0x2 | 0x20000 // RIGHT | RTLREADING
	} else {
		bar, left, right = rect{0, 0, px(4), rc.B}, px(18), rc.R-px(14)
	}
	fill(bar, accent)
	gdi32.NewProc("SetBkMode").Call(dc, 1)
	draw := func(text string, font, color uintptr, r rect) {
		gdi32.NewProc("SelectObject").Call(dc, font)
		gdi32.NewProc("SetTextColor").Call(dc, color)
		user32.NewProc("DrawTextW").Call(dc, uintptr(w16(text)), ^uintptr(0), uintptr(unsafe.Pointer(&r)), flags)
	}
	if s.toastBody == "" {
		draw(s.toastTitle, s.fontT, 0xFFFFFF, rect{left, 0, right, rc.B})
		return
	}
	draw(s.toastTitle, s.fontT, 0xFFFFFF, rect{left, px(9), right, px(35)})
	draw(s.toastBody, s.fontB, 0xB8A89C, rect{left, px(35), right, px(59)})
}

func (s *Shell) menu() {
	rec, paused := s.Menu()
	m, _, _ := user32.NewProc("CreatePopupMenu").Call()
	defer user32.NewProc("DestroyMenu").Call(m)
	app := user32.NewProc("AppendMenuW")
	add := func(id int, text string) { app.Call(m, 0, uintptr(id), uintptr(w16(text))) }
	pick := func(c bool, a, b string) string {
		if c {
			return a
		}
		return b
	}
	add(CmdOpen, lang.T("افتح لقطة"))
	add(CmdLibrary, lang.T("المكتبة والإعدادات"))
	add(CmdFolder, lang.T("مجلد المقاطع"))
	app.Call(m, 0x800, 0, 0)
	for i, t := range s.Saves() {
		add(CmdSaveFirst+i, t)
	}
	add(CmdRecord, lang.T(pick(rec, "أوقف التسجيل", "ابدأ التسجيل")))
	add(CmdPause, lang.T(pick(paused, "كمّل الالتقاط", "إيقاف مؤقت")))
	app.Call(m, 0x800, 0, 0)
	add(CmdQuit, lang.T("إغلاق البرنامج"))
	user32.NewProc("SetMenuDefaultItem").Call(m, CmdOpen, 0)
	var p point
	user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&p)))
	user32.NewProc("SetForegroundWindow").Call(s.hwnd)
	flags := uintptr(0x100 | 0x80 | 0x2) // RETURNCMD | NONOTIFY | RIGHTBUTTON
	if lang.RTL() {
		flags |= 0x8000 // LAYOUTRTL
	}
	cmd, _, _ := user32.NewProc("TrackPopupMenu").Call(m, flags, uintptr(p.X), uintptr(p.Y), 0, s.hwnd, 0)
	procPostMessage.Call(s.hwnd, 0, 0, 0)
	if cmd != 0 {
		go s.OnCmd(int(cmd))
	}
}

func wndProc(hwnd, message, wp, lp uintptr) uintptr {
	message &= 0xFFFFFFFF
	s := theShell
	switch message {
	case wmInvoke:
		s.mu.Lock()
		q := s.queue
		s.queue = nil
		s.mu.Unlock()
		for _, fn := range q {
			fn()
		}
		return 0
	case wmHotkey:
		for name, id := range hotkeyIDs {
			if uintptr(id) == wp {
				go s.OnKey(name)
			}
		}
		return 0
	case wmTray:
		switch lp & 0xFFFF {
		case wmLButtonUp, wmLButtonDbl:
			go s.OnCmd(CmdOpen)
		case wmRButtonUp:
			s.menu()
		}
		return 0
	case wmOpenRequest:
		go s.OnCmd(CmdOpen)
		return 0
	case wmPaint:
		if hwnd == s.toast {
			s.paintToast()
			return 0
		}
	case wmTimer:
		if hwnd == s.toast {
			user32.NewProc("KillTimer").Call(hwnd, 1)
			procShowWindow.Call(hwnd, 0)
			return 0
		}
	case wmPower:
		if wp == 0x8013 && lp != 0 { // PBT_POWERSETTINGCHANGE، واللي سجلنا له واحد فقط
			data := *(**struct {
				Setting   syscall.GUID
				Len, Data uint32
			})(unsafe.Pointer(&lp))
			displayOff.Store(data.Data == 0)
		}
		return 1
	case wmEndSession:
		if wp != 0 && hwnd == s.hwnd { // الجهاز يطفي: نحفظ أي تسجيل شغال
			s.OnCmd(CmdQuit)
		}
		return 0
	}
	if s != nil && message == s.taskbarMsg && message != 0 {
		s.notify(0)
	}
	r, _, _ := procDefWindowProc.Call(hwnd, message, wp, lp)
	return r
}

// PlaySound يشغّل ملف WAV من الذاكرة.
func PlaySound(wav []byte) {
	if len(wav) == 0 {
		return
	}
	// MEMORY | NODEFAULT، والتشغيل متزامن داخل goroutine حتى تبقى الذاكرة صالحة.
	go func() {
		winmm.NewProc("PlaySoundW").Call(uintptr(unsafe.Pointer(&wav[0])), 0, 0x4|0x2)
		runtime.KeepAlive(wav)
	}()
}

// DataDir مجلد بيانات البرنامج المحلي.
func DataDir() string {
	if d := os.Getenv("LOCALAPPDATA"); d != "" {
		return d + `\Laqta`
	}
	home, _ := os.UserHomeDir()
	return home + `\AppData\Local\Laqta`
}
