// Package app يربط كل الأجزاء: المحرك، المكتبة، كشف الألعاب، الاختصارات، والواجهة.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"laqta/internal/capture"
	"laqta/internal/config"
	"laqta/internal/events"
	"laqta/internal/ffmpeg"
	"laqta/internal/games"
	"laqta/internal/lang"
	"laqta/internal/library"
	"laqta/internal/win"
)

const Version = "1.5.1"

// Download حالة تحميل محرك الفيديو.
type Download struct {
	Active bool   `json:"active"`
	Done   int64  `json:"done"`
	Total  int64  `json:"total"`
	Error  string `json:"error"`
}

// State كل اللي تحتاجه الواجهة في رسالة واحدة.
type State struct {
	Engine     capture.Status    `json:"engine"`
	Folder     string            `json:"folder"`
	GameActive bool              `json:"gameActive"`
	Usage      win.Usage         `json:"usage"`
	Jobs       []library.Job     `json:"jobs"`
	Download   Download          `json:"download"`
	KeyErrors  map[string]string `json:"keyErrors"`
	LibRev     int               `json:"libRev"`
	DiskFree   int64             `json:"diskFree"`
	Saving     bool              `json:"saving"`
	Notice     *Notice           `json:"notice,omitempty"`
	Nav        *Nav              `json:"nav,omitempty"`
	Mic        bool              `json:"mic"` // يتغير بالاختصار والواجهة مفتوحة
}

// Nav طلب من الشريط الجانبي: افتح صفحة معيّنة في النافذة الكبيرة.
type Nav struct {
	Seq int    `json:"seq"`
	To  string `json:"to"` // lib | settings | clip:<id>
	at  time.Time
}

// Notice آخر إشعار، تعرضه الواجهة أيضًا.
type Notice struct {
	Seq   int    `json:"seq"`
	Kind  int    `json:"kind"`
	Title string `json:"title"`
	Body  string `json:"body"`
	Clip  string `json:"clip,omitempty"`
}

type App struct {
	Cfg     *config.Store
	Engine  *capture.Engine
	Lib     *library.Library
	Tracker *games.Tracker
	Shell   *win.Shell
	Data    string
	Windows interface {
		TogglePanel()
		ClosePanel(focus uintptr)
		ShowMain()
		Retitle()
	}

	meter win.Meter

	mu         sync.Mutex
	tools      ffmpeg.Tools
	dl         Download
	keyErrs    map[string]string
	libRev     int
	saving     int
	lastSave   map[string]time.Time // لكل اختصار ريبلاي
	recMu      sync.Mutex           // بدء وإيقاف التسجيل واحد واحد
	lastRec    time.Time
	bookmarks  []time.Time
	notice     *Notice
	nav        Nav
	usage      win.Usage
	subs       map[chan struct{}]bool
	closing    bool
	cut        chan struct{} // ينقفل مع البرنامج، فينحفظ أي ريبلاي ينتظر
	suspended  bool
	storageMu  sync.Mutex
	ctx        context.Context
	stop       context.CancelFunc
	ding, buzz []byte
}

func New(data string) *App {
	a := &App{Data: data, subs: map[chan struct{}]bool{}, keyErrs: map[string]string{}, lastSave: map[string]time.Time{}, cut: make(chan struct{}), ding: makeDing(), buzz: makeBuzz()}
	a.ctx, a.stop = context.WithCancel(context.Background())
	a.Cfg = config.Open(filepath.Join(data, "config.json"))
	lang.Set(a.Cfg.Get().Language)
	a.tools = ffmpeg.Find(a.binDir())
	a.Lib = library.New(func() string { return a.Cfg.Get().ClipsDir }, a.Tools, filepath.Join(data, "cache"))
	a.Lib.OnChange = a.libChanged
	a.Lib.OnJobs = a.changed
	a.Tracker = &games.Tracker{Rules: func() map[string]config.GameRule { return a.Cfg.Get().Games }}
	a.Tracker.OnChange = func() { a.Engine.Poke(); a.changed() }
	a.Engine = &capture.Engine{
		Config: a.Cfg.Get, Tools: a.Tools, BufDir: filepath.Join(data, "buffer"),
		GameActive: a.Tracker.Active, GameScreen: a.Tracker.Screen,
		Force: func() string { return a.debugLine(1) },
		OnLowDisk: func() {
			if a.Engine.Status().Recording {
				a.toast(2, "المساحة خلصت", "وقفت التسجيل وحفظت اللي انسجل", "")
				go a.stopRecording()
			}
		},
	}
	a.Shell = &win.Shell{OnKey: a.onKey, OnCmd: a.onCmd, Debug: a.debug, Menu: func() (bool, bool) {
		s := a.Engine.Status()
		return s.Recording, s.Paused
	}, Saves: func() (out []string) {
		for _, r := range a.Cfg.Get().Replays {
			out = append(out, lang.T("احفظ ")+describe(r))
		}
		return
	}}
	a.Shell.Prepare()
	return a
}

func (a *App) binDir() string { return filepath.Join(a.Data, "bin") }

func (a *App) Tools() ffmpeg.Tools {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.tools
}

// Start يشغّل كل شيء بالخلفية (قبل Shell.Run).
func (a *App) Start() {
	go a.Tracker.Run(a.ctx)
	a.recover()
	a.Engine.Start()
	go func() { a.applyHotkeys(a.Cfg.Get().Hotkeys) }()
	go a.trayLoop()
	go a.memoryLoop()
	go a.checkStorage()
	go (&events.Watcher{Data: a.Data, Game: a.Tracker.Game, OnMoment: a.onMoment,
		Options: func() events.Options {
			c := a.Cfg.Get()
			return events.Options{On: c.AutoClip, Kills: c.AutoClipKills, Deaths: c.AutoClipDeaths}
		},
		OnSetup: func(game string) {
			a.toast(1, "الحفظ التلقائي جاهز", fmt.Sprintf(lang.T("أعد تشغيل %s مرة وحدة حتى يبدأ"), game), "")
		},
	}).Run(a.ctx)
	if c := a.Cfg.Get(); c.Autostart { // يصحّح المسار لو انتقل البرنامج لمجلد ثاني
		if err := win.SetAutostart(true, c.StartHidden); err != nil {
			log.Printf("autostart: %v", err)
		}
	}
}

// ---------- الأوامر ----------

func (a *App) onKey(name string) {
	switch name {
	case config.KeyRecord:
		a.ToggleRecording()
	case config.KeyPause:
		a.TogglePause()
	case config.KeyBookmark:
		a.Bookmark()
	case config.KeyOpen:
		a.TogglePanel()
	case config.KeyMic:
		a.ToggleMic()
	default:
		a.SaveReplay(name, 0)
	}
}

// TogglePanel يطلع الشريط الجانبي أو يخفيه. قبل التجهيز الأول نفتح النافذة الكبيرة.
func (a *App) TogglePanel() {
	if !a.Tools().OK() {
		a.OpenMain("")
		return
	}
	a.Windows.TogglePanel()
}

// OpenMain يفتح النافذة الكبيرة على صفحة معيّنة.
func (a *App) OpenMain(to string) {
	a.mu.Lock()
	a.nav = Nav{a.nav.Seq + 1, to, time.Now()}
	a.mu.Unlock()
	a.changed()
	a.Windows.ShowMain()
	a.Windows.ClosePanel(win.PanelHandToMain)
}

func (a *App) onCmd(cmd int) {
	switch cmd {
	case win.CmdOpen:
		a.TogglePanel()
	case win.CmdLibrary:
		a.OpenMain("lib")
	case win.CmdRecord:
		a.ToggleRecording()
	case win.CmdPause:
		a.TogglePause()
	case win.CmdFolder:
		dir := a.Cfg.Get().ClipsDir
		os.MkdirAll(dir, 0o755)
		win.OpenPath(dir)
	case win.CmdQuit:
		a.Quit()
	default:
		if list := a.Cfg.Get().Replays; cmd >= win.CmdSaveFirst && cmd-win.CmdSaveFirst < len(list) {
			a.SaveReplay(list[cmd-win.CmdSaveFirst].ID, 0)
		}
	}
}

// describe وصف الريبلاي في الإشعار وقائمة الأيقونة.
func describe(r config.Replay) string {
	t := lang.T("من آخر علامة")
	if r.Seconds > 0 {
		t = fmt.Sprintf(lang.T("آخر %s"), human(float64(r.Seconds)))
	}
	if r.After > 0 {
		t += fmt.Sprintf(lang.T(" و %d بعدها"), r.After)
	}
	return t
}

// SaveReplay يحفظ بإعدادات اختصار ريبلاي معيّن (فاضي = الأول)، أو بمدة محددة لو seconds أكبر من صفر.
func (a *App) SaveReplay(slot string, seconds int) (string, error) {
	list := a.Cfg.Get().Replays
	r := list[0]
	for _, x := range list {
		if x.ID == slot {
			r = x
		}
	}
	if seconds > 0 {
		r = config.Replay{ID: r.ID, Seconds: seconds}
	}
	a.mu.Lock()
	if time.Since(a.lastSave[r.ID]) < 700*time.Millisecond+time.Duration(r.After)*time.Second { // ضغطة مزدوجة بالغلط، أو لسا ينتظر التكملة
		a.mu.Unlock()
		return "", errors.New("جاري الحفظ")
	}
	a.lastSave[r.ID] = time.Now()
	a.mu.Unlock()
	return a.save(r, "انحفظ الكليب")
}

// sinceMark المدة من آخر علامة مع 3 ثواني قبلها. لو ما فيه علامة داخل المحفوظ يرجع صفر.
func (a *App) sinceMark(limit int) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	var last time.Time
	for _, b := range a.bookmarks {
		if b.After(last) {
			last = b
		}
	}
	if n := int(time.Since(last).Seconds()) + 4; !last.IsZero() && n <= limit {
		return n
	}
	return 0
}

func (a *App) save(r config.Replay, title string) (string, error) {
	limit := a.Cfg.Get().ReplaySeconds
	if r.Seconds == 0 {
		r.Seconds = a.sinceMark(limit)
	}
	if r.Seconds <= 0 || r.Seconds > limit {
		r.Seconds = limit
	}
	folder, at := a.Tracker.Folder(), time.Now()
	a.setSaving(1)
	defer a.setSaving(-1)
	head := "جاري حفظ الكليب"
	if r.After > 0 {
		head = "كمّل لعبك، ينحفظ لحاله"
	}
	a.toast(kindProgress, head, describe(r)+" · "+Label(folder), "")
	clip, err := a.Engine.Replay(time.Duration(r.Seconds)*time.Second, time.Duration(r.After)*time.Second, a.cut)
	if err != nil {
		a.failed("ما انحفظ الكليب", err)
		return "", err
	}
	defer clip.Release()
	return a.write(clip, folder, library.KindReplay, at, title, r.Copy)
}

// onMoment اللعبة قالت إن فيه لحظة مهمة: نحفظها لحالنا وعليها علامة.
func (a *App) onMoment(m events.Moment) {
	c := a.Cfg.Get()
	if !c.ReplayEnabled || a.Engine.Status().State != capture.StateRunning {
		log.Printf("moment ignored, replay is not running: %+v", m)
		return
	}
	a.mu.Lock()
	a.bookmarks = append(a.bookmarks, m.At)
	a.mu.Unlock()
	title := "انحفظ لحاله: لحظة موتك"
	if m.Kills > 0 {
		title = fmt.Sprintf(lang.T("انحفظ لحاله: %d قتلات ورا بعض"), m.Kills)
		if m.Kills == 1 {
			title = "انحفظ لحاله: قتلة"
		} else if m.Kills == 2 {
			title = "انحفظ لحاله: قتلتين ورا بعض"
		}
	}
	log.Printf("moment: %+v", m)
	// لو التتابع أطول من المدة المختارة نمدد المقطع حتى يبان من أوله.
	need := int((time.Since(m.At) + m.Span).Seconds()) + 8
	a.save(config.Replay{Seconds: max(c.AutoClipSeconds, need)}, title)
}

// ToggleMic يكتم المايك أو يفتحه فورًا، بدون ما ينقطع الالتقاط.
func (a *App) ToggleMic() {
	_, now, err := a.Cfg.Update(func(c *config.Config) { c.Mic = !c.Mic })
	if err != nil {
		return
	}
	a.Engine.Poke()
	if now.Mic {
		a.toast(0, "المايك شغال", "صوتك ينسجل", "")
	} else {
		a.toast(1, "المايك مكتوم", "صوتك ما ينسجل", "")
	}
}

func (a *App) write(clip *capture.Clip, folder, kind string, at time.Time, title string, copyIt bool) (string, error) {
	id, err := a.store(clip, folder, kind, at, title, copyIt)
	if err != nil {
		a.failed("ما انحفظ الكليب", err)
	}
	return id, err
}

var errNoRoom = errors.New("المساحة ما تكفي لحفظ المقطع")

// room هل القرص يكفي المقطع، حتى ما نعبّيه ونفشل في النص.
func (a *App) room(clip *capture.Clip) bool {
	free := win.DiskFree(a.Cfg.Get().ClipsDir)
	return free < 0 || free > clip.Bytes()+64<<20
}

// store يحفظ المقطع ويضيفه للمكتبة. الفشل يرجع بدون إشعار.
func (a *App) store(clip *capture.Clip, folder, kind string, at time.Time, title string, copyIt bool) (string, error) {
	if !a.room(clip) {
		return "", errNoRoom
	}
	a.setSaving(1)
	defer a.setSaving(-1)
	var marks []float64
	a.mu.Lock()
	for _, b := range a.bookmarks {
		if off, ok := clip.Offset(b); ok {
			marks = append(marks, off)
		}
	}
	a.mu.Unlock()
	began := time.Now()
	var names []string
	parts, err := clip.Write(context.Background(), a.Tools(), func(int) string {
		names = append(names, a.Lib.NewPath(folder, at))
		return names[len(names)-1]
	})
	for _, n := range names {
		library.Free(n)
	}
	if err != nil && kind == library.KindRecording { // بنعيده كامل، فما نخلي نص منه في المكتبة
		for _, p := range parts {
			os.Remove(p.Path)
		}
		parts = nil
	}
	id := ""
	var dur float64
	for i, p := range parts {
		m := marks
		if i > 0 {
			m = nil
		}
		if c, e := a.Lib.AddKnown(p.Path, kind, m, at, p.Info); c.ID != "" {
			if e != nil { // الفيديو نفسه انحفظ
				log.Printf("library index: %v", e)
			}
			dur += c.Info.Duration
			if id == "" {
				id = c.ID
			}
		} else if err == nil {
			err = e
		}
	}
	if err != nil {
		log.Printf("save failed: %v", err)
		return id, err
	}
	log.Printf("saved %s of %s in %v (%v since the shortcut)", human(dur), kind, time.Since(began).Round(time.Millisecond), time.Since(at).Round(time.Millisecond))
	a.libChanged() // يطلع في المكتبة أول شيء
	go a.Lib.Thumb(a.ctx, id)
	body := fmt.Sprintf("%s · %s", Label(folder), human(dur))
	if copyIt && len(parts) > 0 {
		if e := win.CopyFile(parts[0].Path); e == nil {
			body += " · " + lang.T("بالحافظة، الصقه بـ Ctrl+V")
		} else {
			log.Printf("copy after save: %v", e)
		}
	}
	a.toast(0, title, body, id)
	if a.Cfg.Get().Sound {
		win.PlaySound(a.ding)
	}
	if n := a.Lib.Enforce(int64(a.Cfg.Get().StorageLimitGB) << 30); n > 0 {
		log.Printf("storage limit: removed %d old clips", n)
		a.libChanged()
	}
	return id, nil
}

// failed إشعار واضح وصوت مختلف، حتى تعرف إن المقطع ما انحفظ وأنت داخل اللعبة.
func (a *App) failed(title string, err error) {
	log.Printf("%s: %v", title, err)
	a.toast(2, title, err.Error(), "")
	if a.Cfg.Get().Sound {
		win.PlaySound(a.buzz)
	}
}

// Label اسم المجلد كما يظهر للمستخدم.
func Label(folder string) string {
	if folder == games.Desktop {
		return lang.T("سطح المكتب")
	}
	return folder
}

func human(sec float64) string {
	s := int(sec + 0.5)
	switch {
	case s < 60:
		return fmt.Sprintf(lang.T("%d ثانية"), s)
	case s < 3600:
		return fmt.Sprintf(lang.T("%d:%02d دقيقة"), s/60, s%60)
	}
	return fmt.Sprintf(lang.T("%d:%02d:%02d ساعة"), s/3600, s/60%60, s%60)
}

func (a *App) recFile() string { return filepath.Join(a.Data, "recording.json") }

func (a *App) ToggleRecording() error {
	a.mu.Lock()
	again := time.Since(a.lastRec) < 700*time.Millisecond // ضغطة مزدوجة بالغلط
	a.lastRec = time.Now()
	a.mu.Unlock()
	if again || !a.recMu.TryLock() { // أو الإيقاف لسا شغال
		return nil
	}
	recording := a.Engine.Status().Recording
	if !recording {
		defer a.recMu.Unlock()
	} else {
		a.recMu.Unlock()
		_, err := a.stopRecording()
		return err
	}
	from, err := a.Engine.StartRecording()
	if err != nil {
		a.toast(2, "ما بدأ التسجيل", err.Error(), "")
		return err
	}
	a.Tracker.ResetPlayed()
	config.WriteJSON(a.recFile(), recMark{From: from})
	key := a.Cfg.Get().Hotkeys[config.KeyRecord]
	body := ""
	if key != "" {
		body = lang.T("للإيقاف: ") + ltr(key)
	}
	a.toast(1, "بدأ التسجيل", body, "")
	return nil
}

func ltr(s string) string { return "\u2066" + s + "\u2069" }

func (a *App) TogglePause() {
	p := !a.Engine.Status().Paused
	a.Engine.SetPaused(p)
	if p {
		a.toast(2, "الالتقاط موقف", "ما ينسجل شيء لين تكمّله", "")
	} else {
		a.toast(0, "رجع الالتقاط", "", "")
	}
}

// Bookmark علامة على لحظة مهمة، تطلع على شريط الوقت في الكليب.
func (a *App) Bookmark() error {
	if a.Engine.Status().State != capture.StateRunning {
		a.toast(2, "ما فيه التقاط شغال", "", "")
		return errors.New("ما فيه التقاط شغال")
	}
	a.mu.Lock()
	a.bookmarks = append(a.bookmarks, time.Now())
	if len(a.bookmarks) > 500 {
		a.bookmarks = a.bookmarks[1:]
	}
	a.mu.Unlock()
	a.toast(0, "انحطت علامة", "", "")
	return nil
}

func (a *App) DownloadTools() {
	a.mu.Lock()
	if a.dl.Active || a.tools.OK() {
		a.mu.Unlock()
		return
	}
	a.dl = Download{Active: true}
	a.mu.Unlock()
	a.changed()
	go func() {
		err := ffmpeg.Download(a.ctx, a.binDir(), func(d, t int64) {
			a.mu.Lock()
			a.dl.Done, a.dl.Total = d, t
			a.mu.Unlock()
			a.changed()
		})
		a.mu.Lock()
		a.dl.Active = false
		if err != nil {
			a.dl.Error = lang.T("ما اكتمل التحميل: ") + lang.T(err.Error())
		} else {
			a.tools = ffmpeg.Find(a.binDir())
		}
		a.mu.Unlock()
		a.Engine.Poke()
		a.changed()
		a.libChanged()
	}()
}

// ---------- الإعدادات ----------

func (a *App) UpdateConfig(raw []byte) (config.Config, error) {
	var bad error
	old, now, err := a.Cfg.Update(func(c *config.Config) {
		next := c.Clone()
		if bad = json.Unmarshal(raw, &next); bad == nil {
			*c = next
		}
	})
	if bad != nil {
		return old, bad
	}
	if err != nil {
		return old, err
	}
	if old.Autostart != now.Autostart || old.StartHidden != now.StartHidden {
		if err := win.SetAutostart(now.Autostart, now.StartHidden); err != nil {
			a.Cfg.Update(func(c *config.Config) { c.Autostart, c.StartHidden = old.Autostart, old.StartHidden })
			return a.Cfg.Get(), errors.New("ما قدرت أغيّر التشغيل التلقائي")
		}
	}
	if fmt.Sprint(old.Hotkeys) != fmt.Sprint(now.Hotkeys) {
		a.applyHotkeys(now.Hotkeys)
	}
	if old.Language != now.Language {
		lang.Set(now.Language)
		a.Windows.Retitle()
	}
	if old.ClipsDir != now.ClipsDir || old.StorageLimitGB != now.StorageLimitGB {
		a.libChanged()
	}
	a.Engine.Poke()
	a.changed()
	return now, nil
}

func (a *App) applyHotkeys(keys map[string]string) {
	errs := a.Shell.SetHotkeys(keys)
	a.mu.Lock()
	a.keyErrs = errs
	a.mu.Unlock()
	a.changed()
}

// SuspendHotkeys يوقف الاختصارات مؤقتًا وأنت تختار اختصار جديد.
func (a *App) SuspendHotkeys(on bool) {
	a.mu.Lock()
	was := a.suspended
	a.suspended = on
	a.mu.Unlock()
	if on == was {
		return
	}
	if on {
		a.Shell.SetHotkeys(nil)
	} else {
		a.applyHotkeys(a.Cfg.Get().Hotkeys)
	}
}

// ---------- الحالة والبث للواجهة ----------

func (a *App) Subscribe() (chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	a.mu.Lock()
	first := len(a.subs) == 0
	a.subs[ch] = true
	a.mu.Unlock()
	if first {
		go a.usageLoop()
	}
	return ch, func() {
		a.mu.Lock()
		delete(a.subs, ch)
		last := len(a.subs) == 0
		a.mu.Unlock()
		if last {
			a.SuspendHotkeys(false) // لو انقفلت الواجهة وسط اختيار اختصار
		}
	}
}

// usageLoop يقيس الاستهلاك فقط والواجهة مفتوحة.
func (a *App) usageLoop() {
	for {
		a.mu.Lock()
		open := len(a.subs) > 0
		a.mu.Unlock()
		if !open || a.ctx.Err() != nil {
			return
		}
		u := a.meter.Sample(a.Engine.PID())
		if a.debug() {
			log.Printf("usage: state=%s app3d=%.1f enc=%.1f cpu=%.2f%% ram=%dMB %s gpu=[%s]", a.Engine.Status().State, u.AppGPU, u.Encoder, u.AppCPU, u.AppRAM>>20, u.Split, a.meter.Detail())
		}
		a.mu.Lock()
		a.usage = u
		a.mu.Unlock()
		time.Sleep(2 * time.Second)
	}
}

// debug وضع التشخيص: ملف debug.txt في مجلد البيانات، سطره الأول كلمة on.
// يكتب الاستهلاك بالتفصيل في السجل، ويخلي الإشعار يظهر في التصوير.
// Debug هل وضع التشخيص شغال.
func (a *App) Debug() bool { return a.debug() }

func (a *App) debug() bool { return a.debugLine(0) == "on" }

// debugLine السطر الثاني اختياري: معرّف طريقة التقاط يجربها البرنامج أول.
func (a *App) debugLine(n int) string {
	b, err := os.ReadFile(filepath.Join(a.Data, "debug.txt"))
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.ReplaceAll(string(b), "\r", ""), "\n")
	if strings.TrimSpace(lines[0]) != "on" || n >= len(lines) {
		return ""
	}
	return strings.TrimSpace(lines[n])
}

func (a *App) changed() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for ch := range a.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (a *App) libChanged() {
	a.mu.Lock()
	a.libRev++
	a.mu.Unlock()
	a.changed()
	go a.checkStorage()
}

func (a *App) setSaving(d int) {
	a.mu.Lock()
	a.saving += d
	a.mu.Unlock()
	a.changed()
}

func (a *App) State() State {
	st := State{Engine: a.Engine.Status(), Folder: a.Tracker.Folder(), GameActive: a.Tracker.Active(),
		Jobs: a.Lib.Jobs(), DiskFree: win.DiskFree(a.Cfg.Get().ClipsDir)}
	st.Mic = a.Cfg.Get().Mic
	a.mu.Lock()
	defer a.mu.Unlock()
	st.Engine.Error, st.Engine.Pipeline = lang.T(st.Engine.Error), lang.T(st.Engine.Pipeline)
	for i := range st.Jobs {
		st.Jobs[i].Error = lang.T(st.Jobs[i].Error)
	}
	keyErrs := make(map[string]string, len(a.keyErrs))
	for k, e := range a.keyErrs {
		keyErrs[k] = lang.T(e)
	}
	st.Usage, st.Download, st.KeyErrors, st.LibRev, st.Saving, st.Notice = a.usage, a.dl, keyErrs, a.libRev, a.saving > 0, a.notice
	if a.nav.To != "" && time.Since(a.nav.at) < 15*time.Second {
		n := a.nav
		st.Nav = &n
	}
	return st
}

// kindProgress بدأ الحفظ: يطلع فوق اللعبة فقط، لأن النافذة تعرض بطاقة المقطع نفسها.
const kindProgress = 3

func (a *App) toast(kind int, title, body, clip string) {
	title, body = lang.T(title), lang.T(body)
	a.mu.Lock()
	seq := 1
	if a.notice != nil {
		seq = a.notice.Seq + 1
	}
	a.notice = &Notice{seq, kind, title, body, clip}
	a.mu.Unlock()
	if a.Cfg.Get().Toast {
		a.Shell.Toast(kind%kindProgress, title, body)
	}
	a.changed()
}

func (a *App) trayLoop() {
	for {
		s := a.Engine.Status()
		icon, tip := win.TrayIdle, lang.T("لقطة")+" - "
		switch {
		case s.Recording && !s.Paused:
			icon, tip = win.TrayRecording, tip+lang.T("يسجّل الآن")
		case s.State == capture.StateRunning:
			tip += lang.T("الريبلاي شغال")
		case s.State == capture.StatePaused:
			icon, tip = win.TrayPaused, tip+lang.T("موقف مؤقتًا")
		case s.State == capture.StateWaiting || s.State == capture.StateLocked:
			icon, tip = win.TrayPaused, tip+lang.T("ينتظر لعبة")
		case s.State == capture.StateError:
			icon, tip = win.TrayPaused, tip+lang.T("فيه مشكلة، افتح البرنامج")
		case s.State == capture.StateSetup:
			icon, tip = win.TrayPaused, tip+lang.T("يحتاج إعداد")
		default:
			icon, tip = win.TrayPaused, tip+lang.T("جاهز")
		}
		a.Shell.SetTray(icon, tip)
		select {
		case <-a.ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

// Quit يحفظ أي تسجيل شغال ثم يقفل بنظافة.
func (a *App) Quit() {
	a.mu.Lock()
	if a.closing {
		a.mu.Unlock()
		return
	}
	a.closing = true
	close(a.cut)
	a.mu.Unlock()
	if a.Engine.Status().Recording {
		a.stopRecording()
	}
	for i := 0; i < 100; i++ { // ننتظر أي حفظ جاري
		a.mu.Lock()
		busy := a.saving > 0
		a.mu.Unlock()
		if !busy {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	a.Engine.Close()
	a.stop()
	a.Shell.Quit()
}
