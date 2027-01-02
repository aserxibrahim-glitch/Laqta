package capture

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"laqta/internal/config"
)

// أجزاء تسجيل ما انحفظ تبقى بعد التنظيف العادي وبعد إعادة التشغيل، وتنحذف بعد Drop.
func TestKeptPartsSurvive(t *testing.T) {
	e := &Engine{BufDir: t.TempDir(), holds: map[int]time.Time{}}
	add := func(dir string) string {
		p := filepath.Join(e.BufDir, dir, segName(0))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
		return p
	}
	old := time.Now().Add(-time.Hour)
	a, b := add("a"), add("b")
	e.segs = []Segment{{Path: a, End: old, Dur: time.Second}, {Path: b, End: old, Dur: time.Second}}
	c := &Clip{Segments: e.segs[:1:1]}
	c.Segments = append([]Segment(nil), c.Segments...)
	e.Keep(c)
	e.prune(config.Default())
	e.cleanBuffer()
	if _, err := os.Stat(a); err != nil {
		t.Fatal("kept part deleted")
	}
	if _, err := os.Stat(filepath.Dir(b)); err == nil {
		t.Fatal("old part not cleaned")
	}
	e.Drop(c)
	if _, err := os.Stat(filepath.Dir(a)); err == nil {
		t.Fatal("part left after Drop")
	}
}
