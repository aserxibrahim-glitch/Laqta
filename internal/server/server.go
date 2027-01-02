// Package server خادم محلي صغير يغذّي الواجهة. ما يقبل إلا اتصالات من نفس الجهاز ومع رمز سري.
package server

import (
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"laqta/internal/app"
	"laqta/internal/audio"
	"laqta/internal/config"
	"laqta/internal/lang"
	"laqta/internal/library"
	"laqta/internal/win"
)

//go:embed ui
var uiFiles embed.FS

const cookie = "laqta"

type Server struct {
	app   *app.App
	token string
	addr  string
}

func Start(a *app.App) (*Server, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	s := &Server{app: a, token: hex.EncodeToString(b), addr: ln.Addr().String()}
	// ويندوز أحيانًا فيه أنواع خاطئة في الريجستري.
	mime.AddExtensionType(".js", "text/javascript; charset=utf-8")
	mime.AddExtensionType(".css", "text/css; charset=utf-8")
	go (&http.Server{Handler: s.guard(s.routes()), ReadHeaderTimeout: 10 * time.Second}).Serve(ln)
	return s, nil
}

func (s *Server) URL() string      { return "http://" + s.addr + "/?t=" + s.token }
func (s *Server) PanelURL() string { return s.URL() + "&panel=1" }

func (s *Server) ok(t string) bool {
	return subtle.ConstantTimeCompare([]byte(t), []byte(s.token)) == 1
}

// guard يمنع أي موقع في المتصفح من الوصول للبرنامج.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != s.addr {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+s.addr {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'")
		if r.URL.Path == "/" && s.ok(r.URL.Query().Get("t")) {
			http.SetCookie(w, &http.Cookie{Name: cookie, Value: s.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			to := "/"
			if r.URL.Query().Get("panel") != "" {
				to = "/panel.html"
			}
			http.Redirect(w, r, to, http.StatusSeeOther)
			return
		}
		c, err := r.Cookie(cookie)
		if err != nil || !s.ok(c.Value) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type fail struct {
	code int
	msg  string
}

func (f fail) Error() string { return f.msg }

func (s *Server) routes() http.Handler {
	m := http.NewServeMux()
	ui, _ := fs.Sub(uiFiles, "ui")
	files := http.FileServerFS(ui)
	m.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	})
	api := func(pattern string, fn func(r *http.Request) (any, error)) {
		m.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			v, err := fn(r)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				v = map[string]string{"error": lang.T(err.Error())}
			} else if v == nil {
				v = map[string]bool{"ok": true}
			}
			json.NewEncoder(w).Encode(v)
		})
	}
	a := s.app

	api("GET /api/boot", func(r *http.Request) (any, error) {
		return map[string]any{"version": app.Version, "config": a.Cfg.Get(), "defaults": config.Default(), "state": a.State(),
			"monitors": win.Monitors(), "gpus": win.GPUs(), "mics": audio.Microphones()}, nil
	})
	api("GET /api/clips", func(r *http.Request) (any, error) { return a.Lib.List(), nil })
	api("GET /api/apps", func(r *http.Request) (any, error) { return a.Tracker.Recent(), nil })
	api("PATCH /api/config", func(r *http.Request) (any, error) {
		b, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			return nil, err
		}
		return a.UpdateConfig(b)
	})
	api("PATCH /api/clips/{id}", func(r *http.Request) (any, error) {
		var p library.Patch
		if err := body(r, &p); err != nil {
			return nil, err
		}
		return a.Lib.Edit(r.PathValue("id"), p)
	})
	api("DELETE /api/clips/{id}", func(r *http.Request) (any, error) { return nil, a.Lib.Delete(r.PathValue("id")) })
	api("GET /api/clips/{id}/wave", func(r *http.Request) (any, error) { return a.Lib.Wave(r.Context(), r.PathValue("id")) })
	api("POST /api/clips/{id}/trim", func(r *http.Request) (any, error) {
		var b struct {
			Start, End       float64
			Precise, Replace bool
		}
		if err := body(r, &b); err != nil {
			return nil, err
		}
		id, err := a.Lib.Trim(r.PathValue("id"), b.Start, b.End, b.Precise, b.Replace)
		return map[string]string{"job": id}, err
	})
	api("POST /api/clips/{id}/export", func(r *http.Request) (any, error) {
		var b struct {
			Start, End float64
			SizeMB     int
		}
		if err := body(r, &b); err != nil {
			return nil, err
		}
		id, err := a.Lib.Export(r.PathValue("id"), b.Start, b.End, b.SizeMB)
		return map[string]string{"job": id}, err
	})
	api("POST /api/clips/{id}/reveal", func(r *http.Request) (any, error) {
		c, err := a.Lib.Get(r.PathValue("id"))
		if err == nil {
			win.Reveal(c.Path)
		}
		return nil, err
	})
	api("POST /api/clips/{id}/copy", func(r *http.Request) (any, error) {
		c, err := a.Lib.Get(r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		return nil, win.CopyFile(c.Path)
	})
	api("POST /api/jobs/{id}/cancel", func(r *http.Request) (any, error) { a.Lib.Cancel(r.PathValue("id")); return nil, nil })
	api("POST /api/action/{name}", s.action)

	m.HandleFunc("GET /thumb/{id}", func(w http.ResponseWriter, r *http.Request) {
		p, err := a.Lib.Thumb(r.Context(), r.PathValue("id"))
		if err != nil {
			http.Error(w, "no thumbnail", http.StatusNotFound)
			return
		}
		w.Header().Set("Cache-Control", "private, max-age=86400")
		http.ServeFile(w, r, p)
	})
	m.HandleFunc("GET /media/{id}", func(w http.ResponseWriter, r *http.Request) {
		c, err := a.Lib.Get(r.PathValue("id"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		f, err := win.OpenShared(c.Path)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		w.Header().Set("Cache-Control", "no-store")
		switch filepath.Ext(c.Path) {
		case ".mkv":
			w.Header().Set("Content-Type", "video/x-matroska")
		default:
			w.Header().Set("Content-Type", "video/mp4")
		}
		http.ServeContent(w, r, "", time.UnixMilli(c.ModTime), f)
	})
	m.HandleFunc("GET /api/events", s.events)
	return m
}

func body(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v)
}

func (s *Server) action(r *http.Request) (any, error) {
	a := s.app
	switch r.PathValue("name") {
	case "save":
		var b struct {
			Slot    string
			Seconds int
		}
		body(r, &b)
		id, err := a.SaveReplay(b.Slot, b.Seconds)
		return map[string]string{"clip": id}, err
	case "record":
		return nil, a.ToggleRecording()
	case "pause":
		a.TogglePause()
	case "bookmark":
		return nil, a.Bookmark()
	case "download":
		a.DownloadTools()
	case "folder":
		dir := a.Cfg.Get().ClipsDir
		os.MkdirAll(dir, 0o755)
		win.OpenPath(dir)
	case "open": // من الشريط الجانبي إلى النافذة الكبيرة
		var b struct{ View string }
		if err := body(r, &b); err != nil {
			return nil, err
		}
		a.OpenMain(b.View)
	case "panel-close":
		a.Windows.ClosePanel(win.PanelReturnToGame)
	case "shortcut":
		return nil, win.CreateShortcuts()
	case "pick-folder":
		p, err := win.PickFolder(lang.T("اختر مجلد حفظ المقاطع"))
		if err != nil || p == "" {
			return map[string]string{"path": ""}, err
		}
		b, _ := json.Marshal(map[string]string{"clipsDir": p})
		c, err := a.UpdateConfig(b)
		return map[string]string{"path": c.ClipsDir}, err
	case "keys-off":
		a.SuspendHotkeys(true)
	case "keys-on":
		a.SuspendHotkeys(false)
	case "quit":
		go func() { time.Sleep(200 * time.Millisecond); a.Quit() }()
	default:
		return nil, fail{404, "أمر غير معروف"}
	}
	return nil, nil
}

// events بث مباشر للحالة: عند أي تغيير، وعلى الأقل مرة كل ثانية.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	ch, done := s.app.Subscribe()
	defer done()
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		b, _ := json.Marshal(s.app.State())
		if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
			return
		}
		fl.Flush()
		select {
		case <-r.Context().Done():
			return
		case <-ch:
			time.Sleep(60 * time.Millisecond) // نجمع التغييرات المتلاحقة
		case <-t.C:
		}
	}
}
