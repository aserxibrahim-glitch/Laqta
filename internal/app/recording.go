package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"laqta/internal/capture"
	"laqta/internal/config"
	"laqta/internal/games"
	"laqta/internal/library"
)

type recMark struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"` // لحظة الإيقاف، لو وقف وما انحفظ
}

// unsaved تسجيل وقف وما انحفظ للحين. ملفه ما ينحذف إلا بعد ما يوصل الفيديو للمكتبة،
// فلو القرص امتلى أو انفصل أو انطفأ الجهاز نقدر نعيد الحفظ.
type unsaved struct {
	recMark
	Folder string    `json:"folder"`
	At     time.Time `json:"at"`
	Tries  int       `json:"tries"` // مرات فشلت والقرص سليم
	file   string
}

// بعد هذا العدد والقرص سليم نعتبر الأجزاء نفسها تالفة.
const maxTries = 6

func (a *App) newUnsaved(clip *capture.Clip, folder string, at time.Time) *unsaved {
	n := len(clip.Segments)
	u := &unsaved{Folder: folder, At: at, file: filepath.Join(a.Data, fmt.Sprintf("unsaved-%d.json", at.UnixNano()))}
	u.From, u.To = clip.Segments[0].Start(), clip.Segments[n-1].End
	return u
}

func (u *unsaved) write() error { return config.WriteJSON(u.file, u) }

func (a *App) stopRecording() (string, error) {
	a.recMu.Lock()
	if !a.Engine.Status().Recording { // وقّفه أحد قبلنا
		a.recMu.Unlock()
		return "", nil
	}
	a.setSaving(1)
	defer a.setSaving(-1)
	folder := a.Tracker.MostPlayed()
	var m recMark
	if b, e := os.ReadFile(a.recFile()); e == nil && json.Unmarshal(b, &m) == nil {
		m.To = time.Now()
		config.WriteJSON(a.recFile(), m)
	}
	clip, err := a.Engine.StopRecording()
	if err != nil {
		os.Remove(a.recFile())
		a.recMu.Unlock()
		a.failed("ما انحفظ التسجيل", err)
		return "", err
	}
	u := a.newUnsaved(clip, folder, time.Now())
	if e := u.write(); e != nil {
		log.Printf("unsaved mark: %v", e)
	}
	os.Remove(a.recFile()) // من هنا يقدر يبدأ تسجيل جديد
	a.recMu.Unlock()
	return a.finish(clip, u, "انحفظ التسجيل")
}

// finish يحفظ التسجيل، ولو فشل يحتفظ بأجزائه ويعيد المحاولة بالخلفية.
func (a *App) finish(clip *capture.Clip, u *unsaved, title string) (string, error) {
	a.Engine.Keep(clip)
	id, err := a.store(clip, u.Folder, library.KindRecording, u.At, title, false)
	if err == nil {
		a.Engine.Drop(clip)
		os.Remove(u.file)
		return id, nil
	}
	u.write()
	why := "تأكد من مجلد المقاطع، وينحفظ لحاله"
	if errors.Is(err, errNoRoom) {
		why = "المساحة ما تكفي. فضّي مساحة وينحفظ لحاله"
	}
	log.Printf("recording not saved yet: %v", err)
	a.failed("ما انحفظ التسجيل للحين", errors.New(why))
	go a.retryUnsaved(clip, u)
	return id, err
}

// reachable هل نقدر نكتب في مجلد المقاطع الآن.
func (a *App) reachable() bool {
	dir := a.Cfg.Get().ClipsDir
	if os.MkdirAll(dir, 0o755) != nil {
		return false
	}
	f, err := os.CreateTemp(dir, ".laqta-*.tmp")
	if err != nil {
		return false
	}
	f.Close()
	os.Remove(f.Name())
	return true
}

func (a *App) retryUnsaved(clip *capture.Clip, u *unsaved) {
	wait := 10 * time.Second
	for {
		select {
		case <-a.ctx.Done(): // باقي محفوظ، ونكمّله في التشغيل الجاي
			return
		case <-time.After(wait):
		}
		if !a.reachable() || !a.room(clip) {
			continue
		}
		_, err := a.store(clip, u.Folder, library.KindRecording, u.At, "انحفظ التسجيل", false)
		if err == nil {
			a.Engine.Drop(clip)
			os.Remove(u.file)
			return
		}
		if !a.reachable() || !a.room(clip) { // انفصل القرص وسط الحفظ
			continue
		}
		u.Tries++
		u.write()
		log.Printf("retry %d failed: %v", u.Tries, err)
		if u.Tries >= maxTries {
			a.failed("ما انحفظ التسجيل", err)
			a.Engine.Drop(clip)
			os.Remove(u.file)
			return
		}
		wait = min(wait*2, 5*time.Minute)
	}
}

// recover يرجّع التسجيلات اللي ما انحفظت: انطفأ الجهاز، أو كان القرص ممتلي أو مفصول.
func (a *App) recover() {
	var list []*unsaved
	files, _ := filepath.Glob(filepath.Join(a.Data, "unsaved-*.json"))
	for _, f := range files {
		u := &unsaved{file: f}
		if b, err := os.ReadFile(f); err == nil && json.Unmarshal(b, u) == nil {
			list = append(list, u)
		}
	}
	if b, err := os.ReadFile(a.recFile()); err == nil {
		var m recMark
		if json.Unmarshal(b, &m) == nil {
			now := time.Now()
			list = append(list, &unsaved{recMark: m, Folder: games.Desktop, At: now,
				file: filepath.Join(a.Data, fmt.Sprintf("unsaved-%d.json", now.UnixNano()))})
		}
	}
	for _, u := range list {
		clip := capture.Recover(a.Engine.BufDir, u.From, u.To)
		if len(clip.Segments) < 2 {
			os.Remove(u.file)
			continue
		}
		if u.To.IsZero() { // انقطع فجأة: نثبت نهايته حتى ما يختلط مع أجزاء جديدة
			u.To = clip.Segments[len(clip.Segments)-1].End
		}
		u.write()
		a.finish(clip, u, "رجّعت لك تسجيل انقطع")
	}
	os.Remove(a.recFile())
}
