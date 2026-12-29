package win

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"laqta/internal/com"
	"laqta/internal/lang"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")
	version  = syscall.NewLazyDLL("version.dll")
	dxgi     = syscall.NewLazyDLL("dxgi.dll")
	psapi    = syscall.NewLazyDLL("psapi.dll")
	winmm    = syscall.NewLazyDLL("winmm.dll")
)

type rect struct{ L, T, R, B int32 }
type point struct{ X, Y int32 }

// w16 نص بصيغة ويندوز. حوّله إلى uintptr داخل نفس سطر الاستدعاء حتى يبقى حيًا في الذاكرة.
func w16(s string) unsafe.Pointer {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		p, _ = syscall.UTF16PtrFromString("")
	}
	return unsafe.Pointer(p)
}

// ---------- العمليات ----------

const (
	createNoWindow      = 0x08000000
	belowNormalPriority = 0x00004000
	aboveNormalPriority = 0x00008000
)

// Hidden يخفي نافذة الأمر، بأولوية عادية.
func Hidden(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

// Background يخفي نافذة الأمر ويعطيه أولوية منخفضة حتى ما يأثر على اللعبة.
func Background(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow | belowNormalPriority}
}

// Realtime للتسجيل نفسه: أولوية أعلى قليلًا حتى ما تضيع فريمات والمعالج مشغول.
func Realtime(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow | aboveNormalPriority}
}

var (
	jobOnce   sync.Once
	jobHandle uintptr
)

// Adopt يربط العملية بالبرنامج: لو انقفل البرنامج لأي سبب تنقفل معه.
func Adopt(c *exec.Cmd) {
	jobOnce.Do(func() {
		h, _, _ := kernel32.NewProc("CreateJobObjectW").Call(0, 0)
		if h == 0 {
			return
		}
		// JOBOBJECT_EXTENDED_LIMIT_INFORMATION، والحقل LimitFlags عند البايت 16.
		var info [144]byte
		*(*uint32)(unsafe.Pointer(&info[16])) = 0x2000 // KILL_ON_JOB_CLOSE
		r, _, _ := kernel32.NewProc("SetInformationJobObject").Call(h, 9, uintptr(unsafe.Pointer(&info[0])), uintptr(len(info)))
		if r != 0 {
			jobHandle = h
		}
	})
	if jobHandle == 0 || c.Process == nil {
		return
	}
	h, err := syscall.OpenProcess(0x0101, false, uint32(c.Process.Pid)) // SET_QUOTA | TERMINATE
	if err != nil {
		return
	}
	defer syscall.CloseHandle(h)
	kernel32.NewProc("AssignProcessToJobObject").Call(jobHandle, uintptr(h))
}

const processQueryLimited = 0x1000

func Alive(pid uint32) bool {
	h, err := syscall.OpenProcess(processQueryLimited, false, pid)
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	var code uint32
	return syscall.GetExitCodeProcess(h, &code) == nil && code == 259
}

// RootProcess أول عملية من هذي البرامج أبوها مو منها، 0 لو مو شغالة.
func RootProcess(names map[string]bool) uint32 {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0
	}
	defer syscall.CloseHandle(snap)
	parent, order := map[uint32]uint32{}, []uint32{}
	var e syscall.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = syscall.Process32First(snap, &e); err == nil; err = syscall.Process32Next(snap, &e) {
		if names[strings.ToLower(syscall.UTF16ToString(e.ExeFile[:]))] {
			parent[e.ProcessID] = e.ParentProcessID
			order = append(order, e.ProcessID)
		}
	}
	for _, id := range order {
		if _, inside := parent[parent[id]]; !inside {
			return id
		}
	}
	return 0
}

func processPath(pid uint32) string {
	h, err := syscall.OpenProcess(processQueryLimited, false, pid)
	if err != nil {
		return ""
	}
	defer syscall.CloseHandle(h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	r, _, _ := procQueryImage.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

// ---------- النافذة الأمامية ----------

var (
	procQueryImage        = kernel32.NewProc("QueryFullProcessImageNameW")
	procGetForeground     = user32.NewProc("GetForegroundWindow")
	procGetWindowPID      = user32.NewProc("GetWindowThreadProcessId")
	procGetWindowText     = user32.NewProc("GetWindowTextW")
	procGetClassName      = user32.NewProc("GetClassNameW")
	procGetWindowRect     = user32.NewProc("GetWindowRect")
	procMonitorFromWindow = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfo    = user32.NewProc("GetMonitorInfoW")
	procGetWindowLong     = user32.NewProc("GetWindowLongPtrW")
)

type monitorInfo struct {
	Size    uint32
	Monitor rect
	Work    rect
	Flags   uint32
}

func Foreground() (Window, bool) {
	hwnd, _, _ := procGetForeground.Call()
	if hwnd == 0 {
		return Window{}, false
	}
	var w Window
	procGetWindowPID.Call(hwnd, uintptr(unsafe.Pointer(&w.PID)))
	if w.PID == 0 {
		return Window{}, false
	}
	w.Path = processPath(w.PID)
	buf := make([]uint16, 256)
	n, _, _ := procGetWindowText.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), 256)
	w.Title = syscall.UTF16ToString(buf[:n])
	n, _, _ = procGetClassName.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), 256)
	w.Class = syscall.UTF16ToString(buf[:n])
	w.Monitor, _, _ = procMonitorFromWindow.Call(hwnd, 2)

	var wr rect
	mi := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
	procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr)))
	procGetMonitorInfo.Call(w.Monitor, uintptr(unsafe.Pointer(&mi)))
	style, _, _ := procGetWindowLong.Call(hwnd, ^uintptr(15)) // GWL_STYLE = -16
	covers := wr.L <= mi.Monitor.L && wr.T <= mi.Monitor.T && wr.R >= mi.Monitor.R && wr.B >= mi.Monitor.B
	w.Fullscreen = covers && style&0x00C00000 != 0x00C00000 // بدون شريط عنوان
	return w, true
}

// Locked هل الجهاز مقفل (شاشة القفل)، وقتها ما يمكن التقاط شيء أصلًا.
func Locked() bool {
	h, _, _ := user32.NewProc("OpenInputDesktop").Call(0, 0, 1)
	if h == 0 {
		return true
	}
	user32.NewProc("CloseDesktop").Call(h)
	return false
}

// FileDescription اسم البرنامج المكتوب داخل ملف exe.
func FileDescription(path string) string {
	p := w16(path)
	size, _, _ := version.NewProc("GetFileVersionInfoSizeW").Call(uintptr(p), 0)
	if size == 0 {
		return ""
	}
	buf := make([]byte, size)
	if r, _, _ := version.NewProc("GetFileVersionInfoW").Call(uintptr(p), 0, size, uintptr(unsafe.Pointer(&buf[0]))); r == 0 {
		return ""
	}
	query := func(q string) (uintptr, uint32) {
		var out uintptr
		var n uint32
		r, _, _ := version.NewProc("VerQueryValueW").Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(w16(q)),
			uintptr(unsafe.Pointer(&out)), uintptr(unsafe.Pointer(&n)))
		if r == 0 {
			return 0, 0
		}
		return out, n
	}
	langs := []string{"040904b0", "040904e4", "000004b0"}
	if t, n := query(`\VarFileInfo\Translation`); n >= 4 {
		v := *(*[2]uint16)(com.Ptr(t))
		langs = append([]string{hex4(v[0]) + hex4(v[1])}, langs...)
	}
	for _, field := range []string{"ProductName", "FileDescription"} {
		for _, l := range langs {
			if s, n := query(`\StringFileInfo\` + l + `\` + field); n > 1 {
				if v := strings.TrimSpace(com.String(s)); v != "" && !strings.Contains(v, "Operating System") {
					runtime.KeepAlive(buf)
					return v
				}
			}
		}
	}
	return ""
}

func hex4(v uint16) string {
	const d = "0123456789abcdef"
	return string([]byte{d[v>>12], d[v>>8&15], d[v>>4&15], d[v&15]})
}

// ---------- الشاشات وكروت الشاشة ----------

var iidFactory1 = com.GUID{A: 0x770aae78, B: 0xf26f, C: 0x4dba, D: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}

func eachAdapter(fn func(i int, adapter uintptr)) {
	var f uintptr
	hr, _, _ := dxgi.NewProc("CreateDXGIFactory1").Call(uintptr(unsafe.Pointer(&iidFactory1)), uintptr(unsafe.Pointer(&f)))
	if com.Failed(hr) || f == 0 {
		return
	}
	defer com.Release(&f)
	for i := 0; i < 8; i++ {
		var a uintptr
		if com.Failed(com.Call(f, 12, uintptr(i), uintptr(unsafe.Pointer(&a)))) || a == 0 {
			return
		}
		fn(i, a)
		com.Release(&a)
	}
}

// Monitors بنفس ترتيب DXGI اللي يستخدمه FFmpeg في output_idx.
func Monitors() []Monitor {
	var list []Monitor
	eachAdapter(func(ai int, a uintptr) {
		for oi := 0; oi < 16; oi++ {
			var o uintptr
			if com.Failed(com.Call(a, 7, uintptr(oi), uintptr(unsafe.Pointer(&o)))) || o == 0 {
				return
			}
			var d struct {
				Name     [32]uint16
				Rect     rect
				Attached int32
				Rotation uint32
				Monitor  uintptr
			}
			com.Call(o, 7, uintptr(unsafe.Pointer(&d)))
			com.Release(&o)
			if d.Attached == 0 {
				continue
			}
			list = append(list, Monitor{
				Index: len(list), Output: oi, Adapter: ai, Handle: d.Monitor,
				Name: strings.TrimPrefix(syscall.UTF16ToString(d.Name[:]), `\\.\`),
				W:    int(d.Rect.R - d.Rect.L), H: int(d.Rect.B - d.Rect.T),
				Primary: d.Rect.L == 0 && d.Rect.T == 0,
			})
		}
	})
	return list
}

func GPUs() []GPU {
	var list []GPU
	eachAdapter(func(_ int, a uintptr) {
		var d struct {
			Desc                  [128]uint16
			Vendor, Dev, Sub, Rev uint32
			Video, System, Shared uintptr
			LuidLow               uint32
			LuidHigh              int32
		}
		com.Call(a, 8, uintptr(unsafe.Pointer(&d)))
		if d.Vendor != 0x1414 { // تجاهل كرت مايكروسوفت الوهمي
			list = append(list, GPU{Name: syscall.UTF16ToString(d.Desc[:]), Vendor: d.Vendor})
		}
	})
	return list
}

// ---------- الملفات ----------

func DiskFree(path string) int64 {
	for {
		if _, err := os.Stat(path); err == nil {
			break
		}
		up := filepath.Dir(path)
		if up == path {
			return -1
		}
		path = up
	}
	var free uint64
	r, _, _ := kernel32.NewProc("GetDiskFreeSpaceExW").Call(uintptr(w16(path)), uintptr(unsafe.Pointer(&free)), 0, 0)
	if r == 0 {
		return -1
	}
	return int64(free)
}

// Recycle ينقل الملف إلى سلة المحذوفات (تقدر ترجّعه).
func Recycle(path string) error {
	from, err := syscall.UTF16FromString(path)
	if err != nil {
		return err
	}
	from = append(from, 0) // القائمة تنتهي بصفرين
	op := struct {
		Hwnd     uintptr
		Func     uint32
		_        uint32
		From, To uintptr
		Flags    uint16
		_        uint16
		Aborted  int32
		Mappings uintptr
		Title    uintptr
	}{Func: 3, Flags: 0x0040 | 0x0010 | 0x0004 | 0x0400} // ALLOWUNDO | NOCONFIRMATION | SILENT | NOERRORUI
	op.From = uintptr(unsafe.Pointer(&from[0]))
	r, _, _ := shell32.NewProc("SHFileOperationW").Call(uintptr(unsafe.Pointer(&op)))
	runtime.KeepAlive(from)
	if r != 0 || op.Aborted != 0 {
		return errors.New("ما قدرت أحذف الملف، يمكن مفتوح في برنامج ثاني")
	}
	return nil
}

func Reveal(path string) {
	c := exec.Command("explorer.exe")
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	c.Start()
}

func OpenPath(path string) {
	shell32.NewProc("ShellExecuteW").Call(0, uintptr(w16("open")), uintptr(w16(path)), 0, 0, 1)
}

// CopyFile يحط الملف نفسه في الحافظة، بعدها Ctrl+V في ديسكورد أو واتساب.
func CopyFile(path string) error {
	name, err := syscall.UTF16FromString(path)
	if err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	size := 20 + (len(name)+1)*2
	h, _, _ := kernel32.NewProc("GlobalAlloc").Call(0x42, uintptr(size))
	if h == 0 {
		return errors.New("الذاكرة ممتلئة")
	}
	p, _, _ := kernel32.NewProc("GlobalLock").Call(h)
	mem := unsafe.Slice((*byte)(com.Ptr(p)), size)
	mem[0] = 20 // DROPFILES.pFiles
	mem[16] = 1 // fWide
	for i, c := range name {
		mem[20+i*2], mem[21+i*2] = byte(c), byte(c>>8)
	}
	kernel32.NewProc("GlobalUnlock").Call(h)
	if r, _, _ := user32.NewProc("OpenClipboard").Call(0); r == 0 {
		kernel32.NewProc("GlobalFree").Call(h)
		return errors.New("الحافظة مشغولة، جرّب مرة ثانية")
	}
	defer user32.NewProc("CloseClipboard").Call()
	user32.NewProc("EmptyClipboard").Call()
	if r, _, _ := user32.NewProc("SetClipboardData").Call(15, h); r == 0 {
		kernel32.NewProc("GlobalFree").Call(h)
		return errors.New("ما قدرت أنسخ الملف")
	}
	return nil
}

var (
	clsidOpenDialog = com.GUID{A: 0xDC1C5A9C, B: 0xE88A, C: 0x4dde, D: [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iidOpenDialog   = com.GUID{A: 0xd57c7288, B: 0xd4ad, C: 0x4768, D: [8]byte{0xbe, 0x02, 0x9d, 0x96, 0x95, 0x32, 0xd9, 0x60}}
)

// PickFolder نافذة اختيار مجلد. ترجع نص فاضي لو المستخدم لغى.
func PickFolder(title string) (string, error) {
	type result struct {
		path string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		com.Init(com.STA)
		defer com.Uninit()
		d, err := com.Create(&clsidOpenDialog, &iidOpenDialog)
		if err != nil {
			ch <- result{"", err}
			return
		}
		defer com.Release(&d)
		com.Call(d, 9, 0x20|0x40) // PICKFOLDERS | FORCEFILESYSTEM
		com.Call(d, 17, uintptr(w16(title)))
		owner, _, _ := procGetForeground.Call()
		if com.Failed(com.Call(d, 3, owner)) {
			ch <- result{}
			return
		}
		var item, name uintptr
		if com.Failed(com.Call(d, 20, uintptr(unsafe.Pointer(&item)))) {
			ch <- result{}
			return
		}
		defer com.Release(&item)
		com.Call(item, 5, 0x80058000, uintptr(unsafe.Pointer(&name)))
		ch <- result{com.TakeString(name), nil}
	}()
	r := <-ch
	return r.path, r.err
}

// ---------- التشغيل مع ويندوز ----------

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// SetAutostart يسجّل البرنامج مع بداية ويندوز. hidden: يبدأ في الدرج بدون نافذة.
func SetAutostart(on, hidden bool) error {
	var k syscall.Handle
	kp, _ := syscall.UTF16PtrFromString(runKey)
	if err := syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, kp, 0, syscall.KEY_SET_VALUE, &k); err != nil {
		return err
	}
	defer syscall.RegCloseKey(k)
	if !on {
		advapi32.NewProc("RegDeleteValueW").Call(uintptr(k), uintptr(w16("Laqta")))
		return nil
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	mode := "--window"
	if hidden {
		mode = "--tray"
	}
	val, err := syscall.UTF16FromString(`"` + self + `" ` + mode)
	if err != nil {
		return err
	}
	r, _, _ := advapi32.NewProc("RegSetValueExW").Call(uintptr(k), uintptr(w16("Laqta")), 0, 1,
		uintptr(unsafe.Pointer(&val[0])), uintptr(len(val)*2))
	if r != 0 {
		return syscall.Errno(r)
	}
	return nil
}

// RegString يقرأ قيمة نصية من الريجستري (view: 0x0200 = 32bit).
func RegString(root syscall.Handle, key, name string, view uint32) string {
	var k syscall.Handle
	kp, _ := syscall.UTF16PtrFromString(key)
	np, _ := syscall.UTF16PtrFromString(name)
	if syscall.RegOpenKeyEx(root, kp, 0, syscall.KEY_QUERY_VALUE|view, &k) != nil {
		return ""
	}
	defer syscall.RegCloseKey(k)
	buf := make([]uint16, 1024)
	n := uint32(len(buf) * 2)
	var typ uint32
	if syscall.RegQueryValueEx(k, np, nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &n) != nil {
		return ""
	}
	return syscall.UTF16ToString(buf[:n/2])
}

// TextScale تكبير النص من إعدادات تسهيلات الاستخدام (1 = عادي).
func TextScale() float64 {
	var k syscall.Handle
	kp, _ := syscall.UTF16PtrFromString(`Software\Microsoft\Accessibility`)
	np, _ := syscall.UTF16PtrFromString("TextScaleFactor")
	if syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, kp, 0, syscall.KEY_QUERY_VALUE, &k) != nil {
		return 1
	}
	defer syscall.RegCloseKey(k)
	var v, typ uint32
	n := uint32(4)
	if syscall.RegQueryValueEx(k, np, nil, &typ, (*byte)(unsafe.Pointer(&v)), &n) != nil || v < 100 || v > 225 {
		return 1
	}
	return float64(v) / 100
}

// Alert رسالة خطأ بسيطة.
func Alert(title, text string) {
	flags := uintptr(0x40)
	if lang.RTL() {
		flags |= 0x80000 | 0x100000 // RIGHT | RTLREADING
	}
	user32.NewProc("MessageBoxW").Call(0, uintptr(w16(text)), uintptr(w16(title)), flags)
}

// OpenShared يفتح الملف للقراءة ويسمح بحذفه أو تغيير اسمه وهو مفتوح (مهم أثناء عرض الكليب).
func OpenShared(path string) (*os.File, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|4,
		nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

// ---------- مجلدات ويندوز والاختصارات ----------

var (
	folderDesktop  = com.GUID{A: 0xB4BFCC3A, B: 0xDB2C, C: 0x424C, D: [8]byte{0xB0, 0x29, 0x7F, 0xE9, 0x9A, 0x87, 0xC6, 0x41}}
	folderPrograms = com.GUID{A: 0xA77F5D77, B: 0x2E2B, C: 0x44C3, D: [8]byte{0xA6, 0xA2, 0xAB, 0xA6, 0x01, 0x05, 0x4A, 0x51}}
	folderVideos   = com.GUID{A: 0x18989B1D, B: 0x99B5, C: 0x455B, D: [8]byte{0x84, 0x1C, 0xAB, 0x7C, 0x74, 0xE4, 0xDD, 0xFC}}
	clsidShellLink = com.GUID{A: 0x00021401, D: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidShellLink   = com.GUID{A: 0x000214F9, D: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidPersistFile = com.GUID{A: 0x0000010B, D: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
)

// knownFolder المسار الفعلي للمجلد حتى لو كان منقول إلى OneDrive.
func knownFolder(id *com.GUID) string {
	var p uintptr
	shell32.NewProc("SHGetKnownFolderPath").Call(uintptr(unsafe.Pointer(id)), 0, 0, uintptr(unsafe.Pointer(&p)))
	return com.TakeString(p)
}

func VideosDir() string { return knownFolder(&folderVideos) }

// CreateShortcuts يحط اختصار على سطح المكتب وفي قائمة ابدأ.
func CreateShortcuts() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	ch := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		com.Init(com.STA)
		defer com.Uninit()
		link, err := com.Create(&clsidShellLink, &iidShellLink)
		if err != nil {
			ch <- err
			return
		}
		defer com.Release(&link)
		com.Call(link, 20, uintptr(w16(self)))
		com.Call(link, 9, uintptr(w16(filepath.Dir(self))))
		com.Call(link, 7, uintptr(w16(lang.T("لقطة: ريبلاي وتسجيل شاشة"))))
		file := com.Query(link, &iidPersistFile)
		if file == 0 {
			ch <- errors.New("IPersistFile")
			return
		}
		defer com.Release(&file)
		for _, id := range []*com.GUID{&folderDesktop, &folderPrograms} {
			if dir := knownFolder(id); dir != "" {
				if hr := com.Call(file, 6, uintptr(w16(filepath.Join(dir, "Laqta.lnk"))), 1); com.Failed(hr) {
					ch <- com.Err("Save", hr)
					return
				}
			}
		}
		ch <- nil
	}()
	return <-ch
}
