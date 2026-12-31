package web

import (
	"bufio"
	"crypto/subtle"
	"io/fs"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"
	"time"
)

// NoHEAD responds to HEAD with 404. ServeMux lets "GET /x" patterns match HEAD as well,
// which is needed because several of this app's GET routes mutate data and we don't
// want HEAD requests to trigger those updates.
func NoHEAD(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			http.NotFound(w, r)

			return
		}

		next.ServeHTTP(w, r)
	})
}

// Set a Content-Security-Policy so markup, inline scripts, and on*= attributes won't execute.
// Mostly protection from podcast feeds.
func ContentSecurityPolicy(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "script-src 'self'; object-src 'none'; base-uri 'none'")
		next.ServeHTTP(w, r)
	})
}

// Revalidate makes the browser check that a cached file is still current before using
// it, so an upgrade cannot leave it mixing old and new files. Unchanged files get a 304.
func Revalidate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		next.ServeHTTP(w, r)
	})
}

func CrossOriginProtection(next http.Handler) http.Handler {
	protection := http.NewCrossOriginProtection()
	protection.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// The web UI shows this message to the user.
		writeJSON(w, http.StatusForbidden, map[string]any{
			"message": "Blocked as a cross-origin request. Behind a reverse proxy? Have it pass the original Host header.",
		})
	}))

	return protection.Handler(next)
}

func BasicAuth(user, password string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if password == "" {
			return next
		}

		want := []byte(user + ":" + password)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u, p, ok := r.BasicAuth()
			if !ok || subtle.ConstantTimeCompare([]byte(u+":"+p), want) != 1 {
				w.Header().Set("WWW-Authenticate", `Basic realm="Authorization Required"`)
				w.WriteHeader(http.StatusUnauthorized)

				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

func Files(prefix, dir string) http.Handler {
	return http.StripPrefix(prefix, http.FileServer(filesOnly{http.Dir(dir)}))
}

type filesOnly struct {
	root http.FileSystem
}

func (f filesOnly) Open(name string) (http.File, error) {
	file, err := f.root.Open(name)
	if err != nil {
		return nil, err
	}
	if info, err := file.Stat(); err != nil || info.IsDir() {
		file.Close()

		return nil, fs.ErrNotExist
	}

	return file, nil
}

func Subtree(prefix string) string {
	segments := strings.Split(prefix, "/")
	for i, s := range segments {
		segments[i] = url.PathEscape(s)
	}

	return strings.Join(segments, "/") + "/"
}

// NotFound is a catch-all. It manages 404s and
// redirects stuff like "/path/" to "/path".
func NotFound(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if trimmed, ok := strings.CutSuffix(r.URL.Path, "/"); ok && trimmed != "" {
			target := r.Clone(r.Context())
			target.URL.Path, target.URL.RawPath = trimmed, ""
			if _, pattern := mux.Handler(target); pattern != "" && pattern != "/" {
				code := http.StatusTemporaryRedirect
				if r.Method == http.MethodGet {
					code = http.StatusMovedPermanently
				}
				http.Redirect(w, r, target.URL.String(), code)

				return
			}
		}

		http.NotFound(w, r)
	})
}

// Prevent net/http from dropping panics.
func Recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}

				log.Printf("panic serving %s %s: %v\n%s", r.Method, r.URL.Path, v, debug.Stack())
				w.WriteHeader(http.StatusInternalServerError)
			}
		}()

		next.ServeHTTP(w, r)
	})
}

func Log(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &recorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		slog.Info("request", "status", rec.status, "method", r.Method, "path", r.URL.RequestURI(),
			"duration", time.Since(start), "remote", r.RemoteAddr)
	})
}

type recorder struct {
	http.ResponseWriter
	status int
}

func (r *recorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *recorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

func (r *recorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	r.status = http.StatusSwitchingProtocols

	return http.NewResponseController(r.ResponseWriter).Hijack()
}
