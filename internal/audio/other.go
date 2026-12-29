//go:build !windows

package audio

import (
	"context"
	"math"
	"time"
)

// Capture في بيئة الاختبار: نغمة قصيرة كل ثانيتين حتى نقيس التزامن.
func Capture(ctx context.Context, loopback bool, deviceID string, dst *Source) {
	t := time.NewTicker(10 * time.Millisecond)
	defer t.Stop()
	begin, n := time.Now(), 0
	for {
		select {
		case <-ctx.Done():
			return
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
					v := float32(math.Sin(float64(n+i) * 2 * math.Pi * 1000 / Rate))
					buf[i*2], buf[i*2+1] = v, v
				}
			}
			n += frames
			dst.Push(now, buf)
		}
	}
}

func Microphones() []Device { return []Device{{"m1", "Microphone (USB Audio)"}} }
