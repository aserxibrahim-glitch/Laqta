package events

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestSource(t *testing.T) {
	for p, want := range map[string]string{
		`C:\Riot Games\League of Legends\Game\League of Legends.exe`:                         "lol",
		`D:\Steam\steamapps\common\Counter-Strike Global Offensive\game\bin\win64\cs2.exe`:   "cs2",
		`C:\Program Files (x86)\Steam\steamapps\common\Path of Exile 2\PathOfExileSteam.exe`: "poe",
		`C:\x\Rematch.exe`: "", "": "",
	} {
		if got := Source(p); got != want {
			t.Errorf("%s: %q want %q", p, got, want)
		}
	}
}

func TestStreak(t *testing.T) {
	z := time.Now()
	at := func(s float64) time.Time { return z.Add(time.Duration(s * float64(time.Second))) }
	var s streak
	s.kill(at(0), 1)
	s.kill(at(6), 1)
	if s.due(at(20), 3) {
		t.Fatal("two kills are not three")
	}
	s.kill(at(30), 1) // بعيدة، تتابع جديد
	s.kill(at(33), 1)
	s.kill(at(38), 1)
	if s.due(at(41), 3) {
		t.Fatal("too early, more may come")
	}
	if !s.due(at(43.1), 3) || s.n != 3 || s.last.Sub(s.first) != 8*time.Second {
		t.Fatalf("triple missed: %+v", s)
	}
	if s.due(at(44), 3) {
		t.Fatal("saved twice")
	}
	s.kill(at(45), 1) // رابعة بعد الحفظ: تتابع أكبر، ينحفظ مرة ثانية
	if !s.due(at(51), 3) || s.n != 4 {
		t.Fatalf("quadra: %+v", s)
	}
	if s.due(at(99), 0) {
		t.Fatal("0 means off")
	}
}

func TestExile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "Client.txt")
	line := func(s string) string {
		return "2025/11/15 20:24:16 35688156 cff945bb [INFO Client 23072] " + s + "\r\n"
	}
	os.WriteFile(p, []byte(line(": Old has been slain.")), 0o644)
	e := newExile(p)
	poll := func() int { _, d := e.poll(context.Background()); return d }
	if poll() != 0 {
		t.Fatal("old lines must not count")
	}
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o644)
	defer f.Close()
	fmt.Fprint(f, line("#Troll: Hero has been slain."), line("@From Troll: : Hero has been slain."), line(": Hero (Monk) is now level 9"))
	if poll() != 0 {
		t.Fatal("chat counted as a death")
	}
	l := line(": Hero has been slain.")
	fmt.Fprint(f, l[:60]) // السطر ينكتب على دفعتين
	if poll() != 0 {
		t.Fatal("half a line")
	}
	fmt.Fprint(f, l[60:])
	if poll() != 1 || poll() != 0 {
		t.Fatal("death missed or repeated")
	}
	os.WriteFile(p, []byte(l), 0o644)
	if poll() != 1 {
		t.Fatal("truncated log")
	}
}

func TestCounter(t *testing.T) {
	c := &counter{token: "t"}
	send := func(token, who string, k, d int) (int, int) {
		c.update([]byte(fmt.Sprintf(`{"provider":{"name":"Counter-Strike: Global Offensive","steamid":"me"},"player":{"steamid":"%s","match_stats":{"kills":%d,"assists":1,"deaths":%d,"mvps":0,"score":4}},"auth":{"token":"%s"}}`, who, k, d, token)))
		return c.poll(context.Background())
	}
	for i, x := range []struct {
		tok, who     string
		k, d, wk, wd int
	}{
		{"t", "me", 7, 2, 0, 0}, {"t", "me", 8, 2, 1, 0}, {"t", "me", 10, 2, 2, 0}, {"bad", "me", 20, 2, 0, 0},
		{"t", "friend", 25, 9, 0, 0}, {"t", "me", 10, 3, 0, 1}, {"t", "me", 0, 0, 0, 0}, {"t", "me", 1, 0, 1, 0},
	} {
		if k, d := send(x.tok, x.who, x.k, x.d); k != x.wk || d != x.wd {
			t.Errorf("step %d: %d/%d want %d/%d", i, k, d, x.wk, x.wd)
		}
	}
}

// المسار كامل: ملف الإعداد ينكتب مرة، والبيانات توصل بالشبكة، واللحظة تطلع.
func TestCounterEndToEnd(t *testing.T) {
	root := t.TempDir()
	bin, cfg, data := filepath.Join(root, "game/bin/win64"), filepath.Join(root, "game/csgo/cfg"), filepath.Join(root, "data")
	for _, d := range []string{bin, cfg, data} {
		os.MkdirAll(d, 0o755)
	}
	var mu sync.Mutex
	var got []Moment
	setups := 0
	w := &Watcher{Data: data, tick: 50 * time.Millisecond,
		Options:  func() Options { return Options{On: true, Kills: 2, Deaths: true} },
		Game:     func() (string, string) { return "Counter-Strike 2", filepath.Join(bin, "cs2.exe") },
		OnMoment: func(m Moment) { mu.Lock(); got = append(got, m); mu.Unlock() },
		OnSetup:  func(string) { setups++ }}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go w.Run(ctx)
	time.Sleep(300 * time.Millisecond)
	b, err := os.ReadFile(filepath.Join(cfg, "gamestate_integration_laqta.cfg"))
	token, _ := os.ReadFile(filepath.Join(data, "gsi-token"))
	if err != nil || !bytes.Contains(b, token) || setups != 1 {
		t.Fatalf("cfg: %v %d\n%s", err, setups, b)
	}
	for _, k := range []int{0, 1, 2} {
		body := fmt.Sprintf(`{"provider":{"steamid":"1"},"player":{"steamid":"1","match_stats":{"kills":%d,"deaths":0}},"auth":{"token":"%s"}}`, k, token)
		if _, err := http.Post(fmt.Sprintf("http://127.0.0.1:%d/", gsiPort), "application/json", bytes.NewReader([]byte(body))); err != nil {
			t.Fatal(err)
		}
		time.Sleep(300 * time.Millisecond)
	}
	time.Sleep(quiet + 300*time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || got[0].Kills != 2 || got[0].Death {
		t.Fatalf("moments: %+v", got)
	}
}

func TestLeague(t *testing.T) {
	events, up := `{"Events":[{"EventID":0,"EventName":"GameStart","EventTime":0.05},{"EventID":1,"EventName":"ChampionKill","KillerName":"Me","VictimName":"X"}]}`, true
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case !up:
			http.Error(w, "{}", 404)
		case r.URL.Path == "/activeplayername":
			fmt.Fprint(w, `"Me#EUW"`)
		default:
			fmt.Fprint(w, events)
		}
	}))
	defer s.Close()
	l := newLeague(s.URL + "/")
	want := func(k, d int) {
		t.Helper()
		if a, b := l.poll(context.Background()); a != k || b != d {
			t.Fatalf("%d/%d want %d/%d", a, b, k, d)
		}
	}
	want(0, 0) // القديم ما ينحسب
	events = `{"Events":[{"EventID":1,"EventName":"ChampionKill","KillerName":"Me","VictimName":"X"},{"EventID":2,"EventName":"ChampionKill","KillerName":"Me","VictimName":"Y"},{"EventID":3,"EventName":"Multikill","KillerName":"Me","KillStreak":2},{"EventID":4,"EventName":"ChampionKill","KillerName":"Z","VictimName":"Me"}]}`
	want(1, 1)
	want(0, 0)
	events = `{"Events":[{"EventID":0,"EventName":"GameStart"}]}` // مباراة جديدة
	want(0, 0)
	events = `{"Events":[{"EventID":0,"EventName":"GameStart"},{"EventID":1,"EventName":"ChampionKill","KillerName":"Me","VictimName":"X"}]}`
	want(1, 0)
}
