package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func open(t *testing.T, body string) *Store {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return Open(p)
}

// إعدادات قديمة بمدة وحدة تبقى مثل ما هي، بدون اختصارات زيادة.
func TestReplaysFromOldConfig(t *testing.T) {
	c := open(t, `{"replaySeconds":300,"hotkeys":{"save":"Alt+F8","record":"Alt+F11"}}`).Get()
	if len(c.Replays) != 1 || c.Replays[0] != (Replay{ID: KeySave, Seconds: 300}) || c.ReplaySeconds != 300 || len(c.Hotkeys) != 6 {
		t.Fatalf("%+v %v", c.Replays, c.Hotkeys)
	}
	if c.Hotkeys[KeyMic] != "" { // Alt+F11 اختاره المستخدم لشيء ثاني
		t.Fatalf("stole a user shortcut: %v", c.Hotkeys)
	}
	if !c.DesktopSaver {
		t.Fatal("desktop saver should be on by default")
	}
}

func TestReplaysEdit(t *testing.T) {
	s := open(t, `{}`)
	patch := func(raw string) Config {
		_, now, err := s.Update(func(c *Config) { json.Unmarshal([]byte(raw), c) })
		if err != nil {
			t.Fatal(err)
		}
		return now
	}
	c := patch(`{"replays":[{"id":"save","seconds":15,"after":10,"copy":true},{"id":"save4","seconds":600},{"id":"bad","seconds":900},{"id":"save51","seconds":900},{"id":"save4","seconds":900}],"hotkeys":{"save4":"Alt+1"}}`)
	if len(c.Replays) != 2 || c.ReplaySeconds != 600 || c.Hotkeys["save4"] != "Alt+1" {
		t.Fatalf("%+v %v", c.Replays, c.Hotkeys)
	}
	if _, ok := c.Hotkeys["save2"]; ok {
		t.Fatal("removed slot still holds its shortcut")
	}
	c = patch(`{"replays":[{"id":"save","seconds":0,"after":0,"copy":false}]}`)
	if len(c.Replays) != 1 || c.Replays[0].After != 0 || c.ReplaySeconds != 300 {
		t.Fatalf("%+v %d", c.Replays, c.ReplaySeconds)
	}
	if _, ok := c.Hotkeys["save4"]; ok {
		t.Fatal("removed slot still holds its shortcut")
	}
	c = patch(`{"replays":[]}`)
	if len(c.Replays) != 1 || c.Replays[0].ID != KeySave || c.ReplaySeconds != 30 {
		t.Fatalf("main replay must stay: %+v", c.Replays)
	}
}
