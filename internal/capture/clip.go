package capture

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"laqta/internal/ffmpeg"
)

// Clip مجموعة أجزاء جاهزة للتجميع في ملف واحد.
type Clip struct {
	Segments []Segment
	release  func()
}

// Release يسمح للمحرك يحذف الأجزاء المؤقتة.
func (c *Clip) Release() {
	if c.release != nil {
		c.release()
		c.release = nil
	}
}

func (c *Clip) Duration() (d time.Duration) {
	for _, s := range c.Segments {
		d += s.Dur
	}
	return
}

// Bytes حجم الأجزاء على القرص، يعني كم يحتاج الملف النهائي تقريبًا.
func (c *Clip) Bytes() (n int64) {
	for _, s := range c.Segments {
		if st, err := os.Stat(s.Path); err == nil {
			n += st.Size()
		}
	}
	return n
}

// Offset موقع لحظة معيّنة داخل الكليب بالثواني.
func (c *Clip) Offset(t time.Time) (float64, bool) {
	var at time.Duration
	for _, s := range c.Segments {
		if !t.Before(s.Start()) && t.Before(s.End) {
			return (at + t.Sub(s.Start())).Seconds(), true
		}
		at += s.Dur
	}
	return 0, false
}

// Write يجمع الأجزاء بدون إعادة ترميز. غالبًا يطلع ملف واحد، وأكثر من ملف فقط
// لو تغيّرت دقة الشاشة وسط التسجيل.
func (c *Clip) Write(ctx context.Context, t ffmpeg.Tools, dst func(part int) string) ([]Part, error) {
	if len(c.Segments) == 0 {
		return nil, fmt.Errorf("ما فيه شيء مسجّل للحين")
	}
	// نقسم حسب التشغيل، ثم ندمج التشغيلات المتشابهة في المواصفات.
	var runs [][]Segment
	for _, s := range c.Segments {
		if n := len(runs); n > 0 && filepath.Dir(runs[n-1][0].Path) == filepath.Dir(s.Path) {
			runs[n-1] = append(runs[n-1], s)
		} else {
			runs = append(runs, []Segment{s})
		}
	}
	type part struct {
		spec string
		runs [][]Segment
	}
	var parts []part
	for _, r := range runs {
		spec := ""
		if len(runs) > 1 {
			in, err := probeInit(ctx, t, r)
			if err != nil {
				continue // تشغيل فاشل ما فيه صورة
			}
			spec = fmt.Sprintf("%s-%dx%d-%v", in.Codec, in.Width, in.Height, in.HasAudio)
		}
		if n := len(parts); n > 0 && parts[n-1].spec == spec {
			parts[n-1].runs = append(parts[n-1].runs, r)
		} else {
			parts = append(parts, part{spec, [][]Segment{r}})
		}
	}
	var out []Part
	for i, p := range parts {
		path := dst(i)
		info, err := writePart(ctx, t, p.runs, path)
		if err != nil {
			return out, err
		}
		out = append(out, Part{path, info})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("الأجزاء المسجلة غير صالحة")
	}
	return out, nil
}

// Part ملف جاهز، ومعلوماته معروفة فما نحتاج نفحصه مرة ثانية.
type Part struct {
	Path string
	Info ffmpeg.Info
}

func probeInit(ctx context.Context, t ffmpeg.Tools, run []Segment) (ffmpeg.Info, error) {
	path := filepath.Join(filepath.Dir(run[0].Path), initName)
	if in, err := readInit(path); err == nil {
		return in.info(), nil
	}
	return ffmpeg.Probe(ctx, t.FFprobe, path)
}

// writePart يكتب مباشرة، ولو صار شيء غير متوقع يرجع لـ FFmpeg.
func writePart(ctx context.Context, t ffmpeg.Tools, runs [][]Segment, path string) (info ffmpeg.Info, err error) {
	tmp := strings.TrimSuffix(path, ".mp4") + ".part"
	for try := 0; try < 2; try++ { // مرتين: لو انحذف مجلد اللعبة وسط الحفظ مثلًا
		if err = os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return info, err
		}
		if info, err = joinMP4(runs, tmp); err == nil {
			if err = os.Rename(tmp, path); err == nil {
				return info, nil
			}
		}
		os.Remove(tmp)
		log.Printf("direct save failed: %v", err)
	}
	if err = remuxPart(ctx, t, runs, path); err != nil {
		return info, err
	}
	return ffmpeg.Probe(ctx, t.FFprobe, path)
}

func remuxPart(ctx context.Context, t ffmpeg.Tools, runs [][]Segment, path string) (err error) {
	if err = os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := strings.TrimSuffix(path, ".mp4") + ".part"
	defer os.Remove(tmp)
	remux := func(run []Segment, out string) error {
		r := newChain(run)
		defer r.Close()
		return ffmpeg.Run(ctx, t.FFmpeg, r, nil, "-f", "mp4", "-i", "pipe:0", "-map", "0", "-c", "copy",
			"-movflags", "+faststart", "-f", "mp4", out)
	}
	if len(runs) == 1 {
		err = remux(runs[0], tmp)
	} else {
		var list strings.Builder
		for i, r := range runs {
			p := fmt.Sprintf("%s.%d.mp4", tmp, i)
			defer os.Remove(p)
			if err = remux(r, p); err != nil {
				return err
			}
			fmt.Fprintf(&list, "file 'file:%s'\n", strings.ReplaceAll(filepath.ToSlash(p), "'", `'\''`))
		}
		txt := tmp + ".txt"
		defer os.Remove(txt)
		if err = os.WriteFile(txt, []byte(list.String()), 0o644); err != nil {
			return err
		}
		err = ffmpeg.Run(ctx, t.FFmpeg, nil, nil, "-f", "concat", "-safe", "0", "-i", txt, "-map", "0", "-c", "copy",
			"-movflags", "+faststart", "-f", "mp4", tmp)
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// chain يقرأ init.mp4 ثم الأجزاء ورا بعض كأنها ملف واحد، ويفتح كل ملف وقت الحاجة فقط.
type chain struct {
	paths []string
	cur   *os.File
}

func newChain(run []Segment) *chain {
	c := &chain{paths: []string{filepath.Join(filepath.Dir(run[0].Path), initName)}}
	for _, s := range run {
		c.paths = append(c.paths, s.Path)
	}
	return c
}

func (c *chain) Read(p []byte) (int, error) {
	for {
		if c.cur == nil {
			if len(c.paths) == 0 {
				return 0, io.EOF
			}
			f, err := os.Open(c.paths[0])
			if err != nil {
				return 0, err
			}
			c.cur, c.paths = f, c.paths[1:]
		}
		n, err := c.cur.Read(p)
		if err == io.EOF {
			c.cur.Close()
			c.cur = nil
			if n == 0 {
				continue
			}
			err = nil
		}
		return n, err
	}
}

func (c *chain) Close() {
	if c.cur != nil {
		c.cur.Close()
	}
}

// Recover يلقى أجزاء تسجيل ما اكتمل (انطفأ الجهاز مثلًا) من تاريخ معيّن.
func Recover(bufDir string, from, to time.Time) *Clip {
	files, _ := filepath.Glob(filepath.Join(bufDir, "*", "s*.m4s"))
	c := &Clip{}
	for _, f := range files {
		if st, err := os.Stat(f); err == nil && st.Size() > 0 && st.ModTime().After(from) &&
			(to.IsZero() || st.ModTime().Before(to.Add(1500*time.Millisecond))) {
			c.Segments = append(c.Segments, Segment{Path: f, End: st.ModTime(), Dur: time.Second})
		}
	}
	sort.Slice(c.Segments, func(i, j int) bool { return c.Segments[i].Path < c.Segments[j].Path })
	return c
}
