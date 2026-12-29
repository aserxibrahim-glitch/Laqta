package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"laqta/internal/lang"
)

// يبقى 10% من الحد: ننبّه. يعني 5 جيجا من 50.
const storageWarnPart = 10

// checkStorage ينبّه مرة وحدة قبل ما تمتلي مساحة المقاطع ويبدأ حذف الأقدم.
// التنبيه يرجع يشتغل لو فضّيت مساحة أو غيّرت الحد. ينحفظ في ملف حتى ما يتكرر مع كل تشغيل.
func (a *App) checkStorage() {
	if !a.storageMu.TryLock() {
		return
	}
	defer a.storageMu.Unlock()
	low := func() (gb int, left int64, yes bool) {
		gb = a.Cfg.Get().StorageLimitGB
		if gb <= 0 {
			return 0, 0, false
		}
		limit := int64(gb) << 30
		left = limit - a.Lib.Total()
		return gb, left, left <= limit/storageWarnPart
	}
	file := filepath.Join(a.Data, "storage-warned")
	gb, _, yes := low()
	if !yes {
		os.Remove(file)
		return
	}
	if b, err := os.ReadFile(file); err == nil && string(b) == strconv.Itoa(gb) {
		return
	}
	select { // نخلي إشعار الحفظ ياخذ وقته أول
	case <-a.ctx.Done():
		return
	case <-time.After(3200 * time.Millisecond):
	}
	gb, left, yes := low()
	if !yes {
		return
	}
	os.WriteFile(file, []byte(strconv.Itoa(gb)), 0o644)
	if left <= 0 {
		a.toast(2, "امتلت مساحة المقاطع", "الحفظ الجاي بيحذف أقدم المقاطع", "")
		return
	}
	a.toast(2, "مساحة المقاطع قربت تمتلي", fmt.Sprintf(lang.T("باقي %s من %d GB، وبعدها ينحذف الأقدم"), ltr(fmt.Sprintf("%.1f GB", float64(left)/(1<<30))), gb), "")
}
