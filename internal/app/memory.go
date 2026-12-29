package app

import (
	"os"
	"time"

	"laqta/internal/win"
)

// memoryLoop يبقي استخدام الذاكرة منخفض.
// FFmpeg ومكتبات كرت الشاشة يحجزون حوالي 250 ميجا وقت الفتح، وبعدها ما يلمسون منها إلا 15 تقريبًا.
// مقاس على الجهاز: 263 ميجا نزلت إلى 16 وبقت كذا، بدون أي فريم ضايع.
func (a *App) memoryLoop() {
	const settle, again = 10 * time.Second, time.Minute
	type proc struct{ next time.Time } // متى نقدر نفضّيه مرة ثانية
	self := &proc{time.Now().Add(settle)}
	var engine *proc
	enginePID := 0
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-t.C:
		}
		now := time.Now()
		if pid := a.Engine.PID(); pid != enginePID { // تشغيل جديد: نخليه يستقر أول
			enginePID, engine = pid, &proc{now.Add(settle)}
		}
		if enginePID > 0 && now.After(engine.next) && win.Trim(enginePID, 60<<20) {
			engine.next = now.Add(again)
		}
		if now.After(self.next) && win.Trim(os.Getpid(), 30<<20) {
			self.next = now.Add(again)
		}
	}
}
