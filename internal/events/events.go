// Package events يعرف اللحظات المهمة من اللعبة نفسها، حتى ينحفظ المقطع لحاله.
//
// نستخدم فقط الطرق اللي توفرها اللعبة رسميًا، وما نلمس ذاكرة اللعبة أبدًا (الحماية من الغش):
//
//	League of Legends    Live Client Data API من Riot على نفس الجهاز
//	Counter-Strike 2     Game State Integration من Valve
//	Path of Exile 1 و 2  ملف السجل اللي تكتبه اللعبة
package events

import (
	"context"
	"log"
	"path/filepath"
	"strings"
	"time"
)

// Moment لحظة تستاهل الحفظ.
type Moment struct {
	Kills int           // قتلات ورا بعض
	Death bool          // مات اللاعب
	At    time.Time     // آخر حدث
	Span  time.Duration // من أول حدث إلى آخره
}

// Options إعدادات المستخدم.
type Options struct {
	On     bool
	Kills  int // الحد الأدنى، 0 = بدون
	Deaths bool
}

const (
	chain = 10 * time.Second // أكبر فرق بين قتلتين حتى تنحسب ورا بعض
	quiet = 5 * time.Second  // ننتظر بعد آخر قتلة، يمكن فيه زيادة
)

// streak يجمع القتلات المتتالية ويقول متى يخلص التتابع.
type streak struct {
	n           int
	first, last time.Time
	done        bool // انحفظ هذا التتابع
}

func (s *streak) kill(at time.Time, n int) {
	if s.n == 0 || at.Sub(s.last) > chain {
		*s = streak{first: at}
	}
	s.n += n
	s.last = at
	s.done = false
}

// due يرجع true مرة وحدة لما يهدأ التتابع ويوصل للحد.
func (s *streak) due(now time.Time, least int) bool {
	if s.done || least <= 0 || s.n < least || now.Sub(s.last) < quiet {
		return false
	}
	s.done = true
	return true
}

// feed قارئ أحداث لعبة معيّنة. poll يرجع القتلات والموت من آخر مرة.
type feed interface {
	poll(ctx context.Context) (kills, deaths int)
	close()
}

// Source من أي لعبة تجي الأحداث: lol | cs2 | poe، أو فاضي لو اللعبة ما توفرها.
func Source(path string) string {
	switch exe := strings.ToLower(path[strings.LastIndexAny(path, `\/`)+1:]); {
	case exe == "league of legends.exe":
		return "lol"
	case exe == "cs2.exe":
		return "cs2"
	case strings.HasPrefix(exe, "pathofexile"):
		return "poe"
	}
	return ""
}

// Watcher يشتغل فقط لما الخيار مفتوح وفيه لعبة مدعومة شغالة.
type Watcher struct {
	Data     string // مجلد بيانات البرنامج
	Options  func() Options
	Game     func() (name, path string)
	OnMoment func(Moment)
	OnSetup  func(game string) // اللعبة تحتاج إعادة تشغيل مرة وحدة

	tick time.Duration // للاختبار
}

func (w *Watcher) open(kind, path string) (feed, error) {
	dir := path[:max(strings.LastIndexAny(path, `\/`), 0)]
	switch kind {
	case "lol":
		return newLeague("https://127.0.0.1:2999/liveclientdata/"), nil
	case "cs2":
		// ...\game\bin\win64\cs2.exe ← ...\game\csgo\cfg
		return newCounter(filepath.Join(dir, "..", "..", "csgo", "cfg"), w.Data, w.OnSetup)
	default:
		return newExile(filepath.Join(dir, "logs", "Client.txt")), nil
	}
}

func (w *Watcher) Run(ctx context.Context) {
	if w.tick == 0 {
		w.tick = time.Second
	}
	t := time.NewTicker(w.tick)
	defer t.Stop()
	var f feed
	var key string
	var st streak
	var died time.Time
	var retry time.Time
	drop := func() {
		if f != nil {
			f.close()
			f = nil
		}
		key, st, died = "", streak{}, time.Time{}
	}
	defer drop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		o := w.Options()
		_, path := w.Game()
		kind := Source(path)
		if !o.On || kind == "" {
			drop()
			continue
		}
		if key != path {
			drop()
			if time.Now().Before(retry) {
				continue
			}
			nf, err := w.open(kind, path)
			if err != nil {
				log.Printf("events: %s: %v", kind, err)
				retry = time.Now().Add(30 * time.Second)
				continue
			}
			f, key = nf, path
			log.Printf("events: watching %s", kind)
		}
		kills, deaths := f.poll(ctx)
		now := time.Now()
		if kills > 0 {
			st.kill(now, kills)
		}
		if deaths > 0 && o.Deaths && died.IsZero() {
			died = now
		}
		if st.due(now, o.Kills) {
			w.OnMoment(Moment{Kills: st.n, At: st.last, Span: st.last.Sub(st.first)})
			died = time.Time{} // نفس المقطع فيه الموت
		} else if !died.IsZero() && now.Sub(died) >= 3*time.Second && (st.done || st.n < o.Kills || o.Kills == 0) {
			w.OnMoment(Moment{Death: true, At: died})
			died = time.Time{}
		}
	}
}
