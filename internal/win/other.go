//go:build !windows

package win

// نسخة بديلة لبيئة التطوير والاختبار على لينكس. لا تدخل في برنامج ويندوز.

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
)

func Background(c *exec.Cmd) {}
func Hidden(c *exec.Cmd)     {}
func Realtime(c *exec.Cmd)   {}
func Adopt(c *exec.Cmd)      {}
func Alive(pid uint32) bool  { return true }

// TestWindow يستخدمه الاختبار لتقليد النافذة الأمامية.
var TestWindow Window

func Foreground() (Window, bool) {
	if b, err := os.ReadFile(filepath.Join(DataDir(), "front.txt")); err == nil {
		return Window{PID: 7, Path: strings.TrimSpace(string(b)), Monitor: 1}, true
	}
	return TestWindow, TestWindow.Path != ""
}
func FileDescription(path string) string { return "" }
func Monitors() []Monitor {
	return []Monitor{{Index: 0, Handle: 1, Name: "DISPLAY1", W: 2560, H: 1440, Primary: true}, {Index: 1, Output: 1, Handle: 2, Name: "DISPLAY2", W: 1920, H: 1080}}
}
func GPUs() []GPU { return []GPU{{"Test GPU", 0}} }
func DiskFree(path string) int64 {
	for {
		var st syscall.Statfs_t
		if syscall.Statfs(path, &st) == nil {
			return int64(st.Bavail) * int64(st.Bsize)
		}
		path = filepath.Dir(path)
	}
}
func Recycle(path string) error {
	if _, err := os.Stat(path); err != nil {
		return errors.New("missing")
	}
	return os.Remove(path)
}
func OpenShared(p string) (*os.File, error) { return os.Open(p) }
func Reveal(string)                         {}
func OpenPath(string)                       {}
func CopyFile(string) error                 { return nil }
func PickFolder(string) (string, error)     { return "", nil }
func SetAutostart(bool, bool) error         { return nil }
func Alert(a, b string)                     {}
func FirstInstance() bool                   { return true }
func FocusUI(string) bool                   { return false }
func AllowForeground(int)                   {}
func PlaySound([]byte)                      {}
func DataDir() string                       { return os.Getenv("LAQTA_DATA") }

type Meter struct{}

func (m *Meter) Sample(pids ...int) Usage {
	return Usage{AppCPU: 0.6, AppRAM: 148 << 20, SysCPU: 21, AppGPU: 2, GPU: 38, Encoder: 9}
}

type platform struct {
	once   sync.Once
	quit   chan struct{}
	Toast_ []string
	mu     sync.Mutex
}

func (s *Shell) Prepare()            { s.quit = make(chan struct{}) }
func (s *Shell) Run()                { <-s.quit }
func (s *Shell) Invoke(fn func())    { fn() }
func (s *Shell) Quit()               { s.once.Do(func() { close(s.quit) }) }
func (s *Shell) SetTray(int, string) {}
func (s *Shell) SetHotkeys(k map[string]string) map[string]string {
	errs := map[string]string{}
	for n, v := range k {
		if v == "" {
			continue
		}
		if _, _, err := ParseHotkey(v); err != nil {
			errs[n] = err.Error()
		}
	}
	return errs
}
func (s *Shell) Toast(kind int, title, body string) {
	s.mu.Lock()
	s.Toast_ = append(s.Toast_, title+" | "+body)
	s.mu.Unlock()
}

func (m *Meter) Detail() string { return "" }

func VideosDir() string      { return "" }
func CreateShortcuts() error { return nil }

func SendWindow(string, uint32, uintptr) bool { return false }
func Locked() bool                            { return false }
func DisplayOff() bool {
	b, _ := os.ReadFile(filepath.Join(DataDir(), "screen.txt"))
	return string(b) == "off"
}
func SetTitle(string, string) {}
func UIArabic() bool          { return os.Getenv("LAQTA_EN") == "" }
func Trim(int, int64) bool    { return false }
