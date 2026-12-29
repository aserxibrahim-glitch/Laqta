package audio

import (
	"bytes"
	"context"
	"testing"
	"time"
)

// الصوت لازم يستمر بسرعة الوقت الفعلي حتى لو المصدر ساكت، والصوت الراجع يطلع في مكانه.
func TestPumpFillsSilenceAndAligns(t *testing.T) {
	begin := time.Now()
	m := NewMixer(begin)
	src := m.add(100)
	ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	defer cancel()
	var out bytes.Buffer
	go func() {
		time.Sleep(600 * time.Millisecond)
		tone := make([]float32, Rate/50*Channels) // 20ms
		for i := range tone {
			tone[i] = 0.5
		}
		src.Push(time.Now(), tone)
	}()
	if err := m.Pump(ctx, &out); err != nil {
		t.Fatal(err)
	}
	el := time.Since(begin)
	got := float64(out.Len()) / 4 / Rate
	if want := (el - latency).Seconds(); got < want-0.05 || got > want+0.05 {
		t.Fatalf("duration %.3f want %.3f", got, want)
	}
	b := out.Bytes()
	first := -1
	for i := 0; i < len(b); i += 4 {
		if b[i] != 0 || b[i+1] != 0 {
			first = i / 4
			break
		}
	}
	if at := float64(first) / Rate; at < 0.57 || at > 0.60 {
		t.Fatalf("tone at %.3f, want ~0.58", at)
	}
}

// slowStart يقلد FFmpeg وهو يفتح: أول كتابة تعلّق فترة.
type slowStart struct {
	bytes.Buffer
	once bool
}

func (w *slowStart) Write(p []byte) (int, error) {
	if !w.once {
		w.once = true
		time.Sleep(400 * time.Millisecond)
	}
	return w.Buffer.Write(p)
}

// تأخر FFmpeg بالبداية ما يجوز يقدّم الصوت على الصورة.
func TestSlowReaderKeepsSync(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	begin := time.Now()
	m := NewMixer(begin)
	src := m.add(100)
	go func() { // صوت متواصل، والنغمة تبدأ عند الثانية 1.0
		sent := 0
		for ctx.Err() == nil {
			time.Sleep(10 * time.Millisecond)
			now := time.Now()
			n := int(now.Sub(begin).Seconds()*Rate) - sent
			buf := make([]float32, n*Channels)
			for i := range buf {
				if sent+i/Channels >= Rate {
					buf[i] = 0.5
				}
			}
			sent += n
			src.Push(now, buf)
		}
	}()
	var out slowStart
	if err := m.Pump(ctx, &out); err != nil {
		t.Fatal(err)
	}
	b := out.Bytes()
	for i := 0; i < len(b); i += 4 {
		if b[i] != 0 || b[i+1] != 0 {
			if at := float64(i/4) / Rate; at < 0.985 || at > 1.015 {
				t.Fatalf("tone at %.3f, want 1.000", at)
			}
			return
		}
	}
	t.Fatal("no tone")
}

// ساعة كرت صوت أبطأ أو أسرع: بعد ساعة تسجيل لازم يبقى الفرق أقل من 25ms.
func TestClockDrift(t *testing.T) {
	for _, speed := range []float64{0.9995, 1.0005} {
		zero := time.Now()
		src := NewSource(100, zero)
		sent, mix := 0, make([]float32, Rate/50*Channels)
		for ms := 20; ms <= 3600*1000; ms += 20 {
			el := float64(ms) / 1000
			n := int(el*Rate*speed) - sent
			sent += n
			src.Push(zero.Add(time.Duration(ms)*time.Millisecond), make([]float32, n*Channels))
			if ms > 80 {
				clear(mix)
				src.mixInto(mix)
			}
		}
		have, want := float64(len(src.buf)/Channels)/Rate, 0.080
		if d := have - want; d > 0.025 || d < -0.025 {
			t.Fatalf("speed %v: off by %.0fms after an hour", speed, d*1000)
		}
	}
}

func TestSoftClip(t *testing.T) {
	for _, v := range []float32{0, 0.5, -0.9, 3, -8} {
		if c := softClip(v); c > 1 || c < -1 {
			t.Fatalf("%v -> %v", v, c)
		}
	}
}

// مصدر ينضم وسط التسجيل لازم يطلع في لحظته الصحيحة، والكتم يشتغل فورًا.
func TestJoinMidwayAndMute(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 1600*time.Millisecond)
	defer cancel()
	begin := time.Now()
	m := NewMixer(begin)
	go func() {
		time.Sleep(700 * time.Millisecond)
		src := m.add(100)
		sent := time.Now()
		for ctx.Err() == nil {
			time.Sleep(10 * time.Millisecond)
			now := time.Now()
			buf := make([]float32, int(now.Sub(sent).Seconds()*Rate)*Channels)
			for i := range buf {
				buf[i] = 0.5
			}
			sent = now
			src.Push(now, buf)
			if now.Sub(begin) > 1200*time.Millisecond {
				src.SetGain(0)
			}
		}
	}()
	var out bytes.Buffer
	if err := m.Pump(ctx, &out); err != nil {
		t.Fatal(err)
	}
	b := out.Bytes()
	first, last := -1, -1
	for i := 0; i < len(b); i += 4 {
		if b[i] != 0 || b[i+1] != 0 {
			if first < 0 {
				first = i / 4
			}
			last = i / 4
		}
	}
	if at := float64(first) / Rate; at < 0.68 || at > 0.73 {
		t.Fatalf("joined at %.3f, want 0.70", at)
	}
	if at := float64(last) / Rate; at < 1.05 || at > 1.25 { // الكتم يسبق شوي لأن الخلط متأخر 80ms
		t.Fatalf("muted at %.3f, want ~1.15", at)
	}
}

func TestPlan(t *testing.T) {
	l := Levels{System: true, SystemVolume: 100, VoiceVolume: 100, Mic: true, MicVolume: 80, MicDevice: "x"}
	if p := plan(l, 9); len(p) != 2 || p[Target{}] != 100 || p[Target{Mic: true, Device: "x"}] != 80 {
		t.Fatalf("same level should stay on the plain device: %v", p)
	}
	l.VoiceVolume = 40
	if p := plan(l, 9); p[Target{PID: 9, Exclude: true}] != 100 || p[Target{PID: 9}] != 40 || len(p) != 3 {
		t.Fatalf("split: %v", p)
	}
	if p := plan(l, 0); p[Target{}] != 100 || len(p) != 2 {
		t.Fatalf("no voice app: %v", p)
	}
	l.VoiceVolume, l.Mic = 0, false
	if p := plan(l, 9); len(p) != 1 || p[Target{PID: 9, Exclude: true}] != 100 {
		t.Fatalf("muted voice: %v", p)
	}
	l.System = false
	if p := plan(l, 9); len(p) != 0 {
		t.Fatalf("all off: %v", p)
	}
}
