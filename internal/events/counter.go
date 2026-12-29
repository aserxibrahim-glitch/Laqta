package events

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// منفذ ثابت لأنه مكتوب في ملف إعداد اللعبة.
const gsiPort = 28573

// counter يستقبل حالة اللاعب من Counter-Strike 2. اللعبة هي اللي ترسل، لنفس الجهاز فقط.
type counter struct {
	srv    *http.Server
	token  string
	mu     sync.Mutex
	seen   bool
	k, d   int // آخر قراءة
	nk, nd int // الجديد من آخر poll
}

func gsiConfig(token string) string {
	return fmt.Sprintf(`"Laqta"
{
	"uri" "http://127.0.0.1:%d/"
	"timeout" "2.0"
	"buffer" "0.1"
	"throttle" "0.2"
	"heartbeat" "30.0"
	"auth"
	{
		"token" "%s"
	}
	"data"
	{
		"provider" "1"
		"map" "1"
		"player_id" "1"
		"player_match_stats" "1"
	}
}
`, gsiPort, token)
}

func gsiToken(data string) (string, error) {
	p := filepath.Join(data, "gsi-token")
	if b, err := os.ReadFile(p); err == nil && len(b) == 32 {
		return string(b), nil
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	t := hex.EncodeToString(b)
	return t, os.WriteFile(p, []byte(t), 0o600)
}

func newCounter(cfgDir, data string, setup func(string)) (feed, error) {
	token, err := gsiToken(data)
	if err != nil {
		return nil, err
	}
	if st, err := os.Stat(cfgDir); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("cfg folder not found: %s", cfgDir)
	}
	file, want := filepath.Join(cfgDir, "gamestate_integration_laqta.cfg"), gsiConfig(token)
	if b, _ := os.ReadFile(file); string(b) != want {
		if err := os.WriteFile(file, []byte(want), 0o644); err != nil {
			return nil, err
		}
		if setup != nil {
			setup("Counter-Strike 2") // اللعبة تقرأ الملف وهي تفتح فقط
		}
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", gsiPort))
	if err != nil {
		return nil, err
	}
	c := &counter{token: token}
	c.srv = &http.Server{Handler: c, ReadHeaderTimeout: 5 * time.Second}
	go c.srv.Serve(ln)
	return c, nil
}

func (c *counter) close() { c.srv.Close() }

func (c *counter) poll(context.Context) (kills, deaths int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	kills, deaths = c.nk, c.nd
	c.nk, c.nd = 0, 0
	return
}

func (c *counter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if r.Method != "POST" || err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	c.update(b)
}

func (c *counter) update(b []byte) {
	var g struct {
		Auth     struct{ Token string }
		Provider struct{ SteamID string }
		Player   struct {
			SteamID string
			Stats   *struct{ Kills, Deaths int } `json:"match_stats"`
		}
	}
	if json.Unmarshal(b, &g) != nil || subtle.ConstantTimeCompare([]byte(g.Auth.Token), []byte(c.token)) != 1 {
		return
	}
	// بعد ما تموت اللعبة ترسل بيانات اللي تتفرج عليه، نتجاهلها.
	if g.Player.Stats == nil || g.Player.SteamID == "" || !strings.EqualFold(g.Player.SteamID, g.Provider.SteamID) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	k, d := g.Player.Stats.Kills, g.Player.Stats.Deaths
	if c.seen && k >= c.k && d >= c.d { // النقص يعني مباراة جديدة
		c.nk += k - c.k
		c.nd += d - c.d
	}
	c.seen, c.k, c.d = true, k, d
}
