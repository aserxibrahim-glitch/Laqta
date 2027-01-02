// Package library مكتبة المقاطع: كل لعبة في مجلد، والملفات نفسها هي المصدر الأساسي،
// فلو نقلت أو حذفت ملف من ويندوز مباشرة تتحدث المكتبة لحالها.
package library

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"laqta/internal/config"
	"laqta/internal/ffmpeg"
	"laqta/internal/games"
	"laqta/internal/win"
)

// أنواع المقاطع.
const (
	KindReplay    = "replay"
	KindRecording = "recording"
	KindTrim      = "trim"
	KindExport    = "export"
)

// Meta المعلومات المحفوظة عن كل ملف.
type Meta struct {
	Kind    string      `json:"kind,omitempty"`
	Created time.Time   `json:"created"`
	Rating  int         `json:"rating,omitempty"`
	Fav     bool        `json:"fav,omitempty"`
	Markers []float64   `json:"markers,omitempty"`
	Info    ffmpeg.Info `json:"info"`
	Size    int64       `json:"size"`
	ModTime int64       `json:"modTime"`
	Broken  bool        `json:"broken,omitempty"`
}

type Clip struct {
	ID    string `json:"id"`
	File  string `json:"file"` // المسار النسبي
	Title string `json:"title"`
	Game  string `json:"game"`
	Meta
	Path string `json:"-"`
}

type Library struct {
	Dir      func() string
	Tools    func() ffmpeg.Tools
	CacheDir string
	OnChange func()

	mu     sync.Mutex
	root   string
	meta   map[string]Meta // المفتاح: المسار النسبي بشرطة /
	probe  sync.Mutex
	heavy  chan struct{}
	encMu  sync.Mutex
	enc    string
	jobsMu sync.Mutex
	jobs   map[string]*Job
	jobSeq int
	OnJobs func()
}

func New(dir func() string, tools func() ffmpeg.Tools, cache string) *Library {
	return &Library{Dir: dir, Tools: tools, CacheDir: cache, OnChange: func() {}, OnJobs: func() {},
		heavy: make(chan struct{}, 2), jobs: map[string]*Job{}}
}

func ID(rel string) string { return base64.RawURLEncoding.EncodeToString([]byte(rel)) }

func isVideo(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp4", ".mkv", ".mov", ".webm":
		return true
	}
	return false
}

func (l *Library) indexPath() string { return filepath.Join(l.root, ".laqta", "library.json") }

func (l *Library) loadLocked() {
	if dir := l.Dir(); l.meta == nil || l.root != dir {
		l.root, l.meta = dir, map[string]Meta{}
		if b, err := os.ReadFile(l.indexPath()); err == nil {
			json.Unmarshal(b, &l.meta)
			if l.meta == nil {
				l.meta = map[string]Meta{}
			}
		}
	}
}

func (l *Library) saveLocked() error { return config.WriteJSON(l.indexPath(), l.meta) }

// List يفحص المجلدات ويرجع كل المقاطع، الأحدث أول.
func (l *Library) List() []Clip {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.loadLocked()
	type found struct {
		rel string
		fi  os.FileInfo
	}
	var files []found
	scan := func(sub string) (dirs []string) {
		entries, _ := os.ReadDir(filepath.Join(l.root, sub))
		for _, e := range entries {
			if e.IsDir() {
				if sub == "" && !strings.HasPrefix(e.Name(), ".") {
					dirs = append(dirs, e.Name())
				}
				continue
			}
			if !isVideo(e.Name()) {
				continue
			}
			if fi, err := e.Info(); err == nil {
				files = append(files, found{filepath.ToSlash(filepath.Join(sub, e.Name())), fi})
			}
		}
		return
	}
	for _, d := range scan("") {
		scan(d)
	}
	seen, changed, missing := map[string]bool{}, false, []string{}
	out := make([]Clip, 0, len(files))
	for _, f := range files {
		seen[f.rel] = true
		m, ok := l.meta[f.rel]
		if !ok || m.Size != f.fi.Size() || m.ModTime != f.fi.ModTime().UnixMilli() {
			if !ok {
				m.Created = f.fi.ModTime()
			}
			m.Size, m.ModTime = f.fi.Size(), f.fi.ModTime().UnixMilli()
			m.Info, m.Broken = ffmpeg.Info{}, false
			l.meta[f.rel], changed = m, true
		}
		if m.Info.Duration == 0 && !m.Broken {
			missing = append(missing, f.rel)
		}
		out = append(out, l.clip(f.rel, m))
	}
	for rel := range l.meta {
		if !seen[rel] {
			delete(l.meta, rel)
			changed = true
		}
	}
	if changed {
		l.saveLocked()
	}
	if len(missing) > 0 && l.Tools().OK() {
		go l.fillInfo(l.root, missing)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
	return out
}

// fillInfo يقرأ مدة ودقة الملفات الجديدة بالخلفية.
func (l *Library) fillInfo(root string, rels []string) {
	if !l.probe.TryLock() {
		return
	}
	defer l.probe.Unlock()
	for _, rel := range rels {
		in, err := ffmpeg.Probe(context.Background(), l.Tools().FFprobe, filepath.Join(root, filepath.FromSlash(rel)))
		l.mu.Lock()
		if m, ok := l.meta[rel]; ok && l.root == root {
			m.Info, m.Broken = in, err != nil || in.Duration == 0
			l.meta[rel] = m
		}
		l.mu.Unlock()
	}
	l.mu.Lock()
	l.saveLocked()
	l.mu.Unlock()
	l.OnChange()
}

func (l *Library) clip(rel string, m Meta) Clip {
	game, file := "", rel
	if d, f, ok := strings.Cut(rel, "/"); ok {
		game, file = d, f
	}
	return Clip{ID: ID(rel), File: rel, Title: strings.TrimSuffix(file, filepath.Ext(file)), Game: game, Meta: m,
		Path: filepath.Join(l.root, filepath.FromSlash(rel))}
}

var ErrNotFound = errors.New("المقطع غير موجود")

// Get يرجع المقطع فقط لو كان داخل المكتبة فعلًا (يمنع الوصول لأي ملف خارجها).
func (l *Library) Get(id string) (Clip, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.getLocked(id)
}

func (l *Library) getLocked(id string) (Clip, error) {
	l.loadLocked()
	b, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil {
		return Clip{}, ErrNotFound
	}
	m, ok := l.meta[string(b)]
	if !ok {
		return Clip{}, ErrNotFound
	}
	return l.clip(string(b), m), nil
}

// NewPath مسار ملف جديد مرتب داخل مجلد اللعبة.
// الاسم يبقى محجوز لين تستدعي Free، حتى ما ياخذه حفظ ثاني في نفس اللحظة.
func (l *Library) NewPath(game string, at time.Time) string {
	game = games.FolderName(game)
	return reserve(filepath.Join(l.Dir(), game, game+" "+at.Format("2006-01-02 15.04.05")+".mp4"))
}

// أسماء ملفات ينكتب لها الآن وما ظهرت على القرص للحين.
var (
	reservedMu sync.Mutex
	reserved   = map[string]bool{}
)

// reserve نفس Unique، ويحجز الاسم لين Free.
func reserve(path string) string {
	reservedMu.Lock()
	defer reservedMu.Unlock()
	path = uniqueLocked(path)
	reserved[strings.ToLower(path)] = true
	return path
}

// Free يفك حجز الاسم بعد ما يخلص الحفظ أو يفشل.
func Free(path string) {
	reservedMu.Lock()
	delete(reserved, strings.ToLower(path))
	reservedMu.Unlock()
}

// Unique يضيف (2) لو الاسم مأخوذ.
func Unique(path string) string {
	reservedMu.Lock()
	defer reservedMu.Unlock()
	return uniqueLocked(path)
}

func uniqueLocked(path string) string {
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext)
	for i := 2; ; i++ {
		// أي خطأ يوقف البحث، مو بس "غير موجود": لو القرص ما يرد بيفشل الحفظ نفسه برسالة واضحة.
		if _, err := os.Stat(path); err != nil && !reserved[strings.ToLower(path)] {
			return path
		}
		path = fmt.Sprintf("%s (%d)%s", base, i, ext)
	}
}

// Add يسجّل ملف جديد في المكتبة.
func (l *Library) Add(path, kind string, markers []float64, created time.Time) (Clip, error) {
	in, err := ffmpeg.Probe(context.Background(), l.Tools().FFprobe, path)
	if err != nil {
		return Clip{}, err
	}
	return l.AddKnown(path, kind, markers, created, in)
}

// AddKnown نفس Add لملف نعرف معلوماته من قبل.
func (l *Library) AddKnown(path, kind string, markers []float64, created time.Time, in ffmpeg.Info) (Clip, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return Clip{}, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.loadLocked()
	rel, err := filepath.Rel(l.root, path)
	if err != nil {
		return Clip{}, err
	}
	rel = filepath.ToSlash(rel)
	m := Meta{Kind: kind, Created: created, Markers: markers, Info: in, Size: fi.Size(), ModTime: fi.ModTime().UnixMilli()}
	l.meta[rel] = m
	return l.clip(rel, m), l.saveLocked()
}

// Patch تعديلات المستخدم على المقطع.
type Patch struct {
	Title  *string `json:"title"`
	Game   *string `json:"game"`
	Rating *int    `json:"rating"`
	Fav    *bool   `json:"fav"`
}

func (l *Library) Edit(id string, p Patch) (Clip, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	c, err := l.getLocked(id)
	if err != nil {
		return c, err
	}
	m := c.Meta
	if p.Rating != nil {
		m.Rating = min(max(*p.Rating, 0), 5)
	}
	if p.Fav != nil {
		m.Fav = *p.Fav
	}
	title, game := c.Title, c.Game
	if p.Title != nil && strings.TrimSpace(*p.Title) != "" {
		title = games.FolderName(*p.Title)
	}
	if p.Game != nil && strings.TrimSpace(*p.Game) != "" {
		game = games.FolderName(*p.Game)
	}
	rel := c.File
	if title != c.Title || game != c.Game {
		dst := filepath.Join(l.root, game, title+filepath.Ext(c.Path))
		if !strings.EqualFold(dst, c.Path) {
			dst = Unique(dst)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return c, err
		}
		if err := retry(func() error { return os.Rename(c.Path, dst) }); err != nil {
			return c, errors.New("ما قدرت أغيّر الاسم، يمكن الملف مفتوح في برنامج ثاني")
		}
		r, _ := filepath.Rel(l.root, dst)
		rel = filepath.ToSlash(r)
		delete(l.meta, c.File)
		os.Remove(filepath.Dir(c.Path)) // يحذف مجلد اللعبة فقط لو صار فاضي
	}
	l.meta[rel] = m
	return l.clip(rel, m), l.saveLocked()
}

func (l *Library) Delete(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	c, err := l.getLocked(id)
	if err != nil {
		return err
	}
	if err := retry(func() error { return win.Recycle(c.Path) }); err != nil {
		return err
	}
	delete(l.meta, c.File)
	os.Remove(filepath.Dir(c.Path))
	return l.saveLocked()
}

func retry(fn func() error) (err error) {
	for i := 0; i < 8; i++ {
		if err = fn(); err == nil {
			return nil
		}
		time.Sleep(150 * time.Millisecond)
	}
	return err
}

// own المقاطع اللي سجلها البرنامج نفسه. فيديوهات المستخدم في نفس المجلد ما لها نوع.
func (l *Library) own() (out []Clip) {
	for _, c := range l.List() {
		if c.Kind != "" {
			out = append(out, c)
		}
	}
	return out
}

// Total حجم مقاطع البرنامج بالبايت، وهي اللي ينطبق عليها حد المساحة.
func (l *Library) Total() (total int64) {
	for _, c := range l.own() {
		total += c.Size
	}
	return total
}

// Enforce يحذف الأقدم لو تجاوزت المكتبة الحد. المفضلة والمقيّمة ما تنلمس،
// ولا أي فيديو ما سجله البرنامج.
func (l *Library) Enforce(limit int64) int {
	if limit <= 0 {
		return 0
	}
	clips := l.own()
	var total int64
	for _, c := range clips {
		total += c.Size
	}
	n := 0
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := len(clips) - 1; i > 0 && total > limit; i-- { // i > 0: ما نحذف أحدث مقطع أبدًا
		c := clips[i]
		if c.Fav || c.Rating > 0 {
			continue
		}
		if os.Remove(c.Path) == nil {
			delete(l.meta, c.File)
			os.Remove(filepath.Dir(c.Path))
			total -= c.Size
			n++
		}
	}
	if n > 0 {
		l.saveLocked()
	}
	return n
}

func (l *Library) cacheFile(c Clip, ext string) string {
	h := sha1.Sum([]byte(fmt.Sprint(c.Path, c.Size, c.ModTime)))
	return filepath.Join(l.CacheDir, hex.EncodeToString(h[:8])+ext)
}

// Thumb صورة مصغرة (تُصنع مرة وحدة وتنحفظ).
func (l *Library) Thumb(ctx context.Context, id string) (string, error) {
	c, err := l.Get(id)
	if err != nil {
		return "", err
	}
	out := l.cacheFile(c, "-800.jpg")
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	select {
	case l.heavy <- struct{}{}:
		defer func() { <-l.heavy }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	os.MkdirAll(l.CacheDir, 0o755)
	tmp := out + fmt.Sprintf(".%d.tmp", time.Now().UnixNano())
	defer os.Remove(tmp)
	at := c.Info.Duration * 0.5
	if len(c.Markers) > 0 {
		at = c.Markers[0]
	}
	grab := func(sec float64) error {
		return ffmpeg.Quick(ctx, l.Tools().FFmpeg, "-ss", fmt.Sprintf("%.2f", sec), "-i", c.Path,
			"-map", "0:v:0", "-frames:v", "1", "-vf", "scale=800:-2", "-q:v", "4", "-f", "mjpeg", tmp)
	}
	if err := grab(at); err != nil {
		return "", err
	}
	if st, err := os.Stat(tmp); err != nil || st.Size() == 0 {
		if err := grab(0); err != nil {
			return "", err
		}
	}
	os.Remove(l.cacheFile(c, ".jpg")) // المقاس القديم الأصغر
	return out, os.Rename(tmp, out)
}
