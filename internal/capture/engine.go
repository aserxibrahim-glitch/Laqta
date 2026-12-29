package capture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"laqta/internal/config"
	"laqta/internal/ffmpeg"
	"laqta/internal/lang"
	"laqta/internal/win"
)

// حالات المحرك.
const (
	StateSetup    = "setup"    // ينتظر تحميل محرك الفيديو
	StateOff      = "off"      // الريبلاي مقفل
	StateWaiting  = "waiting"  // ينتظر لعبة
	StateStarting = "starting" // يجهّز
	StateRunning  = "running"
	StatePaused   = "paused"
	StateLocked   = "locked" // الجهاز مقفل، نرتاح لين ينفتح
	StateError    = "error"
)

type Status struct {
	State      string  `json:"state"`
	Pipeline   string  `json:"pipeline"`
	Buffered   float64 `json:"buffered"`
	Recording  bool    `json:"recording"`
	RecSeconds float64 `json:"recSeconds"`
	Paused     bool    `json:"paused"`
	Error      string  `json:"error"`
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	FPS        int     `json:"fps"`
	Kbps       int     `json:"kbps"`
	Voice      string  `json:"voice"` // حالة فصل صوت ديسكورد (audio.Voice*)
}

type Engine struct {
	Config     func() config.Config
	Tools      func() ffmpeg.Tools
	GameActive func() bool    // هل فيه لعبة شغالة
	GameScreen func() uintptr // شاشة اللعبة (0 = الرئيسية)
	OnLowDisk  func()
	Force      func() string // للاختبار: معرّف طريقة محددة
	BufDir     string

	mu        sync.Mutex
	sess      *session
	segs      []Segment
	paused    bool
	recFrom   time.Time
	recPaused time.Duration
	pausedAt  time.Time
	holds     map[int]time.Time
	holdSeq   int
	status    Status
	fails     int
	retryAt   time.Time
	pipeKey   string
	pipe      Pipeline
	lockedAt  time.Time
	bad       map[string]bool // طرق فشلت في هذا التشغيل
	mons      []win.Monitor
	monsAt    time.Time
	gpus      []win.GPU

	wake chan struct{}
	quit chan struct{}
	done chan struct{}
}

func (e *Engine) Start() {
	e.holds = map[int]time.Time{}
	e.wake, e.quit, e.done = make(chan struct{}, 1), make(chan struct{}), make(chan struct{})
	e.loadPipeline()
	e.cleanBuffer()
	go e.loop()
}

// Close يوقف الالتقاط نهائيًا.
func (e *Engine) Close() {
	close(e.quit)
	<-e.done
}

func (e *Engine) cleanBuffer() {
	entries, _ := os.ReadDir(e.BufDir)
	for _, d := range entries {
		if d.IsDir() {
			os.RemoveAll(filepath.Join(e.BufDir, d.Name()))
		}
	}
}

func (e *Engine) Poke() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

// PID رقم عملية FFmpeg الحالية لقياس الاستهلاك.
func (e *Engine) PID() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.sess != nil && !e.sess.exited() {
		return e.sess.cmd.Process.Pid
	}
	return 0
}

func (e *Engine) Status() Status {
	e.mu.Lock()
	defer e.mu.Unlock()
	st := e.status
	st.Paused = e.paused
	st.Recording = !e.recFrom.IsZero()
	if st.Recording {
		el := time.Since(e.recFrom) - e.recPaused
		if e.paused {
			el -= time.Since(e.pausedAt)
		}
		st.RecSeconds = max(el.Seconds(), 0)
	}
	limit := time.Duration(e.Config().ReplaySeconds) * time.Second
	var b time.Duration
	for i := len(e.segs) - 1; i >= 0 && b < limit; i-- {
		if time.Since(e.segs[i].End) > limit {
			break
		}
		b += e.segs[i].Dur
	}
	st.Buffered = min(b, limit).Seconds()
	if e.sess != nil && e.sess.mixer != nil {
		st.Voice = e.sess.mixer.Voice()
	}
	return st
}

// ---------- أوامر المستخدم ----------

func (e *Engine) SetPaused(p bool) {
	e.mu.Lock()
	if e.paused != p {
		e.paused = p
		if p {
			e.pausedAt = time.Now()
		} else {
			if !e.recFrom.IsZero() {
				e.recPaused += time.Since(maxTime(e.pausedAt, e.recFrom))
			}
			e.retryAt, e.fails = time.Time{}, 0
		}
	}
	e.mu.Unlock()
	e.Poke()
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func (e *Engine) StartRecording() (time.Time, error) {
	if !e.Tools().OK() {
		return time.Time{}, errors.New("لازم تحمّل محرك الفيديو أول")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.recFrom.IsZero() {
		return e.recFrom, errors.New("التسجيل شغال من قبل")
	}
	if e.paused {
		return time.Time{}, errors.New("الالتقاط موقف مؤقتًا، كمّله أول")
	}
	e.recFrom, e.recPaused = time.Now(), 0
	e.retryAt, e.fails = time.Time{}, 0
	e.Poke()
	return e.recFrom, nil
}

// StopRecording ينهي التسجيل ويرجع أجزاءه.
func (e *Engine) StopRecording() (*Clip, error) {
	e.mu.Lock()
	from := e.recFrom
	if from.IsZero() {
		e.mu.Unlock()
		return nil, errors.New("ما فيه تسجيل شغال")
	}
	id := e.hold(from) // نحمي الأجزاء قبل ما ننهي حالة التسجيل
	stopAt := time.Now()
	e.mu.Unlock()
	c := e.collect(from, stopAt, id)
	e.mu.Lock()
	e.recFrom = time.Time{}
	e.mu.Unlock()
	e.Poke()
	if len(c.Segments) == 0 {
		c.Release()
		return nil, errors.New("التسجيل قصير جدًا")
	}
	return c, nil
}

// Replay يرجع آخر مدة محددة حتى هذه اللحظة.
func (e *Engine) Replay(length time.Duration) (*Clip, error) {
	now := time.Now()
	e.mu.Lock()
	if e.paused {
		e.mu.Unlock()
		return nil, errors.New("الالتقاط موقف مؤقتًا")
	}
	id := e.hold(now.Add(-length - 2*time.Second))
	e.mu.Unlock()
	c := e.collect(now.Add(-length), now, id)
	if len(c.Segments) == 0 {
		c.Release()
		if !e.Config().ReplayEnabled {
			return nil, errors.New("الريبلاي مقفل من الإعدادات")
		}
		return nil, errors.New("ما فيه شيء محفوظ للحين، انتظر ثواني")
	}
	return c, nil
}

func (e *Engine) hold(from time.Time) int { // لازم mu مقفول
	e.holdSeq++
	e.holds[e.holdSeq] = from
	return e.holdSeq
}

// collect ينتظر اكتمال الجزء اللي فيه لحظة to، ثم يجمع كل الأجزاء بين from و to.
func (e *Engine) collect(from, to time.Time, holdID int) *Clip {
	deadline := time.Now().Add(5 * time.Second)
	need := to.Add(150 * time.Millisecond) // وقت الترميز
	for time.Now().Before(deadline) {
		e.mu.Lock()
		e.pollLocked()
		n := len(e.segs)
		ok := n > 0 && !e.segs[n-1].End.Before(need)
		idle := e.sess == nil || e.sess.exited()
		e.mu.Unlock()
		if ok || idle {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	c := &Clip{release: func() {
		e.mu.Lock()
		delete(e.holds, holdID)
		e.mu.Unlock()
	}}
	for _, s := range e.segs {
		if s.End.After(from) && s.Start().Before(need) {
			c.Segments = append(c.Segments, s)
		}
	}
	return c
}

// ---------- الدورة الرئيسية ----------

func (e *Engine) loop() {
	defer close(e.done)
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	lastDisk := time.Time{}
	for {
		select {
		case <-e.quit:
			e.stopSession()
			return
		case <-e.wake:
		case <-tick.C:
		}
		if time.Since(lastDisk) > 5*time.Second {
			lastDisk = time.Now()
			if f := win.DiskFree(e.BufDir); f >= 0 && f < 1<<30 {
				e.stopSession()
				e.setState(StateError, "المساحة أقل من 1 جيجا، فضّي مساحة عشان يرجع الالتقاط")
				e.OnLowDisk()
				e.mu.Lock()
				e.retryAt = time.Now().Add(6 * time.Second)
				e.mu.Unlock()
				continue
			}
		}
		e.step()
	}
}

func (e *Engine) setState(state, msg string) {
	e.mu.Lock()
	e.status.State, e.status.Error = state, msg
	e.mu.Unlock()
}

func (e *Engine) stopSession() {
	e.mu.Lock()
	s := e.sess
	e.mu.Unlock()
	if s == nil {
		return
	}
	s.stop()
	e.mu.Lock()
	e.pollLocked()
	e.sess = nil
	e.mu.Unlock()
}

func (e *Engine) pollLocked() {
	if e.sess != nil {
		e.segs = append(e.segs, e.sess.poll()...)
	}
}

func (e *Engine) step() {
	c := e.Config()
	tools := e.Tools()

	e.mu.Lock()
	e.pollLocked()
	recording, paused := !e.recFrom.IsZero(), e.paused
	sess := e.sess
	retryAt := e.retryAt
	e.mu.Unlock()

	e.prune(c)

	if !win.Locked() {
		e.lockedAt = time.Time{}
	} else if e.lockedAt.IsZero() {
		e.lockedAt = time.Now()
	}
	locked := !e.lockedAt.IsZero() && time.Since(e.lockedAt) > 3*time.Second // نافذة صلاحيات المسؤول تطلع وتروح بسرعة

	idle := ""
	switch {
	case !tools.OK():
		idle = StateSetup
	case paused:
		idle = StatePaused
	case locked:
		idle = StateLocked
	case recording:
	case !c.ReplayEnabled:
		idle = StateOff
	case c.ReplayMode == "games" && !e.GameActive():
		idle = StateWaiting
	}
	if idle != "" {
		e.stopSession()
		e.setState(idle, "")
		return
	}

	mon, ok := e.monitor(c)
	if !ok {
		e.stopSession()
		e.setState(StateError, "ما لقيت شاشة")
		return
	}
	key := signature(c, mon, e.gpus) + e.Force()

	if sess != nil && sess.exited() {
		e.sessionDied(sess)
		return
	}
	if sess != nil && sess.sig != key && !recording { // تغيّرت الإعدادات أو الشاشة
		e.stopSession()
		sess = nil
	}
	if sess != nil {
		if sess.mixer != nil {
			sess.mixer.Set(levels(c))
		}
		e.mu.Lock()
		if sess.next > 0 && e.status.State != StateRunning {
			e.status.State, e.status.Error, e.fails = StateRunning, "", 0
		}
		e.mu.Unlock()
		// شغال لكن ما يطلع أي جزء: نعيد تشغيله.
		if ref := maxTime(sess.started, sess.last); time.Since(ref) > 8*time.Second {
			log.Printf("capture stalled, restarting")
			sess.cmd.Process.Kill()
		}
		return
	}
	if time.Now().Before(retryAt) {
		return
	}
	e.launch(tools, c, mon, key)
}

func (e *Engine) launch(tools ffmpeg.Tools, c config.Config, mon win.Monitor, key string) {
	if e.fails == 0 {
		e.setState(StateStarting, "")
	}
	pipeKey := "v5|" + key + "|" + tools.FFmpeg
	if e.pipeKey != pipeKey {
		p, err := e.choose(tools, c, mon)
		if err != nil {
			e.failed(err.Error())
			return
		}
		e.pipeKey, e.pipe = pipeKey, p
		e.savePipeline()
	}
	s, err := startSession(tools.FFmpeg, e.BufDir, key, e.pipe, c)
	if err != nil {
		e.failed(err.Error())
		return
	}
	w, h := OutputSize(c.Resolution, mon.W, mon.H)
	e.mu.Lock()
	e.sess = s
	e.status.Pipeline = e.pipe.Label
	e.status.Width, e.status.Height, e.status.FPS = w, h, c.FPS
	e.status.Kbps = e.pipe.Kbps
	e.mu.Unlock()
	log.Printf("capture started: %s %dx%d@%d", e.pipe.ID, w, h, c.FPS)
}

func (e *Engine) choose(t ffmpeg.Tools, c config.Config, m win.Monitor) (Pipeline, error) {
	var errs []string
	list := Pipelines(c, m, e.gpus)
	if len(e.bad) >= len(list) {
		e.bad = nil
	}
	if f := e.Force(); f != "" {
		sort.SliceStable(list, func(i, j int) bool { return list[i].ID == f && list[j].ID != f })
	}
	for _, p := range list {
		if e.bad[p.ID] {
			continue
		}
		select {
		case <-e.quit:
			return Pipeline{}, errors.New("closing")
		default:
		}
		err := p.test(context.Background(), t.FFmpeg, filepath.Join(e.BufDir, "test"), c.FPS)
		if err == nil {
			log.Printf("pipeline selected: %s", p.ID)
			return p, nil
		}
		log.Printf("pipeline rejected: %v", err)
		errs = append(errs, err.Error())
	}
	return Pipeline{}, fmt.Errorf(lang.T("ولا طريقة التقاط اشتغلت على جهازك: %s"), strings.Join(errs[:min(1, len(errs))], ""))
}

func (e *Engine) sessionDied(s *session) {
	msg := ffmpeg.Tail(s.stderr.String(), 300)
	lived := time.Since(s.started)
	log.Printf("capture exited after %v: %v %s", lived.Round(time.Second), s.err, msg)
	e.mu.Lock()
	e.pollLocked()
	produced := s.next > 0
	e.sess = nil
	e.mu.Unlock()
	if !produced { // الطريقة ما طلّعت شيء: ما نرجع لها، ونختار غيرها
		if e.bad == nil {
			e.bad = map[string]bool{}
		}
		e.bad[s.pipe.ID] = true
		e.pipeKey = ""
		if msg == "" {
			msg = "ما وصلت صورة من كرت الشاشة"
		}
	}
	if produced && lived > 5*time.Second {
		// طبيعي: تغيّرت دقة الشاشة أو دخلت لعبة ملء الشاشة. نرجع فورًا.
		e.mu.Lock()
		e.fails, e.retryAt = 0, time.Now().Add(300*time.Millisecond)
		e.monsAt = time.Time{}
		e.mu.Unlock()
		return
	}
	e.failed(msg)
}

func (e *Engine) failed(msg string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.fails++
	wait := time.Duration(1<<min(e.fails, 5)) * 500 * time.Millisecond
	e.retryAt = time.Now().Add(wait)
	e.monsAt = time.Time{}
	if e.fails >= 2 {
		e.status.State, e.status.Error = StateError, msg
	}
}

func (e *Engine) prune(c config.Config) {
	e.mu.Lock()
	keep := time.Now().Add(-time.Duration(c.ReplaySeconds)*time.Second - 5*time.Second)
	if !c.ReplayEnabled {
		keep = time.Now().Add(-5 * time.Second)
	}
	if !e.recFrom.IsZero() && e.recFrom.Before(keep) {
		keep = e.recFrom
	}
	for _, t := range e.holds {
		if t.Before(keep) {
			keep = t
		}
	}
	keep = keep.Add(-2 * time.Second)
	n := 0
	for n < len(e.segs) && e.segs[n].End.Before(keep) {
		n++
	}
	drop := append([]Segment(nil), e.segs[:n]...)
	e.segs = append(e.segs[:0], e.segs[n:]...)
	alive := map[string]bool{}
	if e.sess != nil {
		alive[e.sess.dir] = true
	}
	for _, s := range e.segs {
		alive[s.sess.dir] = true
	}
	e.mu.Unlock()
	for _, s := range drop {
		os.Remove(s.Path)
		if !alive[s.sess.dir] {
			os.RemoveAll(s.sess.dir)
		}
	}
}

// ---------- الشاشة والطريقة المحفوظة ----------

func (e *Engine) monitors() []win.Monitor {
	if time.Since(e.monsAt) > 5*time.Second || len(e.mons) == 0 {
		e.mons, e.gpus, e.monsAt = win.Monitors(), win.GPUs(), time.Now()
	}
	return e.mons
}

func (e *Engine) monitor(c config.Config) (win.Monitor, bool) {
	mons := e.monitors()
	if len(mons) == 0 {
		return win.Monitor{}, false
	}
	if c.Monitor >= 0 && c.Monitor < len(mons) {
		return mons[c.Monitor], true
	}
	if h := e.GameScreen(); h != 0 {
		for _, m := range mons {
			if m.Handle == h {
				return m, true
			}
		}
	}
	for _, m := range mons {
		if m.Primary {
			return m, true
		}
	}
	return mons[0], true
}

// signature كل شيء تغييره يحتاج إعادة تشغيل الالتقاط.
func signature(c config.Config, m win.Monitor, gpus []win.GPU) string {
	return fmt.Sprint(gpus, c.Encoder, c.GPUSaver, m.Adapter, m.Output, m.Handle, m.W, m.H, c.Resolution, c.FPS, c.Quality, c.BitrateMbps, c.Codec, c.Cursor,
		c.SystemAudio || c.Mic, c.AudioOffsetMs) // المستويات والكتم تتغير والتسجيل شغال
}

type savedPipe struct {
	Key  string
	Pipe Pipeline
}

func (e *Engine) pipeFile() string { return filepath.Join(filepath.Dir(e.BufDir), "pipeline.json") }

func (e *Engine) loadPipeline() {
	var s savedPipe
	if b, err := os.ReadFile(e.pipeFile()); err == nil && json.Unmarshal(b, &s) == nil {
		e.pipeKey, e.pipe = s.Key, s.Pipe
	}
}

func (e *Engine) savePipeline() { config.WriteJSON(e.pipeFile(), savedPipe{e.pipeKey, e.pipe}) }
