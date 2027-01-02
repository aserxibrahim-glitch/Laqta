package capture

import (
	"context"
	"errors"
	"log"
	"path/filepath"
	"strings"
	"time"

	"laqta/internal/config"
	"laqta/internal/ffmpeg"
	"laqta/internal/win"
)

// اختيار أخف طريقة التقاط والبقاء عليها.
//
// مقاس على الجهاز: أخف طريقة تاخذ 8% من محرك الرسم، والبدائل من 20% إلى 29%. والطريقة الخفيفة
// تفشل مؤقتًا لما تنطفي الشاشة أو يصحى الجهاز، فما يصير نحكم عليها من فشل مثل هذا ونبقى على البديل.

// liteFPS الفريمات لما ما فيه لعبة شغالة: نص الحمل، وكافي لسطح المكتب.
const liteFPS = 30

// بعد ما تنقفل اللعبة ننتظر شوي، لأن كثير منها تعيد تشغيل نفسها.
const liteAfter = time.Minute

const badFor = 10 * time.Minute

// مواعيد تجربة الطريقة الأخف لو احنا على بديل.
var lighterAfter = []time.Duration{45 * time.Second, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour}

var errScreen = errors.New("screen is not available")

func screenReady() bool { return !win.Locked() && !win.DisplayOff() }

// blind هل الفشل لأن الشاشة نفسها ما تنقرأ الآن، مو لأن الطريقة ما تناسب الجهاز.
func (e *Engine) blind(msg string) bool {
	if !screenReady() {
		return true
	}
	m := strings.ToLower(msg)
	if !strings.Contains(m, "access denied") && !strings.Contains(m, "access lost") {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	now := time.Now()
	if e.blindFrom.IsZero() {
		log.Printf("screen is not available, waiting for it: %.160s", msg)
		e.blindFrom = now
	}
	// جهاز سبق واشتغل يستاهل صبر أطول من جهاز يمكن ما يدعم الطريقة أصلًا.
	patience := 15 * time.Second
	if e.pipe.ID != "" {
		patience = 10 * time.Minute
	}
	return now.Sub(e.blindFrom) < patience
}

// waitScreen نرتاح وننتظر الشاشة ترجع، بدون ما نجرب البدائل الأثقل.
func (e *Engine) waitScreen() {
	e.setState(StateLocked, "")
	e.mu.Lock()
	e.retryAt = time.Now().Add(3 * time.Second)
	e.monsAt = time.Time{}
	e.mu.Unlock()
}

func (e *Engine) isBad(id string) bool {
	t, ok := e.bad[id]
	return ok && time.Since(t) < badFor
}

func (e *Engine) markBad(id string) {
	if e.bad == nil {
		e.bad = map[string]time.Time{}
	}
	e.bad[id] = time.Now()
	delete(e.strikes, id)
}

// lite هل نوفر الآن: ما فيه لعبة ولا تسجيل.
func (e *Engine) lite(c config.Config, recording bool) bool {
	if e.GameActive() {
		e.gameAt = time.Now()
	}
	e.mu.Lock()
	boost := time.Since(e.boostAt) < 10*time.Second
	e.mu.Unlock()
	return c.DesktopSaver && c.FPS > liteFPS && !recording && !boost && (e.gameAt.IsZero() || time.Since(e.gameAt) > liteAfter)
}

// tryLighter لو احنا على بديل، نجرب الأخف منه بالخلفية والالتقاط مستمر.
func (e *Engine) tryLighter(t ffmpeg.Tools, c config.Config, m win.Monitor, recording bool) {
	if e.upBusy || recording || e.Force() != "" || e.upTries >= len(lighterAfter) || time.Now().Before(e.upAt) || !screenReady() {
		return
	}
	var better []Pipeline
	for _, p := range Pipelines(c, m, e.gpus) {
		if p.ID == e.pipe.ID {
			break
		}
		if !e.isBad(p.ID) {
			better = append(better, p)
		}
	}
	e.upTries++
	if e.upTries < len(lighterAfter) {
		e.upAt = time.Now().Add(lighterAfter[e.upTries])
	}
	if len(better) == 0 {
		return
	}
	e.upBusy = true
	go func() {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			select {
			case <-e.quit:
				cancel()
			case <-ctx.Done():
			}
		}()
		for _, p := range better {
			err := p.test(ctx, t.FFmpeg, filepath.Join(e.BufDir, "lighter"), c.FPS)
			if err == nil {
				e.upDone <- p.ID
				return
			}
			log.Printf("lighter method still not working: %.160s", err)
		}
		e.upDone <- ""
	}()
}

// upgraded نتيجة التجربة: فاضي يعني ما فيه أخف يشتغل الآن.
func (e *Engine) upgraded(id string, recording bool) {
	e.upBusy = false
	if id == "" {
		return
	}
	if recording { // ما نقطع التسجيل، نرجع لها بعده
		e.upTries, e.upAt = 0, time.Now().Add(lighterAfter[0])
		return
	}
	log.Printf("switching to a lighter method: %s -> %s", e.pipe.ID, id)
	e.pipe.ID = id
	e.savePipeline()
	e.upAt, e.upTries = time.Time{}, 0
}
