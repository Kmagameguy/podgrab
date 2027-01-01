// fakeFeed is a local podcast mock for tests.
package fakefeed

import (
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Episode is one <item> in a feed.
type Episode struct {
	GUID      string
	Title     string
	PubDate   string
	Duration  string
	AudioPath string // e.g. "/media/daily-1.mp3"
	Summary   string
	Desc      string
}

// Ep builds an ordinary episode published on the given date.
func Ep(slug string, n, day int, title string) Episode {
	return Episode{
		GUID:      fmt.Sprintf("%s-guid-%d", slug, n),
		Title:     title,
		PubDate:   time.Date(2024, 3, day, 10, 0, 0, 0, time.UTC).Format(time.RFC1123Z),
		Duration:  fmt.Sprint(600 + n),
		AudioPath: fmt.Sprintf("/media/%s-%d.mp3", slug, n),
		Summary:   fmt.Sprintf("Summary %d", n),
	}
}

// Server serves feeds, audio, and artwork.
type Server struct {
	URL    string
	mu     sync.Mutex
	titles map[string]string
	items  map[string][]Episode
	hits   map[string]int // path -> GET count
	agents []string
}

func New(t testing.TB) *Server {
	t.Helper()
	s := &Server{titles: map[string]string{}, items: map[string][]Episode{}, hits: map[string]int{}}
	srv := httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(srv.Close)
	s.URL = srv.URL

	return s
}

// Show registers or replaces a podcast feed and returns its URL.
func (s *Server) Show(slug, title string, eps ...Episode) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.titles[slug], s.items[slug] = title, eps

	return s.FeedURL(slug)
}

// Publish adds a new episode to a podcast feed.
func (s *Server) Publish(slug string, ep Episode) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items[slug] = append([]Episode{ep}, s.items[slug]...)
}

func (s *Server) FeedURL(slug string) string {
	return s.URL + "/feed/" + slug
}

func (s *Server) Hits(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.hits[path]
}

// MediaHits counts audio downloads across all shows.
func (s *Server) MediaHits() (n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for p, c := range s.hits {
		if strings.HasPrefix(p, "/media/") {
			n += c
		}
	}

	return n
}

func (s *Server) UserAgents() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]string(nil), s.agents...)
}

// Audio is the body served for a media path so tests can check file contents.
func Audio(path string) string {
	return "audio-bytes-for:" + path
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := r.URL.Path
	if r.Method == http.MethodGet {
		s.hits[p]++
		s.agents = append(s.agents, r.UserAgent())
	}
	switch {
	case strings.HasPrefix(p, "/media/"):
		body := Audio(p)
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		fmt.Fprint(w, body)
	case strings.HasPrefix(p, "/img/"):
		fmt.Fprint(w, "image-bytes-for:"+p)
	case strings.HasPrefix(p, "/feed/"):
		slug := strings.TrimPrefix(p, "/feed/")
		title, ok := s.titles[slug]
		if !ok {
			http.NotFound(w, r)
			return
		}

		esc := html.EscapeString
		fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd"><channel><title>%s</title><author>Author of %s</author><summary>About %s</summary><image><url>%s/img/%s.jpg</url></image>`,
			esc(title), esc(slug), esc(slug), s.URL, slug)
		for _, e := range s.items[slug] {
			audioURL := ""
			if e.AudioPath != "" {
				audioURL = s.URL + e.AudioPath
			}
			fmt.Fprintf(w, `<item><title>%s</title><guid isPermaLink="false">%s</guid><pubDate>%s</pubDate><duration>%s</duration><summary>%s</summary><description>%s</description><enclosure url="%s" type="audio/mpeg" length="1"/></item>`,
				esc(e.Title), esc(e.GUID), esc(e.PubDate), esc(e.Duration), esc(e.Summary), esc(e.Desc), audioURL)
		}
		fmt.Fprint(w, `</channel></rss>`)
	default:
		http.NotFound(w, r)
	}
}

func Eventually(t testing.TB, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
