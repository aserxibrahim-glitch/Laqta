package capture

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"laqta/internal/ffmpeg"
)

// segments يسجّل بنفس مخرجات البرنامج: وميض أبيض مع صفارة كل ثانيتين عشان نقيس التزامن.
func segments(t *testing.T, dir string, secs float64, from int, enc ...string) []Segment {
	t.Helper()
	os.MkdirAll(dir, 0o755)
	args := []string{"-v", "error", "-copyts",
		"-f", "lavfi", "-i", "testsrc2=s=640x360:r=60,drawbox=enable='lt(mod(t,2),0.1)':c=white:t=fill,format=yuv420p,setpts=PTS+0.37/TB",
		"-itsoffset", "0.37", "-f", "lavfi", "-i", "aevalsrc='if(lt(mod(t,2),0.1),0.5*sin(2*PI*1000*t),0)':s=48000:c=stereo",
		"-map", "0:v", "-map", "1:a", "-t", fmt.Sprint(secs + 0.37), "-c:a", "aac", "-b:a", "192k"}
	args = append(append(args, enc...), "-g", "60", "-force_key_frames", "expr:gte(t,n_forced)")
	cmd := exec.Command("ffmpeg", append(args, segmentOutput(60)...)...)
	cmd.Dir = dir
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("ffmpeg: %v %s", err, b)
	}
	var s []Segment
	for i := from; ; i++ {
		p := filepath.Join(dir, segName(i))
		if _, err := os.Stat(p); err != nil {
			return s
		}
		s = append(s, Segment{Path: p})
	}
}

func packets(t *testing.T, path, stream string) (out []float64) {
	b, err := exec.Command("ffprobe", "-v", "error", "-select_streams", stream, "-show_entries", "packet=pts_time", "-of", "csv=p=0", path).CombinedOutput()
	if err != nil {
		t.Fatalf("ffprobe %v %s", err, b)
	}
	for _, l := range strings.Fields(string(b)) {
		if v, err := strconv.ParseFloat(strings.Trim(l, ","), 64); err == nil {
			out = append(out, v)
		}
	}
	return
}

func decode(t *testing.T, path string) string {
	b, err := exec.Command("ffmpeg", "-v", "warning", "-i", path, "-map", "0:v", "-fps_mode", "passthrough", "-f", "md5", "-").CombinedOutput()
	if err != nil || strings.Count(strings.TrimSpace(string(b)), "\n") > 0 {
		t.Errorf("decode %v %s", err, b)
	}
	return string(b)
}

// syncOffset أكبر فرق بين الوميض والصفارة بالثواني.
func syncOffset(t *testing.T, path string) (worst float64, n int) {
	b, _ := exec.Command("ffmpeg", "-i", path, "-vf", "negate,blackdetect=d=0.05:pix_th=0.12:pic_th=0.95", "-af", "silencedetect=n=-30dB:d=0.5", "-f", "null", "-").CombinedOutput()
	var flash, beep []float64
	grab := func(l, key string) (float64, bool) {
		_, r, ok := strings.Cut(l, key)
		if !ok {
			return 0, false
		}
		v, err := strconv.ParseFloat(strings.Fields(strings.TrimSpace(r))[0], 64)
		return v, err == nil
	}
	for _, l := range strings.FieldsFunc(string(b), func(r rune) bool { return r == '\n' || r == '\r' }) {
		if v, ok := grab(l, "black_start:"); ok {
			flash = append(flash, v)
		}
		if v, ok := grab(l, "silence_end:"); ok {
			beep = append(beep, v)
		}
	}
	for _, x := range beep {
		best := math.Inf(1)
		for _, y := range flash {
			if math.Abs(x-y) < math.Abs(best) {
				best = x - y
			}
		}
		if math.Abs(best) < 0.5 {
			worst = max(worst, math.Abs(best))
			n++
		}
	}
	return
}

func TestJoinMP4(t *testing.T) {
	for name, enc := range map[string][]string{
		"x264": {"-c:v", "libx264", "-preset", "ultrafast"},
		"bf2":  {"-c:v", "libx264", "-preset", "veryfast", "-bf", "2"},
		"hevc": {"-c:v", "libx265", "-preset", "ultrafast", "-x265-params", "log-level=error:open-gop=0", "-tag:v", "hvc1"},
		"av1":  {"-c:v", "libsvtav1", "-preset", "12"},
	} {
		t.Run(name, func(t *testing.T) {
			d := t.TempDir()
			a := segments(t, filepath.Join(d, "a"), 9, 2, enc...)
			got, want := filepath.Join(d, "got.mp4"), filepath.Join(d, "want.mp4")
			info, err := joinMP4([][]Segment{a}, got)
			if err != nil {
				t.Fatal(err)
			}
			tools := ffmpeg.Tools{FFmpeg: "ffmpeg", FFprobe: "ffprobe"}
			if err := remuxPart(context.Background(), tools, [][]Segment{a}, want); err != nil {
				t.Fatal(err)
			}
			if x, y := decode(t, got), decode(t, want); x != y {
				t.Errorf("picture differs from ffmpeg")
			}
			pr, _ := ffmpeg.Probe(context.Background(), "ffprobe", got)
			if pr.Codec != info.Codec || pr.Width != info.Width || pr.Height != info.Height || math.Abs(pr.Duration-info.Duration) > 0.05 || math.Abs(pr.FPS-info.FPS) > 0.5 || !pr.HasAudio {
				t.Errorf("info %+v probe %+v", info, pr)
			}
			for _, s := range []string{"v", "a"} {
				x, y := packets(t, got, s), packets(t, want, s)
				t.Logf("%s: %d packets (ffmpeg %d), first %.4f (%.4f)", s, len(x), len(y), x[0], y[0])
			}
			off, n := syncOffset(t, got)
			ref, _ := syncOffset(t, want)
			t.Logf("sync %.4f over %d (ffmpeg %.4f) info %+v", off, n, ref, info)
			if n < 2 || off > 0.03 {
				t.Errorf("out of sync: %.3f over %d", off, n)
			}
			// تشغيلين مختلفين (مثل لما تفتح لعبة وتتغير الشاشة) في ملف واحد
			b := segments(t, filepath.Join(d, "b"), 7, 1, enc...)
			if info, err = joinMP4([][]Segment{a, b, a[1:]}, got); err != nil {
				t.Fatal(err)
			}
			decode(t, got)
			off, n = syncOffset(t, got)
			t.Logf("3 runs: sync %.4f over %d, %+v, v %d a %d", off, n, info, len(packets(t, got, "v")), len(packets(t, got, "a")))
			if n < 5 || off > 0.03 {
				t.Errorf("3 runs out of sync: %.3f over %d", off, n)
			}
			// جزء ناقص ما يطيح البرنامج
			os.Truncate(a[1].Path, 700)
			if _, err := joinMP4([][]Segment{a}, got); err == nil {
				t.Errorf("truncated segment accepted")
			}
		})
	}
}
