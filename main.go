// لقطة: ريبلاي فوري وتسجيل شاشة خفيف، ومكتبة مقاطع مرتبة حسب اللعبة.
//
//	Laqta.exe           يشغّل البرنامج ويفتح الشريط الجانبي
//	Laqta.exe --tray    يشتغل بالخلفية فقط (مع بداية ويندوز)
//	Laqta.exe --window   مثله لكن يفتح النافذة الكبيرة
//	Laqta.exe --ui URL       نافذة المكتبة والإعدادات (يستخدمها البرنامج نفسه)
//	Laqta.exe --panel URL .. الشريط الجانبي (يستخدمه البرنامج نفسه)
package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sync"

	"laqta/internal/app"
	"laqta/internal/config"
	"laqta/internal/lang"
	"laqta/internal/server"
	"laqta/internal/webview"
	"laqta/internal/win"
)

func main() {
	data := config.DataDir(win.DataDir())
	lang.Set(config.Language(filepath.Join(data, "config.json")))
	if len(os.Args) == 3 && os.Args[1] == "--ui" {
		if err := webview.Open(os.Args[2], data); err != nil {
			win.Alert(lang.T("لقطة"), lang.T("ما قدرت أفتح الواجهة: ")+lang.T(err.Error()))
		}
		return
	}
	if len(os.Args) == 4 && os.Args[1] == "--panel" {
		if err := webview.OpenPanel(os.Args[2], data, os.Args[3] == "debug"); err != nil {
			win.Alert(lang.T("لقطة"), lang.T("ما قدرت أفتح الشريط الجانبي: ")+lang.T(err.Error()))
		}
		return
	}
	if !win.FirstInstance() {
		return
	}
	os.MkdirAll(data, 0o755)
	openLog(filepath.Join(data, "laqta.log"))
	log.Printf("Laqta %s starting", app.Version)

	a := app.New(data)
	srv, err := server.Start(a)
	if err != nil {
		win.Alert(lang.T("لقطة"), lang.T("ما قدر البرنامج يشتغل: ")+lang.T(err.Error()))
		return
	}
	a.Windows = &windows{app: a, main: srv.URL(), panel: srv.PanelURL()}
	a.Start()
	if os.Getenv("LAQTA_FAKE") != "" {
		fmt.Println(srv.URL())
	}
	mode := ""
	if len(os.Args) > 1 {
		mode = os.Args[1]
	}
	switch mode {
	case "--tray":
	case "--window":
		go a.OpenMain("lib")
	default:
		go a.TogglePanel()
	}
	a.Shell.Run()
	log.Printf("bye")
}

// windows يدير نافذتي الواجهة. كل وحدة عملية منفصلة تنقفل بالكامل لما ما تحتاجها.
type windows struct {
	mu          sync.Mutex
	app         *app.App
	main, panel string // عناوين الصفحات
}

func (w *windows) TogglePanel() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if win.SendWindow(webview.PanelClass, win.MsgPanelToggle, 0) {
		return
	}
	mode := "normal"
	if w.app.Debug() {
		mode = "debug"
	}
	w.start("--panel", w.panel, mode)
}

func (w *windows) ClosePanel(focus uintptr) {
	win.SendWindow(webview.PanelClass, win.MsgPanelClose, focus)
}

func (w *windows) Retitle() {
	win.SetTitle(webview.Class, lang.T("لقطة"))
	win.SetTitle(webview.PanelClass, lang.T("لقطة"))
}

func (w *windows) ShowMain() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !win.FocusUI(webview.Class) {
		w.start("--ui", w.main)
	}
}

func (w *windows) start(args ...string) {
	self, err := os.Executable()
	if err != nil {
		return
	}
	c := exec.Command(self, args...)
	if err := c.Start(); err != nil {
		log.Printf("window: %v", err)
		return
	}
	win.AllowForeground(c.Process.Pid)
	win.Adopt(c)
	go c.Wait()
}

func openLog(path string) {
	if st, err := os.Stat(path); err == nil && st.Size() > 1<<20 {
		os.Rename(path, path+".old")
	}
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		log.SetOutput(f)
	}
}
