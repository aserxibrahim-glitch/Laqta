// Package capture محرك التسجيل: يلتقط الشاشة مرة واحدة ويقطّعها أجزاء ثانية بثانية،
// ومنها يطلع الريبلاي والتسجيل العادي بدون أي ترميز ثاني.
package capture

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"laqta/internal/config"
	"laqta/internal/ffmpeg"
	"laqta/internal/lang"
	"laqta/internal/win"
)

// Pipeline طريقة التقاط + ترميز واحدة.
type Pipeline struct {
	ID     string   `json:"id"`
	Label  string   `json:"label"`
	Source string   `json:"source"` // مصدر الفيديو بصيغة lavfi
	Enc    []string `json:"enc"`
	Codec  string   `json:"codec"`
	Kbps   int      `json:"kbps"`
}

// colorTag يكتب وصف الألوان الصحيح داخل الفيديو، وبدونه تطلع الصورة باهتة في بعض المشغلات.
const colorTag = ",setparams=range=tv:colorspace=bt709:color_primaries=bt709:color_trc=bt709"

func fake() bool { return os.Getenv("LAQTA_FAKE") != "" }

// OutputSize حجم الفيديو الناتج حسب الدقة المختارة (بدون تكبير).
func OutputSize(res string, w, h int) (int, int) {
	target := map[string]int{"1440": 1440, "1080": 1080, "720": 720}[res]
	if target == 0 || h <= target {
		return w &^ 1, h &^ 1
	}
	return (w*target/h + 1) &^ 1, target
}

// Bitrate بالكيلوبت حسب الجودة والدقة والفريمات.
func Bitrate(c config.Config, codec string, w, h int) int {
	if c.Quality == "custom" {
		return c.BitrateMbps * 1000
	}
	bpp := map[string]float64{"low": 0.045, "medium": 0.07, "high": 0.10, "ultra": 0.16}[c.Quality]
	fps := float64(c.FPS)
	if fps > 60 {
		fps = 60 + (fps-60)/2
	}
	k := float64(w*h) * fps * bpp / 1000
	switch codec {
	case "hevc":
		k *= 0.7
	case "av1":
		k *= 0.6
	}
	return max(int(k), 1500)
}

// Pipelines كل الطرق الممكنة من الأخف للأثقل. نجربها بالترتيب ونستخدم أول وحدة تشتغل.
func Pipelines(c config.Config, m win.Monitor, gpus []win.GPU) []Pipeline {
	w, h := OutputSize(c.Resolution, m.W, m.H)
	scaled := w != m.W&^1 || h != m.H&^1
	cursor := 0
	if c.Cursor {
		cursor = 1
	}

	if fake() {
		src := fmt.Sprintf("testsrc2=s=%dx%d:r=%d,realtime,settb=1/1000000,setpts=RTCTIME,drawbox=enable='lt(mod(t,2),0.1)':c=white:t=fill,setpts=PTS-STARTPTS,format=yuv420p", w, h, c.FPS)
		p := encoder("x264", "h264", c, w, h)
		p.Source, p.ID, p.Label = src, "fake", "x264 (test)"
		heavy := p
		heavy.ID, heavy.Label = "fake-heavy", "x264 (heavy test)"
		switch b, _ := os.ReadFile(filepath.Join(os.Getenv("LAQTA_DATA"), "screen.txt")); string(b) { // يقلد مشاكل الشاشة
		case "denied":
			p.Source = "Desktop duplication access denied"
			heavy.Source = p.Source
		case "broken":
			p.Source = "nosuchsource"
		}
		return []Pipeline{p, heavy}
	}

	dda := fmt.Sprintf("ddagrab=output_idx=%d:framerate=%d:draw_mouse=%d", m.Output, c.FPS, cursor)
	wgc := fmt.Sprintf("gfxcapture=hmonitor=%d:capture_cursor=%d:max_framerate=%d:width=%d:height=%d:resize_mode=scale_aspect,fps=%d",
		m.Handle, cursor, c.FPS, w, h, c.FPS)

	// مصادر تبقى داخل كرت الشاشة (بدون نسخ للذاكرة).
	type source struct{ id, s string }
	var gpu []source
	if m.Adapter == 0 { // ddagrab يشتغل على الكرت الأول فقط
		if !scaled {
			gpu = append(gpu, source{"dda", dda})
		} else {
			gpu = append(gpu,
				source{"dda-scale", fmt.Sprintf("%s,scale_d3d11=width=%d:height=%d:format=nv12%s", dda, w, h, colorTag)})
		}
	}
	gpu = append(gpu, source{"wgc", wgc})

	// احتياطي: ننزّل الصورة للذاكرة ونصغّرها بالمعالج.
	scaleCPU := fmt.Sprintf("scale=%d:%d:flags=fast_bilinear:out_range=tv:out_color_matrix=bt709,format=nv12%s", w, h, colorTag)
	var cpu []source
	if m.Adapter == 0 {
		cpu = append(cpu, source{"dda-cpu", dda + ",hwdownload,format=bgra," + scaleCPU})
	}
	cpu = append(cpu, source{"wgc-cpu", wgc + ",hwdownload,format=bgra," + scaleCPU})

	vendor := uint32(0)
	if m.Adapter < len(gpus) {
		vendor = gpus[m.Adapter].Vendor
	}
	var list []Pipeline
	add := func(enc, codec string, src source, s string) {
		p := encoder(enc, codec, c, w, h)
		p.Source, p.ID = s, enc+"-"+codec+"-"+src.id
		list = append(list, p)
	}
	codecs := []string{c.Codec}
	if c.Codec != "h264" {
		codecs = append(codecs, "h264") // لو الكرت ما يدعم الترميز المختار
	}
	native := map[uint32]string{win.VendorNVIDIA: "nvenc", win.VendorAMD: "amf", win.VendorIntel: "qsv"}
	for _, codec := range codecs {
		if e := native[vendor]; e == "qsv" {
			// معالج الصور في Intel يصغّر ويحوّل الألوان بنفسه، فنعطيه الصورة الأصلية مباشرة.
			src := []source{{"wgc", wgc}}
			if m.Adapter == 0 {
				src = append([]source{{"dda", dda}}, src...)
			}
			for _, s := range src {
				full := ":out_range=tv:out_color_matrix=bt709"
				vpp := fmt.Sprintf("%s,hwmap=derive_device=qsv,vpp_qsv=w=%d:h=%d:format=nv12", s.s, w, h)
				// scale_mode=low_power: تحويل الألوان في معالج الفيديو الثابت، نفس الصورة بحمل أقل.
				if codec == "h264" && c.GPUSaver && c.Quality != "custom" {
					add("qsvlp", codec, s, vpp+full+":scale_mode=low_power"+colorTag)
				}
				add(e, codec, source{id: s.id + "-lpvpp"}, vpp+full+":scale_mode=low_power"+colorTag)
				add(e, codec, s, vpp+full+colorTag)
				add(e, codec, source{id: s.id + "-basic"}, vpp+colorTag)
			}
		} else if e != "" {
			for _, s := range gpu {
				add(e, codec, s, s.s)
			}
		}
		// أي كرت ثاني موجود في الجهاز
		tried := map[string]bool{}
		for _, g := range append([]win.GPU{{Vendor: vendor}}, gpus...) {
			if e := native[g.Vendor]; e != "" && !tried[e] {
				tried[e] = true
				add(e, codec, cpu[0], cpu[0].s)
			}
		}
		if codec != "av1" {
			add("mf", codec, cpu[0], cpu[0].s)
		}
	}
	for _, s := range cpu {
		add("x264", "h264", s, s.s)
	}
	if c.Encoder != "auto" { // اختيار المستخدم أول، والباقي احتياط
		want := map[string]string{"cpu": "x264"}[c.Encoder]
		if want == "" {
			want = c.Encoder
		}
		sort.SliceStable(list, func(i, j int) bool {
			return strings.HasPrefix(list[i].ID, want) && !strings.HasPrefix(list[j].ID, want)
		})
	}
	return list
}

func encoder(kind, codec string, c config.Config, w, h int) Pipeline {
	kb := Bitrate(c, codec, w, h)
	if kind == "qsvlp" {
		kb = kb * 14 / 10
	}
	k := func(v int) string { return fmt.Sprintf("%dk", v) }
	rate := []string{"-b:v", k(kb), "-maxrate", k(kb * 3 / 2), "-bufsize", k(kb * 2)}
	g := []string{"-g", fmt.Sprint(c.FPS), "-force_key_frames", "expr:gte(t,n_forced)"}
	name := map[string]string{"h264": "H.264", "hevc": "HEVC", "av1": "AV1"}[codec]
	p := Pipeline{Codec: codec, Kbps: kb}
	var a []string
	switch kind {
	case "nvenc":
		p.Label = "NVIDIA NVENC · " + name
		a = []string{"-c:v", codec + "_nvenc", "-preset", "p4", "-tune", "hq", "-rc", "vbr", "-forced-idr", "1", "-spatial-aq", "1"}
		if codec == "h264" {
			a = append(a, "-profile:v", "high", "-bf", "2")
		}
	case "amf":
		p.Label = "AMD AMF · " + name
		a = []string{"-c:v", codec + "_amf", "-usage", "transcoding", "-quality", "balanced", "-rc", "vbr_peak", "-forced_idr", "1"}
	case "qsv":
		p.Label = "Intel QuickSync · " + name
		a = []string{"-c:v", codec + "_qsv", "-preset", "faster", "-forced_idr", "1"}
	case "qsvlp":
		// الدائرة المخصصة للفيديو في Intel بدل محرك الرسم: نص الحمل تقريبًا. جودتها أقل بنفس
		// البتريت، ومقاسة بـ VMAF و SSIM على RTX 5060 Laptop / Intel: زيادة 40% تعادلها أو تفوقها.
		p.Label = "Intel QuickSync · " + name
		a = []string{"-c:v", codec + "_qsv", "-preset", "medium", "-low_power", "1", "-forced_idr", "1"}
	case "mf":
		p.Label = "Media Foundation · " + name
		a = []string{"-c:v", codec + "_mf", "-hw_encoding", "1", "-rate_control", "cbr"}
	default:
		p.Label = "المعالج · x264"
		a = []string{"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p"}
	}
	a = append(a, rate...)
	a = append(a, g...)
	if codec == "hevc" {
		a = append(a, "-tag:v", "hvc1")
	}
	p.Enc = a
	return p
}

// test يشغّل الطريقة ثانيتين ونصف بنفس إعدادات التسجيل الحقيقي، ويتأكد إن الأجزاء تطلع فعلًا.
func (p Pipeline) test(ctx context.Context, bin, dir string, fps int) error {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	args := append([]string{"-hide_banner", "-loglevel", "error", "-nostdin"}, videoInput(p, time.Now())...)
	args = append(args, p.Enc...)
	args = append(args, "-frames:v", fmt.Sprint(fps*5/2)) // عدد فريمات وليس وقت، لأن بعض الكروت تتأخر وهي تصحى
	args = append(args, segmentOutput(fps)...)
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	win.Background(cmd)
	var errb strings.Builder
	cmd.Stderr = &errb
	if err := cmd.Start(); err != nil {
		return err
	}
	win.Adopt(cmd)
	err := cmd.Wait()
	if ctx.Err() != nil {
		return fmt.Errorf(lang.T("%s: انتهى الوقت بدون نتيجة"), p.ID)
	}
	if err != nil {
		return fmt.Errorf("%s: %s", p.ID, ffmpeg.Tail(errb.String(), 1500))
	}
	if _, err := os.Stat(filepath.Join(dir, segName(1))); err != nil {
		return fmt.Errorf(lang.T("%s: ما قطّع الأجزاء. %s"), p.ID, ffmpeg.Tail(errb.String(), 200))
	}
	return nil
}

func videoInput(p Pipeline, zero time.Time) []string {
	return []string{"-copyts", "-fpsprobesize", "0", "-analyzeduration", "0", "-thread_queue_size", "16", "-f", "lavfi",
		"-i", p.Source + fmt.Sprintf(",settb=1/1000000,setpts=PTS-STARTPTS+RTCSTART-%d", zero.UnixMicro())}
}

func segmentOutput(fps int) []string {
	return []string{"-r", fmt.Sprint(fps), "-fps_mode", "cfr",
		"-f", "hls", "-hls_time", "1", "-hls_segment_type", "fmp4", "-hls_flags", "temp_file+independent_segments",
		"-hls_list_size", "3", "-hls_fmp4_init_filename", initName, "-hls_segment_filename", "s%07d.m4s", "live.m3u8"}
}
