// Package config يقرأ ويحفظ إعدادات البرنامج في ملف JSON واحد.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"laqta/internal/lang"
	"laqta/internal/win"
)

// أسماء الاختصارات المتاحة.
const (
	KeySave     = "save" // الريبلاي الأول، والباقي save2 وطالع
	KeyRecord   = "record"
	KeyPause    = "pause"
	KeyBookmark = "bookmark"
	KeyOpen     = "open"
	KeyMic      = "mic"
)

// GameRule تعديل المستخدم على لعبة أو برنامج معيّن (المفتاح هو اسم ملف exe).
type GameRule struct {
	Name   string `json:"name,omitempty"`
	Ignore bool   `json:"ignore,omitempty"`
	IsGame bool   `json:"isGame,omitempty"`
}

// Replay اختصار ريبلاي واحد. كلهم يقرون من نفس المخزن المؤقت، فزيادتهم ما تزيد الحمل.
type Replay struct {
	ID      string `json:"id"`      // اسم الاختصار في Hotkeys
	Seconds int    `json:"seconds"` // 0 = من آخر علامة حطيتها
	After   int    `json:"after"`   // يكمّل هالقد بعد الضغطة ثم يحفظ
	Copy    bool   `json:"copy"`    // ينسخ المقطع للحافظة بعد الحفظ
}

// replayIDs أسماء اختصارات الريبلاي: save ثم save2 وطالع.
var replayIDs = func() []string {
	ids := []string{KeySave}
	for i := 2; i <= win.MaxReplays; i++ {
		ids = append(ids, fmt.Sprint(KeySave, i))
	}
	return ids
}()

type Config struct {
	Language string `json:"language"` // ar | en
	ClipsDir string `json:"clipsDir"`

	ReplayEnabled bool     `json:"replayEnabled"`
	Replays       []Replay `json:"replays"`
	ReplaySeconds int      `json:"replaySeconds"` // أطول مدة في Replays، وهي اللي نحتفظ فيها
	ReplayMode    string   `json:"replayMode"`    // always | games

	Resolution   string `json:"resolution"` // native | 1440 | 1080 | 720
	FPS          int    `json:"fps"`
	Quality      string `json:"quality"` // low | medium | high | ultra | custom
	BitrateMbps  int    `json:"bitrateMbps"`
	Codec        string `json:"codec"`        // h264 | hevc | av1
	Encoder      string `json:"encoder"`      // auto | nvenc | qsv | amf | cpu
	DesktopSaver bool   `json:"desktopSaver"` // 30 فريم لين تفتح لعبة
	GPUSaver     bool   `json:"gpuSaver"`     // Intel: مرمّز مخصص بحمل أقل وملف أكبر شوي
	Monitor      int    `json:"monitor"`      // -1 = شاشة اللعبة، وإلا رقم الشاشة
	Cursor       bool   `json:"cursor"`

	SystemAudio   bool   `json:"systemAudio"`
	SystemVolume  int    `json:"systemVolume"` // اللعبة وباقي البرامج
	VoiceVolume   int    `json:"voiceVolume"`  // ديسكورد
	Mic           bool   `json:"mic"`
	MicVolume     int    `json:"micVolume"`
	MicDevice     string `json:"micDevice"`
	AudioOffsetMs int    `json:"audioOffsetMs"`

	Hotkeys map[string]string `json:"hotkeys"`

	AutoClip        bool `json:"autoClip"`        // حفظ تلقائي عند أحداث اللعبة
	AutoClipKills   int  `json:"autoClipKills"`   // كم قتلة ورا بعض، 0 = بدون
	AutoClipDeaths  bool `json:"autoClipDeaths"`  // لما تموت
	AutoClipSeconds int  `json:"autoClipSeconds"` // طول المقطع التلقائي

	Toast          bool `json:"toast"`
	Sound          bool `json:"sound"`
	Autostart      bool `json:"autostart"`
	StartHidden    bool `json:"startHidden"` // مع ويندوز: يبدأ مصغّر في الدرج
	StorageLimitGB int  `json:"storageLimitGB"`

	Games map[string]GameRule `json:"games"`
}

func Default() Config {
	return Config{
		Language:      systemLanguage(),
		ClipsDir:      defaultClipsDir(),
		ReplayEnabled: true,
		ReplaySeconds: 30,
		ReplayMode:    "always",
		Resolution:    "native",
		FPS:           60,
		Quality:       "high",
		BitrateMbps:   20,
		Codec:         "h264",
		Encoder:       "auto",
		GPUSaver:      true,
		DesktopSaver:  true,
		Monitor:       -1,
		Cursor:        true,
		SystemAudio:   true,
		SystemVolume:  100,
		VoiceVolume:   100,
		MicVolume:     100,
		Hotkeys:       DefaultHotkeys(),
		Toast:         true,
		Sound:         true,
		StartHidden:   true,

		AutoClipKills:   3,
		AutoClipDeaths:  true,
		AutoClipSeconds: 30,

		Games: map[string]GameRule{},
	}
}

// DefaultHotkeys اختيرت بعيدًا عن اختصارات برنامج NVIDIA (Alt+Z, F1-F3, F9, F10, F12).
func DefaultHotkeys() map[string]string {
	return map[string]string{
		KeySave:     "Alt+F8",
		KeyRecord:   "Alt+F7",
		KeyPause:    "Alt+F6",
		KeyBookmark: "Alt+F5",
		KeyOpen:     "Alt+X",
		KeyMic:      "Alt+F11",
	}
}

func systemLanguage() string {
	if win.UIArabic() {
		return lang.Arabic
	}
	return lang.English
}

// Language لغة الواجهة فقط، بدون ما نفتح المخزن (لنوافذ الواجهة المنفصلة).
func Language(path string) string {
	c := struct{ Language string }{systemLanguage()}
	if b, err := os.ReadFile(path); err == nil {
		c.Language = lang.Arabic
		json.Unmarshal(b, &c)
	}
	return c.Language
}

func defaultClipsDir() string {
	if portableRoot != "" {
		return filepath.Join(portableRoot, "Clips")
	}
	if v := win.VideosDir(); v != "" {
		return filepath.Join(v, "Laqta")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Videos", "Laqta")
}

// Normalize يصحّح أي قيمة خارج الحدود حتى لو تعدّل الملف يدويًا.
func (c *Config) Normalize() {
	d := Default()
	clamp := func(v *int, lo, hi, def int) {
		if *v < lo || *v > hi {
			*v = def
		}
	}
	oneOf := func(v *string, def string, opts ...string) {
		for _, o := range opts {
			if *v == o {
				return
			}
		}
		*v = def
	}
	if c.ClipsDir == "" || !filepath.IsAbs(c.ClipsDir) {
		c.ClipsDir = d.ClipsDir
	}
	oneOf(&c.Language, d.Language, lang.Arabic, lang.English)
	clamp(&c.ReplaySeconds, 5, 1200, 30)
	c.normalizeReplays()
	oneOf(&c.ReplayMode, "always", "always", "games")
	oneOf(&c.Resolution, "native", "native", "1440", "1080", "720")
	clamp(&c.FPS, 24, 144, 60)
	oneOf(&c.Quality, "high", "low", "medium", "high", "ultra", "custom")
	clamp(&c.BitrateMbps, 2, 150, 20)
	oneOf(&c.Codec, "h264", "h264", "hevc", "av1")
	oneOf(&c.Encoder, "auto", "auto", "nvenc", "qsv", "amf", "cpu")
	clamp(&c.Monitor, -1, 15, -1)
	clamp(&c.SystemVolume, 0, 200, 100)
	clamp(&c.VoiceVolume, 0, 200, c.SystemVolume) // إعدادات قديمة: نفس مستوى الجهاز
	clamp(&c.AutoClipKills, 0, 5, 3)
	clamp(&c.AutoClipSeconds, 10, 300, 30)
	clamp(&c.MicVolume, 0, 200, 100)
	clamp(&c.AudioOffsetMs, -1000, 1000, 0)
	clamp(&c.StorageLimitGB, 0, 100000, 0)
	if c.Hotkeys == nil {
		c.Hotkeys = map[string]string{}
	}
	if c.Hotkeys[KeyOpen] == "Alt+Shift+L" { // الافتراضي القديم، قبل الشريط الجانبي
		c.Hotkeys[KeyOpen] = d.Hotkeys[KeyOpen]
	}
	slots := map[string]bool{}
	for _, r := range c.Replays {
		slots[r.ID] = true
	}
	for _, id := range replayIDs { // اختصار ريبلاي انحذف ما يبقى محجوز
		if !slots[id] {
			delete(c.Hotkeys, id)
			delete(d.Hotkeys, id)
		} else if _, ok := d.Hotkeys[id]; !ok {
			d.Hotkeys[id] = ""
		}
	}
	for k, v := range d.Hotkeys {
		if _, ok := c.Hotkeys[k]; !ok {
			for _, used := range c.Hotkeys { // اختصار جديد ما ياخذ مكان واحد اختاره المستخدم
				if used == v {
					v = ""
				}
			}
			c.Hotkeys[k] = v
		}
	}
	if c.Games == nil {
		c.Games = map[string]GameRule{}
	}
}

// normalizeReplays يجهّز قائمة الريبلاي، والإعدادات القديمة تبقى بمدتها الوحيدة. الباقي يضيفه المستخدم.
func (c *Config) normalizeReplays() {
	if c.Replays == nil {
		c.Replays = []Replay{{ID: KeySave, Seconds: c.ReplaySeconds}}
	}
	list, longest := []Replay{}, 0
	seen := map[string]bool{}
	for _, r := range c.Replays {
		if seen[r.ID] || !slices.Contains(replayIDs, r.ID) {
			continue
		}
		seen[r.ID] = true
		if r.Seconds != 0 {
			r.Seconds = min(max(r.Seconds, 5), 1200)
		}
		r.After = min(max(r.After, 0), 60)
		longest = max(longest, r.Seconds)
		if r.ID == KeySave { // الأساسي أول واحد دايمًا
			list = append([]Replay{r}, list...)
		} else {
			list = append(list, r)
		}
	}
	if !seen[KeySave] {
		list = append([]Replay{{ID: KeySave, Seconds: 30}}, list...)
		longest = max(longest, 30)
	}
	if longest == 0 { // كلها "من آخر علامة"
		longest = 300
	}
	c.Replays, c.ReplaySeconds = list, longest
}

// Clone نسخة مستقلة (الخرائط منسوخة أيضًا).
func (c Config) Clone() Config {
	hk := make(map[string]string, len(c.Hotkeys))
	for k, v := range c.Hotkeys {
		hk[k] = v
	}
	gm := make(map[string]GameRule, len(c.Games))
	for k, v := range c.Games {
		gm[k] = v
	}
	c.Hotkeys, c.Games = hk, gm
	c.Replays = append([]Replay(nil), c.Replays...)
	return c
}

// Store مخزن آمن للاستخدام من أكثر من goroutine.
type Store struct {
	mu   sync.RWMutex
	path string
	cfg  Config
}

func Open(path string) *Store {
	s := &Store{path: path, cfg: Default()}
	if b, err := os.ReadFile(path); err == nil {
		c := Default()
		c.Language = lang.Arabic // إعدادات من قبل إضافة الإنجليزي
		c.VoiceVolume = -1
		c.Hotkeys = nil // Normalize يكمّل الناقص بدون ما يصطدم باختيار المستخدم
		if json.Unmarshal(b, &c) == nil {
			c.ClipsDir = loadedPath(c.ClipsDir)
			s.cfg = c
		} else {
			// الملف تالف: نحتفظ بنسخة منه ونبدأ بالإعدادات الافتراضية.
			os.Rename(path, path+".broken")
		}
	}
	s.cfg.Normalize()
	return s
}

func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.Clone()
}

// Update يطبّق التعديل ثم يحفظ على القرص، ويرجع النسخة القديمة والجديدة.
func (s *Store) Update(fn func(*Config)) (old, now Config, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old = s.cfg.Clone()
	next := s.cfg.Clone()
	fn(&next)
	next.Normalize()
	saved := next
	saved.ClipsDir = storedPath(next.ClipsDir)
	if err = WriteJSON(s.path, saved); err != nil {
		return old, old, err
	}
	s.cfg = next
	return old, next.Clone(), nil
}

// WriteJSON يكتب ملف مؤقت ثم يستبدل، حتى ما يخرب الملف لو انطفأ الجهاز.
func WriteJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err = os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
