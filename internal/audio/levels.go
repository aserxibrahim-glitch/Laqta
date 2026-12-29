package audio

import (
	"context"
	"log"
	"sync"
	"time"
)

// Levels وش ينسجل من الصوت وبأي مستوى.
type Levels struct {
	System       bool // صوت الجهاز
	SystemVolume int  // اللعبة وباقي البرامج
	VoiceVolume  int  // ديسكورد
	Mic          bool
	MicVolume    int
	MicDevice    string
}

// Target مصدر صوت واحد نلتقط منه.
type Target struct {
	Mic     bool
	Device  string // المايك المختار، فاضي = الافتراضي
	PID     uint32 // برنامج واحد وكل عملياته، 0 = الجهاز كامل
	Exclude bool   // كل الجهاز ما عدا PID
}

// حالات فصل صوت ديسكورد.
const (
	VoiceTogether    = ""            // مع صوت الجهاز (نفس المستوى، أو ديسكورد مقفل)
	VoiceSplit       = "split"       // مفصول وله مستوى لحاله
	VoiceUnsupported = "unsupported" // نسخة ويندوز قديمة
)

// Mixer يخلط المصادر، ويغيّر المستويات أو يضيف ويشيل مصادر والتسجيل شغال بدون أي انقطاع.
type Mixer struct {
	start time.Time
	wake  chan struct{}

	mu      sync.Mutex
	want    Levels
	written int64
	sources []*Source
	voice   string
	broken  bool // فصل ديسكورد ما اشتغل على هذا الجهاز
}

func NewMixer(start time.Time) *Mixer {
	return &Mixer{start: start, wake: make(chan struct{}, 1)}
}

// Set المستويات المطلوبة. تتطبق خلال أجزاء من الثانية.
func (m *Mixer) Set(l Levels) {
	m.mu.Lock()
	same := m.want == l
	m.want = l
	m.mu.Unlock()
	if !same {
		m.poke()
	}
}

func (m *Mixer) poke() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// Voice حالة فصل صوت ديسكورد الآن.
func (m *Mixer) Voice() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.voice
}

func (m *Mixer) add(volume int) *Source {
	s := NewSource(volume, m.start)
	m.mu.Lock()
	s.read = m.written // ينضم من اللحظة الحالية، مو من بداية التسجيل
	m.sources = append(m.sources, s)
	m.mu.Unlock()
	return s
}

func (m *Mixer) remove(s *Source) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, x := range m.sources {
		if x == s {
			m.sources = append(m.sources[:i:i], m.sources[i+1:]...)
			return
		}
	}
}

func (t Target) String() string {
	switch {
	case t.Mic:
		return "microphone"
	case t.Exclude:
		return "everything except the voice app"
	case t.PID != 0:
		return "the voice app"
	}
	return "the whole device"
}

// plan المصادر المطلوبة ومستوى كل واحد. المصدر المكتوم ما نفتحه أصلًا.
func plan(l Levels, voicePID uint32) map[Target]int {
	out := map[Target]int{}
	put := func(t Target, volume int) {
		if volume > 0 {
			out[t] = volume
		}
	}
	if l.System {
		if voicePID != 0 && l.VoiceVolume != l.SystemVolume {
			put(Target{PID: voicePID, Exclude: true}, l.SystemVolume)
			put(Target{PID: voicePID}, l.VoiceVolume)
		} else {
			put(Target{}, l.SystemVolume)
		}
	}
	if l.Mic {
		put(Target{Mic: true, Device: l.MicDevice}, l.MicVolume)
	}
	return out
}

// Run يفتح المصادر ويقفلها حسب المطلوب، ويلاحظ لو ديسكورد انفتح أو انقفل.
func (m *Mixer) Run(ctx context.Context) {
	type live struct {
		src  *Source
		stop context.CancelFunc
	}
	open := map[Target]live{}
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for {
		m.mu.Lock()
		l, broken := m.want, m.broken
		m.mu.Unlock()
		var pid uint32
		differs := l.System && l.VoiceVolume != l.SystemVolume
		if differs && !broken {
			pid = voicePID()
		}
		want := plan(l, pid)
		for t, volume := range want {
			if o, ok := open[t]; ok {
				o.src.SetGain(volume)
				continue
			}
			sub, stop := context.WithCancel(ctx)
			o := live{m.add(volume), stop}
			o.src.name = t.String()
			open[t] = o
			go func() {
				if err := Capture(sub, t, o.src); err != nil && sub.Err() == nil {
					log.Printf("audio: separate voice level unavailable: %v", err)
					m.mu.Lock()
					m.broken = true
					m.mu.Unlock()
					m.poke()
				}
			}()
		}
		for t, o := range open {
			if _, ok := want[t]; !ok {
				o.stop()
				m.remove(o.src)
				delete(open, t)
			}
		}
		state := VoiceTogether
		switch {
		case differs && broken:
			state = VoiceUnsupported
		case pid != 0:
			state = VoiceSplit
		}
		m.mu.Lock()
		if m.voice != state {
			log.Printf("audio: voice %q -> %q (pid %d)", m.voice, state, pid)
		}
		m.voice = state
		m.mu.Unlock()
		select {
		case <-ctx.Done():
			for _, o := range open {
				o.stop()
			}
			return
		case <-m.wake:
		case <-tick.C:
		}
	}
}
