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
	src := NewSource(100, begin)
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
	if err := Pump(ctx, &out, begin, []*Source{src}); err != nil {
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
	src := NewSource(100, begin)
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
	if err := Pump(ctx, &out, begin, []*Source{src}); err != nil {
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
