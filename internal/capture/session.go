package capture

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"laqta/internal/audio"
	"laqta/internal/config"
	"laqta/internal/win"
)

// Segment جزء فيديو مدته ثانية تقريبًا.
type Segment struct {
	Path string
	End  time.Time
	Dur  time.Duration
	sess *session
}

func (s Segment) Start() time.Time { return s.End.Add(-s.Dur) }

// session تشغيل واحد متواصل لـ FFmpeg، أجزاؤه تلتصق ببعض بدون أي فراغ.
type session struct {
	id      string
	dir     string
	sig     string
	pipe    Pipeline
	started time.Time
	mixer   *audio.Mixer // nil لو كل الصوت مقفل

	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stderr *tailBuffer
	cancel context.CancelFunc
	done   chan struct{}
	err    error

	next int
	last time.Time
}

const initName = "init.mp4"

func segName(i int) string { return fmt.Sprintf("s%07d.m4s", i) }

func startSession(bin, bufDir, sig string, p Pipeline, c config.Config) (*session, error) {
	// لحظة الصفر المشتركة: الصورة والصوت كلهم توقيتهم محسوب منها على ساعة الجهاز،
	// فيطلعون متزامنين مهما طول FFmpeg وهو يفتح.
	now := time.Now()
	s := &session{id: now.Format("20060102-150405.000"), sig: sig, pipe: p, started: now,
		stderr: &tailBuffer{max: 4000}, done: make(chan struct{})}
	s.dir = filepath.Join(bufDir, s.id)
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel

	args := append([]string{"-hide_banner", "-loglevel", "warning", "-nostats"}, videoInput(p, now)...)

	var ln net.Listener
	if c.SystemAudio || c.Mic {
		var err error
		if ln, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			cancel()
			return nil, err
		}
		// الصورة تتأخر حوالي فريم ونصف (وقت الالتقاط + تثبيت الفريمات)، فنأخر الصوت معها.
		offset := 0.030 + 1.5/float64(c.FPS) + float64(c.AudioOffsetMs)/1000
		args = append(args, "-itsoffset", fmt.Sprintf("%.3f", offset),
			"-f", "s16le", "-ar", fmt.Sprint(audio.Rate), "-ac", fmt.Sprint(audio.Channels),
			"-probesize", "32", "-analyzeduration", "0", "-thread_queue_size", "1024",
			"-i", "tcp://"+ln.Addr().String(), "-map", "0:v", "-map", "1:a", "-c:a", "aac", "-b:a", "192k")
	}
	args = append(args, p.Enc...)
	args = append(args, segmentOutput(c.FPS)...)

	s.cmd = exec.Command(bin, args...)
	s.cmd.Dir = s.dir
	win.Realtime(s.cmd)
	s.cmd.Stderr = s.stderr
	stdin, err := s.cmd.StdinPipe()
	if err == nil {
		s.stdin = stdin
		err = s.cmd.Start()
	}
	if err != nil {
		cancel()
		if ln != nil {
			ln.Close()
		}
		return nil, err
	}
	win.Adopt(s.cmd)

	if ln != nil {
		s.mixer = audio.NewMixer(now)
		s.mixer.Set(levels(c))
		go s.mixer.Run(ctx)
		go func() {
			<-ctx.Done()
			ln.Close()
		}()
		go func() {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			defer conn.Close()
			s.mixer.Pump(ctx, conn)
		}()
	}
	go func() {
		s.err = s.cmd.Wait()
		cancel()
		close(s.done)
	}()
	return s, nil
}

func levels(c config.Config) audio.Levels {
	return audio.Levels{System: c.SystemAudio, SystemVolume: c.SystemVolume, VoiceVolume: c.VoiceVolume,
		Mic: c.Mic, MicVolume: c.MicVolume, MicDevice: c.MicDevice}
}

func (s *session) exited() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

// stop إيقاف نظيف يحفظ آخر جزء، ولو علّق أكثر من 4 ثواني نقفله بالقوة.
func (s *session) stop() {
	if s.exited() {
		return
	}
	io.WriteString(s.stdin, "q\n")
	select {
	case <-s.done:
	case <-time.After(4 * time.Second):
		s.cmd.Process.Kill()
		<-s.done
	}
}

// poll يرجع الأجزاء الجديدة المكتملة (FFmpeg يسمي الملف باسمه النهائي بعد اكتماله فقط).
func (s *session) poll() []Segment {
	var out []Segment
	for {
		p := filepath.Join(s.dir, segName(s.next))
		st, err := os.Stat(p)
		if err != nil {
			return out
		}
		end := st.ModTime()
		if now := time.Now(); now.Sub(end) > 2*time.Second || end.After(now) {
			end = now
		}
		dur := time.Second
		if !s.last.IsZero() && end.After(s.last) {
			dur = min(end.Sub(s.last), 5*time.Second)
		}
		s.last = end
		s.next++
		out = append(out, Segment{Path: p, End: end, Dur: dur, sess: s})
	}
}

type tailBuffer struct {
	mu  sync.Mutex
	b   bytes.Buffer
	max int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b.Write(p)
	if over := t.b.Len() - t.max; over > 0 {
		t.b.Next(over)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	var keep []string
	for _, l := range strings.Split(t.b.String(), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.Contains(l, "Guessed Channel Layout") {
			keep = append(keep, l)
		}
	}
	return strings.Join(keep, "\n")
}
