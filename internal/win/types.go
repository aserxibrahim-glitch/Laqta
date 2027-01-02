// Package win كل التعامل المباشر مع نظام ويندوز: النوافذ، الاختصارات، الأيقونة، الشاشات، والقياسات.
package win

import "fmt"

// Window معلومات النافذة الأمامية.
type Window struct {
	PID        uint32
	Path       string // مسار ملف exe
	Title      string
	Class      string
	Fullscreen bool
	Monitor    uintptr
}

// Monitor شاشة متصلة بالجهاز.
type Monitor struct {
	Index   int     `json:"index"` // ترتيبها في القائمة
	Output  int     `json:"-"`     // رقمها داخل كرت الشاشة (output_idx)
	Adapter int     `json:"-"`     // رقم كرت الشاشة
	Handle  uintptr `json:"-"`     // HMONITOR
	Name    string  `json:"name"`
	W       int     `json:"w"`
	H       int     `json:"h"`
	Primary bool    `json:"primary"`
}

// GPU كرت شاشة.
type GPU struct {
	Name   string `json:"name"`
	Vendor uint32 `json:"-"`
}

const (
	VendorNVIDIA = 0x10DE
	VendorAMD    = 0x1002
	VendorIntel  = 0x8086
)

// Usage استهلاك البرنامج والجهاز.
type Usage struct {
	AppCPU  float64 `json:"appCpu"` // نسبة من كامل المعالج
	AppRAM  int64   `json:"appRam"` // بايت
	Split   string  `json:"-"`      // تفصيل كل عملية، للسجل فقط
	SysCPU  float64 `json:"sysCpu"`
	AppGPU  float64 `json:"appGpu"`  // حمل البرنامج على محرك الرسم، -1 = غير متاح
	Encoder float64 `json:"encoder"` // حمل البرنامج على مرمّز الفيديو، -1 = غير متاح
	GPU     float64 `json:"gpu"`     // حمل محرك الرسم من كل البرامج، -1 = غير متاح
}

// رسائل بين المحرك ونافذة الشريط الجانبي.
const (
	MsgPanelToggle = 0x800A
	MsgPanelClose  = 0x800B

	PanelReturnToGame = 1 // معامل الإغلاق: رجّع التركيز للعبة
	PanelHandToMain   = 2 // سلّم التركيز لنافذة المكتبة
)

// حالات أيقونة شريط المهام.
const (
	TrayIdle = iota
	TrayRecording
	TrayPaused
)

// أوامر قائمة الأيقونة.
const (
	CmdOpen = iota + 1
	CmdRecord
	CmdPause
	CmdFolder
	CmdLibrary
	CmdQuit

	CmdSaveFirst = 100 // + ترتيب الريبلاي
)

// Shell دورة رسائل ويندوز: اختصارات + أيقونة + إشعارات فوق اللعبة.
type Shell struct {
	OnKey func(name string) // ضغط اختصار
	OnCmd func(cmd int)     // أمر من قائمة الأيقونة
	Menu  func() (recording, paused bool)
	Saves func() []string // سطور الحفظ في القائمة، واحد لكل ريبلاي
	Debug func() bool     // يخلي الإشعار يظهر في التصوير أثناء الاختبار

	platform
}

// كود وسيط (IDs) للاختصارات.
var hotkeyIDs = map[string]int{"save": 1, "record": 2, "pause": 3, "bookmark": 4, "open": 5, "mic": 6}

// MaxReplays أكثر من كذا ما يبقى له أزرار في الكيبورد أصلًا.
const MaxReplays = 50

func init() {
	for i := 2; i <= MaxReplays; i++ {
		hotkeyIDs[fmt.Sprint("save", i)] = 100 + i
	}
}
