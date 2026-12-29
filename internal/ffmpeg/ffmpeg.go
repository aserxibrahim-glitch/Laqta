// Package ffmpeg يدير محرك الفيديو FFmpeg: إيجاده، تحميله، وتشغيله.
package ffmpeg

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"laqta/internal/win"
)

// المصدر الأساسي: نسخة ثابتة ببصمة معروفة. الاحتياطي: آخر إصدار مع بصمته المنشورة.
const (
	pinnedURL    = "https://github.com/GyanD/codexffmpeg/releases/download/8.1.2/ffmpeg-8.1.2-essentials_build.zip"
	pinnedSHA    = "db580001caa24ac104c8cb856cd113a87b0a443f7bdf47d8c12b1d740584a2ec"
	latestURL    = "https://www.gyan.dev/ffmpeg/builds/ffmpeg-release-essentials.zip"
	latestSHAURL = latestURL + ".sha256"
)

type Tools struct{ FFmpeg, FFprobe string }

func (t Tools) OK() bool { return t.FFmpeg != "" && t.FFprobe != "" }

func exe(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// Find يبحث في مجلد البرنامج، ثم بجانب ملف التشغيل، ثم في PATH.
func Find(binDir string) Tools {
	dirs := []string{binDir}
	if self, err := os.Executable(); err == nil {
		dirs = append(dirs, filepath.Dir(self), filepath.Join(filepath.Dir(self), "bin"))
	}
	for _, d := range dirs {
		a, b := filepath.Join(d, exe("ffmpeg")), filepath.Join(d, exe("ffprobe"))
		if isFile(a) && isFile(b) {
			return Tools{a, b}
		}
	}
	if runtime.GOOS != "windows" { // بيئة التطوير فقط
		a, e1 := exec.LookPath("ffmpeg")
		b, e2 := exec.LookPath("ffprobe")
		if e1 == nil && e2 == nil {
			return Tools{a, b}
		}
	}
	return Tools{}
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular() && st.Size() > 0
}

// Download يحمّل FFmpeg ويتحقق من بصمته ثم يفكّه في binDir.
func Download(ctx context.Context, binDir string, progress func(done, total int64)) error {
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(binDir, "ffmpeg.zip.part")
	defer os.Remove(tmp)

	err := fetch(ctx, pinnedURL, tmp, pinnedSHA, progress)
	if err != nil && ctx.Err() == nil {
		var sha string
		sha, e2 := fetchText(ctx, latestSHAURL)
		if e2 != nil {
			return err
		}
		if f := strings.Fields(sha); len(f) > 0 && len(f[0]) == 64 {
			err = fetch(ctx, latestURL, tmp, strings.ToLower(f[0]), progress)
		}
	}
	if err != nil {
		return err
	}
	return unzip(tmp, binDir)
}

func fetchText(ctx context.Context, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return "", err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", fmt.Errorf("HTTP %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 4096))
	return string(b), err
}

func fetch(ctx context.Context, url, dst, sha string, progress func(done, total int64)) error {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", res.StatusCode)
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 256<<10)
	var done int64
	last := time.Now()
	for {
		n, rerr := res.Body.Read(buf)
		if n > 0 {
			if _, err := f.Write(buf[:n]); err != nil {
				return err
			}
			h.Write(buf[:n])
			done += int64(n)
			if time.Since(last) > 200*time.Millisecond {
				last = time.Now()
				progress(done, res.ContentLength)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	progress(done, done)
	if got := hex.EncodeToString(h.Sum(nil)); got != sha {
		return errors.New("بصمة الملف المحمّل غير مطابقة، انحذف الملف حفاظًا على جهازك")
	}
	return nil
}

func unzip(src, dst string) error {
	z, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer z.Close()
	found := 0
	for _, f := range z.File {
		base := f.Name[strings.LastIndex(f.Name, "/")+1:]
		if base != "ffmpeg.exe" && base != "ffprobe.exe" && base != "LICENSE" {
			continue
		}
		if err := extract(f, filepath.Join(dst, base)); err != nil {
			return err
		}
		if base != "LICENSE" {
			found++
		}
	}
	if found < 2 {
		return errors.New("ملف FFmpeg المحمّل ناقص")
	}
	return nil
}

func extract(f *zip.File, dst string) error {
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	tmp := dst + ".tmp"
	w, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, r)
	if e := w.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// Run يشغّل ffmpeg لمهمة قصيرة (قص، تجميع...) بأولوية منخفضة، ويرجع رسالة الخطأ لو فشل.
// Quick لشغلة خفيفة ينتظرها المستخدم (صورة مصغرة): أولوية عادية حتى ما تتأخر وراء اللعبة.
func Quick(ctx context.Context, bin string, args ...string) error {
	_, err := Output(ctx, bin, append([]string{"-hide_banner", "-loglevel", "error", "-y", "-nostdin", "-threads", "2"}, args...)...)
	return err
}

func Run(ctx context.Context, bin string, stdin io.Reader, onTime func(sec float64), args ...string) error {
	full := []string{"-hide_banner", "-loglevel", "error", "-y"}
	if stdin == nil {
		full = append(full, "-nostdin")
	}
	if onTime != nil {
		full = append(full, "-progress", "pipe:1", "-nostats")
	}
	cmd := exec.CommandContext(ctx, bin, append(full, args...)...)
	win.Background(cmd)
	cmd.Stdin = stdin
	var errb bytes.Buffer
	cmd.Stderr = &errb
	var out io.ReadCloser
	if onTime != nil {
		var err error
		if out, err = cmd.StdoutPipe(); err != nil {
			return err
		}
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	win.Adopt(cmd)
	if out != nil {
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			if v, ok := strings.CutPrefix(sc.Text(), "out_time_us="); ok {
				if us, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil && us >= 0 {
					onTime(float64(us) / 1e6)
				}
			}
		}
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%v: %s", err, Tail(errb.String(), 400))
	}
	return nil
}

// Output يشغّل الأداة ويرجع مخرجاتها كاملة.
func Output(ctx context.Context, bin string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	win.Hidden(cmd)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	win.Adopt(cmd)
	if err := cmd.Wait(); err != nil {
		return nil, fmt.Errorf("%v: %s", err, Tail(errb.String(), 400))
	}
	return out.Bytes(), nil
}

func Tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		s = strings.ToValidUTF8(s[len(s)-n:], "")
	}
	return s
}

// Info معلومات ملف فيديو.
type Info struct {
	Duration float64 `json:"duration"`
	Width    int     `json:"width"`
	Height   int     `json:"height"`
	FPS      float64 `json:"fps"`
	Codec    string  `json:"codec"`
	HasAudio bool    `json:"hasAudio"`
}

func Probe(ctx context.Context, bin, path string) (Info, error) {
	b, err := Output(ctx, bin, "-v", "error", "-show_entries",
		"stream=codec_type,codec_name,width,height,avg_frame_rate:format=duration", "-of", "json", path)
	if err != nil {
		return Info{}, err
	}
	var r struct {
		Streams []struct {
			Type string `json:"codec_type"`
			Name string `json:"codec_name"`
			W    int    `json:"width"`
			H    int    `json:"height"`
			Rate string `json:"avg_frame_rate"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return Info{}, err
	}
	var in Info
	in.Duration, _ = strconv.ParseFloat(r.Format.Duration, 64)
	for _, s := range r.Streams {
		switch s.Type {
		case "video":
			if in.Codec == "" {
				in.Codec, in.Width, in.Height = s.Name, s.W, s.H
				if a, b, ok := strings.Cut(s.Rate, "/"); ok {
					n, _ := strconv.ParseFloat(a, 64)
					d, _ := strconv.ParseFloat(b, 64)
					if d > 0 {
						in.FPS = n / d
					}
				}
			}
		case "audio":
			in.HasAudio = true
		}
	}
	if in.Codec == "" {
		return in, errors.New("الملف ما فيه فيديو")
	}
	return in, nil
}
