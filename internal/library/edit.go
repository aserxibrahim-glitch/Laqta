package library

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"time"

	"laqta/internal/config"
	"laqta/internal/ffmpeg"
	"laqta/internal/lang"
	"laqta/internal/win"
)

// Job عملية قص أو تصدير شغالة بالخلفية.
type Job struct {
	ID       string  `json:"id"`
	Kind     string  `json:"kind"`
	Title    string  `json:"title"`
	Progress float64 `json:"progress"`
	State    string  `json:"state"` // running | done | error
	Error    string  `json:"error,omitempty"`
	Result   string  `json:"result,omitempty"` // معرّف المقطع الناتج
	Note     string  `json:"note,omitempty"`
	cancel   context.CancelFunc
	ended    time.Time
}

func (l *Library) Jobs() []Job {
	l.jobsMu.Lock()
	defer l.jobsMu.Unlock()
	out := []Job{}
	for id, j := range l.jobs {
		if !j.ended.IsZero() && time.Since(j.ended) > time.Minute {
			delete(l.jobs, id)
			continue
		}
		out = append(out, *j)
	}
	sort.Slice(out, func(i, k int) bool { return out[i].ID < out[k].ID })
	return out
}

func (l *Library) Cancel(id string) {
	l.jobsMu.Lock()
	defer l.jobsMu.Unlock()
	if j := l.jobs[id]; j != nil {
		j.cancel()
	}
}

func (l *Library) run(kind, title string, fn func(ctx context.Context, progress func(float64)) (Clip, string, error)) string {
	ctx, cancel := context.WithCancel(context.Background())
	l.jobsMu.Lock()
	l.jobSeq++
	j := &Job{ID: fmt.Sprintf("j%05d", l.jobSeq), Kind: kind, Title: title, State: "running", cancel: cancel}
	l.jobs[j.ID] = j
	l.jobsMu.Unlock()
	l.OnJobs()
	go func() {
		defer cancel()
		l.heavy <- struct{}{}
		defer func() { <-l.heavy }()
		last := time.Now()
		c, note, err := fn(ctx, func(p float64) {
			l.jobsMu.Lock()
			j.Progress = min(max(p, 0), 1)
			l.jobsMu.Unlock()
			if time.Since(last) > 200*time.Millisecond {
				last = time.Now()
				l.OnJobs()
			}
		})
		l.jobsMu.Lock()
		j.ended = time.Now()
		switch {
		case errors.Is(err, context.Canceled):
			delete(l.jobs, j.ID)
		case err != nil:
			j.State, j.Error = "error", err.Error()
		default:
			j.State, j.Progress, j.Result, j.Note = "done", 1, c.ID, note
		}
		l.jobsMu.Unlock()
		l.OnJobs()
		l.OnChange()
	}()
	return j.ID
}

// encoder يختار مرمّز الكرت لو متوفر، وإلا المعالج.
func (l *Library) encoder(ctx context.Context) string {
	l.encMu.Lock()
	defer l.encMu.Unlock()
	if l.enc != "" {
		return l.enc
	}
	for _, e := range []string{"h264_nvenc", "h264_amf", "h264_qsv"} {
		c, cancel := context.WithTimeout(ctx, 8*time.Second)
		err := ffmpeg.Run(c, l.Tools().FFmpeg, nil, nil, "-f", "lavfi", "-i", "color=s=640x360:r=30,format=nv12",
			"-frames:v", "5", "-c:v", e, "-f", "null", "-")
		cancel()
		if err == nil {
			l.enc = e
			return e
		}
	}
	l.enc = "libx264"
	return l.enc
}

func clampRange(c Clip, start, end float64) (float64, float64, error) {
	d := c.Info.Duration
	start = max(start, 0)
	if end <= 0 || end > d {
		end = d
	}
	if math.IsNaN(start) || math.IsNaN(end) || end-start < 0.3 {
		return 0, 0, errors.New("المقطع المختار قصير جدًا")
	}
	return start, end, nil
}

func shift(markers []float64, start, end float64) (out []float64) {
	for _, m := range markers {
		if m >= start && m <= end {
			out = append(out, m-start)
		}
	}
	return
}

func sec(v float64) string { return fmt.Sprintf("%.3f", v) }

// Trim يقص المقطع. السريع بدون إعادة ترميز (فوري وبنفس الجودة)، والدقيق يعيد الترميز.
func (l *Library) Trim(id string, start, end float64, precise, replace bool) (string, error) {
	c, err := l.Get(id)
	if err != nil {
		return "", err
	}
	if start, end, err = clampRange(c, start, end); err != nil {
		return "", err
	}
	return l.run(KindTrim, c.Title, func(ctx context.Context, progress func(float64)) (Clip, string, error) {
		out := reserve(filepath.Join(filepath.Dir(c.Path), c.Title+lang.T(" - قص")+".mp4"))
		defer Free(out)
		tmp := out + ".part"
		defer os.Remove(tmp)
		args := []string{"-ss", sec(start), "-i", c.Path, "-t", sec(end - start), "-map", "0:v:0", "-map", "0:a?"}
		if precise {
			args = append(args, l.quality(ctx, c)...)
			args = append(args, "-c:a", "aac", "-b:a", "192k")
		} else {
			args = append(args, "-c", "copy")
		}
		args = append(args, "-movflags", "+faststart", "-f", "mp4", tmp)
		if err := ffmpeg.Run(ctx, l.Tools().FFmpeg, nil, func(s float64) { progress(s / (end - start)) }, args...); err != nil {
			return Clip{}, "", err
		}
		// نتأكد إن الناتج سليم قبل ما نلمس الأصل.
		in, err := ffmpeg.Probe(ctx, l.Tools().FFprobe, tmp)
		if err != nil || in.Duration < 0.2 {
			return Clip{}, "", errors.New("القص ما ضبط، المقطع الأصلي باقي مثل ما هو")
		}
		markers := shift(c.Markers, start, end)
		if !replace {
			if err := os.Rename(tmp, out); err != nil {
				return Clip{}, "", err
			}
			n, err := l.Add(out, KindTrim, markers, time.Now())
			return n, "", err
		}
		if err := retry(func() error { return win.Recycle(c.Path) }); err != nil {
			return Clip{}, "", err
		}
		final := Unique(filepath.Join(filepath.Dir(c.Path), c.Title+".mp4"))
		if err := os.Rename(tmp, final); err != nil {
			return Clip{}, "", err
		}
		n, err := l.Add(final, c.Kind, markers, c.Created)
		if err == nil {
			n, err = l.Edit(n.ID, Patch{Rating: &c.Rating, Fav: &c.Fav})
		}
		return n, "", err
	}), nil
}

func (l *Library) quality(ctx context.Context, c Clip) []string {
	e := l.encoder(ctx)
	kb := max(int(float64(c.Size)*8/1000/max(c.Info.Duration, 1)), 4000)
	base := []string{"-c:v", e, "-pix_fmt", "yuv420p", "-b:v", fmt.Sprintf("%dk", kb*5/4), "-maxrate", fmt.Sprintf("%dk", kb*2), "-bufsize", fmt.Sprintf("%dk", kb*3)}
	if e == "libx264" {
		base = append(base, "-preset", "veryfast")
	}
	return append(base, "-g", "60")
}

// Export يضغط المقطع لحجم محدد (ديسكورد مثلًا) ويحطه جاهز للصق.
func (l *Library) Export(id string, start, end float64, sizeMB int) (string, error) {
	c, err := l.Get(id)
	if err != nil {
		return "", err
	}
	if sizeMB < 2 || sizeMB > 4000 {
		return "", errors.New("الحجم لازم يكون بين 2 و 4000 ميجا")
	}
	if start, end, err = clampRange(c, start, end); err != nil {
		return "", err
	}
	limit := int64(sizeMB) * 1000 * 1000 // نحسبها بالأصغر حتى نضمن القبول
	dur := end - start
	if float64(limit)*8/dur < 250_000 {
		return "", fmt.Errorf(lang.T("المقطع طويل على %d ميجا، قصّه أو اختر حجم أكبر"), sizeMB)
	}
	return l.run(KindExport, c.Title, func(ctx context.Context, progress func(float64)) (Clip, string, error) {
		out := reserve(filepath.Join(filepath.Dir(c.Path), fmt.Sprintf("%s - %dMB.mp4", c.Title, sizeMB)))
		defer Free(out)
		tmp := out + ".part"
		defer os.Remove(tmp)
		finish := func() (Clip, string, error) {
			if err := os.Rename(tmp, out); err != nil {
				return Clip{}, "", err
			}
			n, err := l.Add(out, KindExport, shift(c.Markers, start, end), time.Now())
			note := ""
			if err == nil && win.CopyFile(out) == nil {
				note = "copied"
			}
			return n, note, err
		}
		// لو الجزء المختار أصلًا أصغر من الحد، ننسخه بجودته الكاملة بدون ضغط.
		if c.Info.Codec == "h264" && float64(c.Size)*dur/max(c.Info.Duration, 0.1) < float64(limit)*1.2 {
			err := ffmpeg.Run(ctx, l.Tools().FFmpeg, nil, nil, "-ss", sec(start), "-i", c.Path, "-t", sec(dur),
				"-map", "0:v:0", "-map", "0:a:0?", "-c", "copy", "-movflags", "+faststart", "-f", "mp4", tmp)
			if st, e := os.Stat(tmp); err == nil && e == nil && st.Size() > 0 && st.Size() <= limit {
				return finish()
			}
		}
		factor := 0.94
		for try := 0; try < 4; try++ {
			if err := l.encodeTo(ctx, c, start, dur, float64(limit)*factor, tmp, progress); err != nil {
				return Clip{}, "", err
			}
			st, err := os.Stat(tmp)
			if err != nil {
				return Clip{}, "", err
			}
			if st.Size() <= limit {
				return finish()
			}
			factor *= float64(limit) / float64(st.Size()) * 0.95
		}
		return Clip{}, "", errors.New("ما قدرت أوصل للحجم المطلوب، جرّب مقطع أقصر")
	}), nil
}

func (l *Library) encodeTo(ctx context.Context, c Clip, start, dur, bytes float64, tmp string, progress func(float64)) error {
	total := bytes * 8 / dur / 1000 // kbps
	audio := 0.0
	if c.Info.HasAudio {
		audio = min(max(total*0.08, 64), 160)
	}
	video := max(total-audio-6, 100)
	// كل ما قل البتريت نصغّر الدقة حتى تبقى الصورة نظيفة.
	h, fps := 1440, c.Info.FPS
	switch {
	case video < 900:
		h, fps = 480, min(fps, 30)
	case video < 1800:
		h, fps = 720, min(fps, 30)
	case video < 4500:
		h = 720
	case video < 12000:
		h = 1080
	}
	if fps <= 0 || fps > 60 {
		fps = 60
	}
	src := float64(c.Size) * 8 / 1000 / max(c.Info.Duration, 1)
	video = min(video, src*1.2) // ما فيه فايدة من بتريت أعلى من الأصل
	e := l.encoder(ctx)
	k := func(v float64) string { return fmt.Sprintf("%dk", int(v)) }
	args := []string{"-ss", sec(start), "-i", c.Path, "-t", sec(dur), "-map", "0:v:0", "-map", "0:a:0?",
		"-vf", fmt.Sprintf("scale=-2:'min(ih,%d)':flags=bicubic,format=yuv420p", h), "-r", fmt.Sprintf("%.3f", fps),
		"-c:v", e, "-b:v", k(video), "-maxrate", k(video * 1.4), "-bufsize", k(video * 2)}
	switch e {
	case "h264_nvenc":
		args = append(args, "-preset", "p6", "-tune", "hq", "-rc", "vbr", "-multipass", "fullres", "-spatial-aq", "1", "-temporal-aq", "1", "-bf", "3")
	case "libx264":
		args = append(args, "-preset", "medium")
	}
	if audio > 0 {
		args = append(args, "-c:a", "aac", "-b:a", k(audio))
	}
	args = append(args, "-movflags", "+faststart", "-f", "mp4", tmp)
	return ffmpeg.Run(ctx, l.Tools().FFmpeg, nil, func(s float64) { progress(s / dur) }, args...)
}

// Wave شكل الصوت، واللحظات الحماسية المقترحة منه.
type Wave struct {
	Peaks      []float64   `json:"peaks"`
	Highlights []Highlight `json:"highlights"`
}

type Highlight struct {
	At    float64 `json:"at"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

func (l *Library) Wave(ctx context.Context, id string) (Wave, error) {
	c, err := l.Get(id)
	if err != nil {
		return Wave{}, err
	}
	w := Wave{Peaks: []float64{}, Highlights: []Highlight{}}
	if !c.Info.HasAudio {
		return w, nil
	}
	cache := l.cacheFile(c, ".wave.json")
	if b, err := os.ReadFile(cache); err == nil && json.Unmarshal(b, &w) == nil {
		return w, nil
	}
	const rate = 4000
	raw, err := ffmpeg.Output(ctx, l.Tools().FFmpeg, "-v", "error", "-nostdin", "-i", c.Path, "-map", "0:a:0",
		"-ac", "1", "-ar", fmt.Sprint(rate), "-f", "s16le", "pipe:1")
	if err != nil {
		return w, err
	}
	samples := make([]int16, len(raw)/2)
	binary.Read(bytes.NewReader(raw), binary.LittleEndian, samples)
	w = analyze(samples, rate)
	config.WriteJSON(cache, w)
	return w, nil
}

func analyze(s []int16, rate int) Wave {
	w := Wave{Peaks: []float64{}, Highlights: []Highlight{}}
	if len(s) == 0 {
		return w
	}
	const bars = 400
	for i := 0; i < bars; i++ {
		a, b := i*len(s)/bars, max((i+1)*len(s)/bars, i*len(s)/bars+1)
		m := 0.0
		for _, v := range s[a:min(b, len(s))] {
			m = max(m, math.Abs(float64(v)))
		}
		w.Peaks = append(w.Peaks, math.Round(m/32768*1000)/1000)
	}
	// طاقة الصوت كل ربع ثانية، بنعومة ثانية ونصف، مقارنة بالمستوى المعتاد للمقطع.
	step := rate / 4
	var db []float64
	for i := 0; i+step <= len(s); i += step {
		e := 0.0
		for _, v := range s[i : i+step] {
			f := float64(v) / 32768
			e += f * f
		}
		db = append(db, 10*math.Log10(e/float64(step)+1e-7))
	}
	if len(db) < 40 { // أقل من 10 ثواني ما يحتاج اقتراح
		return w
	}
	smooth := make([]float64, len(db))
	for i := range db {
		a, b := max(i-3, 0), min(i+4, len(db))
		for _, v := range db[a:b] {
			smooth[i] += v / float64(b-a)
		}
	}
	sorted := append([]float64(nil), smooth...)
	sort.Float64s(sorted)
	base := max(sorted[len(sorted)/2], -50)
	total := float64(len(s)) / float64(rate)
	used := make([]bool, len(smooth))
	for len(w.Highlights) < 3 {
		best := -1
		for i, v := range smooth {
			if !used[i] && v-base > 5 && (best < 0 || v > smooth[best]) {
				best = i
			}
		}
		if best < 0 {
			break
		}
		for i := max(best-32, 0); i < min(best+32, len(used)); i++ { // 8 ثواني حولها
			used[i] = true
		}
		at := (float64(best) + 0.5) / 4
		w.Highlights = append(w.Highlights, Highlight{At: at, Start: max(at-7, 0), End: min(at+4, total)})
	}
	sort.Slice(w.Highlights, func(i, j int) bool { return w.Highlights[i].At < w.Highlights[j].At })
	return w
}
