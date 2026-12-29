package games

import (
	"context"
	"sync"
	"time"

	"laqta/internal/config"
	"laqta/internal/win"
)

// App برنامج شافه المتتبع في الواجهة.
type App struct {
	Exe    string    `json:"exe"`
	Name   string    `json:"name"`
	IsGame bool      `json:"isGame"`
	Seen   time.Time `json:"seen"`
}

// Tracker يراقب النافذة الأمامية كل ثانية (استهلاكه شبه صفر).
type Tracker struct {
	Rules    func() map[string]config.GameRule
	OnChange func()

	mu       sync.Mutex
	front    string // اللعبة الأمامية الآن، فاضي = سطح المكتب
	gamePID  uint32 // آخر لعبة انفتحت (حتى لو طلعت منها بـ Alt+Tab)
	gameName string
	gamePath string
	screen   uintptr
	recent   map[string]App
	played   map[string]time.Duration // وقت كل لعبة خلال التسجيل
}

func (t *Tracker) Run(ctx context.Context) {
	t.mu.Lock()
	t.recent, t.played = map[string]App{}, map[string]time.Duration{}
	t.mu.Unlock()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	desc := map[string]string{}
	describe := func(p string) string {
		d, ok := desc[p]
		if !ok {
			d = win.FileDescription(p)
			desc[p] = d
		}
		return d
	}
	for {
		t.sample(describe)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (t *Tracker) sample(describe func(string) string) {
	w, ok := win.Foreground()
	name, isGame := "", false
	if ok {
		name, isGame = Identify(w, t.Rules(), describe)
	}
	t.mu.Lock()
	before, beforePID := t.front, t.gamePID
	if exe := Exe(w.Path); ok && exe != "" && exe != "laqta.exe" && exe != "explorer.exe" && !systemUI(w) && !helpers[exe] {
		a := App{Exe: exe, Name: name, IsGame: isGame, Seen: time.Now()}
		if !isGame {
			// نفس اسمها وهي لعبة، حتى تبقى مع باقي ملفات اللعبة في سطر واحد.
			n, ok := detect(w, exe, describe)
			if !ok {
				n = nameFor(w, exe, describe)
			}
			a.Name = FolderName(n)
		}
		t.recent[exe] = a
	}
	if isGame {
		t.front, t.gamePID, t.gameName, t.gamePath, t.screen = name, w.PID, name, w.Path, w.Monitor
	} else {
		t.front = ""
		if t.gamePID != 0 && !win.Alive(t.gamePID) {
			t.gamePID, t.gameName, t.gamePath, t.screen = 0, "", "", 0
		}
	}
	key := t.front
	if key == "" {
		key = Desktop
	}
	t.played[key] += time.Second
	changed := before != t.front || beforePID != t.gamePID
	t.mu.Unlock()
	if changed && t.OnChange != nil {
		t.OnChange()
	}
}

func systemUI(w win.Window) bool {
	switch Exe(w.Path) {
	case "searchhost.exe", "startmenuexperiencehost.exe", "shellexperiencehost.exe", "lockapp.exe", "textinputhost.exe", "msedgewebview2.exe",
		"shellhost.exe", "nvidia overlay.exe", "snippingtool.exe", "taskmgr.exe", "applicationframehost.exe":
		return true
	}
	return false
}

// Folder المجلد المناسب لهذه اللحظة.
func (t *Tracker) Folder() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.front != "" {
		return t.front
	}
	return Desktop
}

// Active هل فيه لعبة شغالة، حتى لو بالخلفية.
func (t *Tracker) Active() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.gamePID != 0
}

// Game اسم اللعبة الشغالة ومسار ملفها، حتى لو بالخلفية.
func (t *Tracker) Game() (name, path string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.gameName, t.gamePath
}

func (t *Tracker) Screen() uintptr {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.screen
}

func (t *Tracker) ResetPlayed() {
	t.mu.Lock()
	t.played = map[string]time.Duration{}
	t.mu.Unlock()
}

// MostPlayed اللعبة اللي أخذت أكبر وقت من التسجيل. سطح المكتب يُحسب فقط لو ما فيه لعبة واضحة.
func (t *Tracker) MostPlayed() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	best, bestD, total := Desktop, time.Duration(0), time.Duration(0)
	for n, d := range t.played {
		total += d
		if n != Desktop && d > bestD {
			best, bestD = n, d
		}
	}
	if best != Desktop && bestD*4 < total { // أقل من ربع الوقت
		return Desktop
	}
	return best
}

func (t *Tracker) Recent() []App {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]App, 0, len(t.recent))
	for _, a := range t.recent {
		out = append(out, a)
	}
	return out
}
