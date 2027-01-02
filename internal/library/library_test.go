package library

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"laqta/internal/ffmpeg"
)

func put(t *testing.T, path string, size int) string {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// حد المساحة ما يلمس فيديوهات المستخدم، وما يحسبها من الحد.
func TestEnforceOnlyOwnClips(t *testing.T) {
	dir := t.TempDir()
	mine := []string{put(t, filepath.Join(dir, "wedding.mp4"), 9000), put(t, filepath.Join(dir, "Family", "trip.mp4"), 9000)}
	l := New(func() string { return dir }, func() ffmpeg.Tools { return ffmpeg.Tools{} }, t.TempDir())
	var clips []string
	for i := range 3 {
		p := put(t, filepath.Join(dir, "Game", string(rune('a'+i))+".mp4"), 100)
		if _, err := l.AddKnown(p, KindReplay, nil, time.Now().Add(time.Duration(i-3)*time.Hour), ffmpeg.Info{Duration: 1}); err != nil {
			t.Fatal(err)
		}
		clips = append(clips, p)
	}
	if n := l.Enforce(300); n != 0 || l.Total() != 300 {
		t.Fatalf("under the limit: removed %d, total %d", n, l.Total())
	}
	if n := l.Enforce(200); n != 1 || exists(clips[0]) || !exists(clips[1]) {
		t.Fatalf("removed %d, want only the oldest clip", n)
	}
	l.Enforce(1)
	if !exists(clips[2]) {
		t.Fatal("newest clip removed")
	}
	for _, p := range mine {
		if !exists(p) {
			t.Fatalf("user video deleted: %s", p)
		}
	}
}

func TestReserve(t *testing.T) {
	want := filepath.Join(t.TempDir(), "a.mp4")
	a, b := reserve(want), reserve(want)
	if a != want || a == b {
		t.Fatalf("same name twice: %s %s", a, b)
	}
	Free(a)
	if got := Unique(want); got != want {
		t.Fatalf("not freed: %s", got)
	}
	Free(b)
}

// مسار ما ينفتح أصلًا لازم ما يعلّق البرنامج.
func TestUniqueReturnsOnError(t *testing.T) {
	file := put(t, filepath.Join(t.TempDir(), "file"), 1)
	done := make(chan bool)
	go func() { Unique(filepath.Join(file, "a.mp4")); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Unique never returned")
	}
}
