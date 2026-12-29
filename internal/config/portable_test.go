package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPortableSurvivesMove(t *testing.T) {
	old := portableRoot
	defer func() { portableRoot = old }()

	a := filepath.Join(t.TempDir(), "a")
	os.MkdirAll(filepath.Join(a, PortableData), 0o755)
	portableRoot = findPortable(filepath.Join(a, "Laqta.exe"))
	if portableRoot != a {
		t.Fatalf("not detected: %q", portableRoot)
	}
	path := filepath.Join(DataDir("normal"), "config.json")
	s := Open(path)
	if got := s.Get().ClipsDir; got != filepath.Join(a, "Clips") {
		t.Fatalf("default clips dir: %q", got)
	}
	if _, _, err := s.Update(func(c *Config) { c.FPS = 30 }); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), `"clipsDir": "Clips"`) {
		t.Fatalf("not stored relative: %s", b)
	}

	moved := filepath.Join(t.TempDir(), "b")
	if err := os.Rename(a, moved); err != nil {
		t.Fatal(err)
	}
	portableRoot = moved
	s = Open(filepath.Join(DataDir("normal"), "config.json"))
	if got := s.Get(); got.ClipsDir != filepath.Join(moved, "Clips") || got.FPS != 30 {
		t.Fatalf("after move: %q %d", got.ClipsDir, got.FPS)
	}

	outside := t.TempDir() // مجلد اختاره المستخدم برا البرنامج يبقى كامل
	s.Update(func(c *Config) { c.ClipsDir = outside })
	if got := Open(filepath.Join(moved, PortableData, "config.json")).Get().ClipsDir; got != outside {
		t.Fatalf("outside dir: %q", got)
	}
}

func TestNormalModeUntouched(t *testing.T) {
	old := portableRoot
	defer func() { portableRoot = old }()
	portableRoot = findPortable(filepath.Join(t.TempDir(), "Laqta.exe"))
	if portableRoot != "" || DataDir("normal") != "normal" {
		t.Fatal("portable without the folder")
	}
}

func TestPortableByName(t *testing.T) {
	dir := t.TempDir()
	if got := findPortable(filepath.Join(dir, "Laqta-Portable.exe")); got != dir {
		t.Fatalf("name not detected: %q", got)
	}
}
