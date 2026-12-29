//go:build !windows

package audio

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"time"
)

// Capture في بيئة الاختبار: نغمة قصيرة كل ثانيتين حتى نقيس التزامن.
// كل مصدر له تردد مختلف: الجهاز 1000، ديسكورد 3000، المايك 5000.
func Capture(ctx context.Context, target Target, dst *Source) error {
	freq := 1000.0
	if target.Mic {
		freq = 5000
	} else if target.PID != 0 && !target.Exclude {
		freq = 3000
	}
	t := time.NewTicker(10 * time.Millisecond)
	defer t.Stop()
	begin, n := time.Now(), 0
	for {
		select {
		case <-ctx.Done():
			return nil
		case now := <-t.C:
			// ساعة أبطأ بـ 0.1% عمدًا، أسوأ من أي كرت صوت حقيقي، لاختبار تصحيح الانزلاق.
			frames := int(now.Sub(begin).Seconds()*Rate*0.999) - n
			if frames <= 0 {
				continue
			}
			buf := make([]float32, frames*Channels)
			for i := 0; i < frames; i++ {
				at := now.Add(-time.Duration(frames-i) * time.Second / Rate)
				if at.UnixMilli()%2000 < 100 {
					v := float32(math.Sin(float64(n+i) * 2 * math.Pi * freq / Rate))
					buf[i*2], buf[i*2+1] = v, v
				}
			}
			n += frames
			dst.Push(now, buf)
		}
	}
}

func Microphones() []Device { return []Device{{"m1", "Microphone (USB Audio)"}} }

// voicePID في الاختبار: وجود ملف voice.txt يعني ديسكورد شغال.
func voicePID() uint32 {
	if _, err := os.Stat(filepath.Join(os.Getenv("LAQTA_DATA"), "voice.txt")); err == nil {
		return 42
	}
	return 0
}
