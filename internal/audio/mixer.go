// Package audio يلتقط صوت الجهاز والمايك ويخلطهم في مجرى واحد متزامن مع الفيديو.
package audio

import (
	"context"
	"encoding/binary"
	"io"
	"log"
	"math"
	"sync"
	"time"
)

const (
	Rate     = 48000
	Channels = 2

	latency = 80 * time.Millisecond // نتأخر شوي عن الوقت الفعلي حتى يوصل صوت كل المصادر
	maxLag  = Rate * 5              // حد أقصى للتراكم لو FFmpeg تأخر وهو يفتح
)

// Source طابور عينات لمصدر واحد (صوت الجهاز أو المايك)، 48kHz ستيريو.
type Source struct {
	mu   sync.Mutex
	gain float32
	buf  []float32
	dry  bool      // المصدر ساكت حاليًا
	t0   time.Time // لحظة الصفر
	read int64     // كم فريم قرأ الخلّاط من البداية
	name string    // للسجل
	got  bool      // وصل منه صوت مسموع
	lag  float64   // متوسط تأخر العينات عن وقتها الصحيح (بالفريمات)
}

// NewSource zero هي لحظة بداية التسجيل المشتركة مع الفيديو.
func NewSource(percent int, zero time.Time) *Source {
	return &Source{gain: float32(percent) / 100, dry: true, t0: zero}
}

// Push يضيف عينات وصلت الآن، ويضمن إنها في مكانها الزمني الصحيح مقارنة بالصورة:
//   - ويندوز ما يرسل شيء وقت الصمت، فلما يرجع الصوت نعبّي الفراغ بصمت.
//   - ساعة كرت الصوت تختلف شوي عن ساعة الجهاز، فنكرر أو نحذف عينة وحدة كل فترة
//     (فرق سرعة 0.4%، ما ينسمع) بدل ما يتراكم الفرق في التسجيل الطويل.
func (s *Source) Push(now time.Time, samples []float32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	frames := int64(len(samples) / Channels)
	if frames == 0 {
		return
	}
	if !s.got && s.name != "" { // سطر واحد في السجل يثبت إن المصدر شغال
		for _, v := range samples {
			if v > 0.001 || v < -0.001 {
				s.got = true
				log.Printf("audio: hearing %s", s.name)
				break
			}
		}
	}
	start := int64(now.Sub(s.t0).Seconds()*Rate) - frames
	late := start - s.read - int64(len(s.buf)/Channels)
	if s.dry || late > Rate/5 {
		if late > 0 && late < maxLag {
			s.buf = append(s.buf, make([]float32, late*Channels)...)
		}
		s.dry, s.lag = false, 0
	} else {
		s.lag += (float64(late) - s.lag) * 0.03
	}
	const step, tolerance = 240, Rate * 8 / 1000 // 8ms
	switch {
	case s.lag > tolerance:
		for len(samples) > 0 {
			n := min(step*Channels, len(samples))
			s.buf = append(s.buf, samples[:n]...)
			s.buf = append(s.buf, samples[n-Channels:n]...)
			samples = samples[n:]
		}
	case s.lag < -tolerance:
		for len(samples) > 0 {
			n := min(step*Channels, len(samples))
			s.buf = append(s.buf, samples[:n-Channels]...)
			samples = samples[n:]
		}
	default:
		s.buf = append(s.buf, samples...)
	}
	if over := len(s.buf)/Channels - maxLag; over > 0 {
		s.buf = append(s.buf[:0], s.buf[over*Channels:]...)
	}
}

// SetGain يغيّر المستوى فورًا بدون ما ينقطع التسجيل.
func (s *Source) SetGain(percent int) {
	s.mu.Lock()
	s.gain = float32(percent) / 100
	s.mu.Unlock()
}

func (s *Source) mixInto(out []float32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := min(len(out), len(s.buf))
	for i := 0; i < n; i++ {
		out[i] += s.buf[i] * s.gain
	}
	s.buf = append(s.buf[:0], s.buf[n:]...)
	s.read += int64(len(out) / Channels)
	if n < len(out) {
		s.dry = true
	}
}

// settle حماية أخيرة لو تراكم صوت زيادة فجأة (كرت صوت أرسل دفعة قديمة).
// نقارن اللي وصل فعلًا باللي المفروض وصل حتى الآن، فلو FFmpeg تأخر بالقراءة ما نحسبه فرق ساعة.
func (s *Source) settle(now time.Time) {
	const limit = Rate * 60 / 1000
	s.mu.Lock()
	defer s.mu.Unlock()
	have := int64(len(s.buf) / Channels)
	expected := max(int64(now.Sub(s.t0).Seconds()*Rate)-s.read, 0)
	if extra := have - expected; extra > limit {
		s.buf = append(s.buf[:0], s.buf[extra*Channels:]...)
	}
}

// Pump يكتب صوت PCM 16bit بسرعة الوقت الفعلي بالضبط، مع تعبئة الصمت.
func (m *Mixer) Pump(ctx context.Context, w io.Writer) error {
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	var mix []float32
	var out []byte
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		target := int64((time.Since(m.start) - latency).Seconds() * Rate)
		for {
			m.mu.Lock()
			n := min(target-m.written, Rate/10)
			if n <= 0 {
				m.mu.Unlock()
				break
			}
			mix = append(mix[:0], make([]float32, n*Channels)...)
			for _, s := range m.sources {
				s.mixInto(mix)
			}
			m.written += n
			m.mu.Unlock()
			out = out[:0]
			for _, v := range mix {
				out = binary.LittleEndian.AppendUint16(out, uint16(int16(softClip(v)*32767)))
			}
			if _, err := w.Write(out); err != nil {
				return err
			}
		}
		m.mu.Lock()
		for _, s := range m.sources {
			s.settle(time.Now())
		}
		m.mu.Unlock()
	}
}

// softClip يمنع التشويش لما يجتمع صوت اللعبة مع المايك ويتجاوز الحد.
func softClip(v float32) float32 {
	const knee = 0.9
	a := float32(math.Abs(float64(v)))
	if a <= knee {
		return v
	}
	c := knee + (1-knee)*float32(math.Tanh(float64((a-knee)/(1-knee))))
	if v < 0 {
		return -c
	}
	return c
}

// Device مايك متاح.
type Device struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
