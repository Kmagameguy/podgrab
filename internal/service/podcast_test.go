package service_test

// These tests record what the app does today. Tests that involve known bugs
// are commented with things like: "Current behavior, not desired" just so they're
// captured. Remember to update or remove these tests once the bug(s) are addressed.
import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kmagameguy/podgrab/internal/db"
	"github.com/kmagameguy/podgrab/internal/fakefeed"
	"github.com/kmagameguy/podgrab/internal/model"
	"github.com/kmagameguy/podgrab/internal/service"
)

// Helpers shared by the tests in this package.

func newLibrary(t *testing.T) (data string, feeds *fakefeed.Server) {
	t.Helper()
	data = t.TempDir()
	t.Setenv("CONFIG", t.TempDir())
	t.Setenv("DATA", data)
	t.Setenv("PUID", "")
	t.Setenv("PGID", "")
	conn, err := db.Init()
	if err != nil {
		t.Fatal(err)
	}

	db.Migrate()
	t.Cleanup(func() {
		if s, err := conn.DB(); err == nil {
			s.Close()
		}
	})

	return data, fakefeed.New(t)
}

func configure(t *testing.T, change func(*db.Setting)) {
	t.Helper()
	s := db.GetOrCreateSetting()
	change(s)
	if err := db.UpdateSettings(s); err != nil {
		t.Fatal(err)
	}
}

func addPodcast(t *testing.T, title, feedURL string) db.Podcast {
	t.Helper()
	p := db.Podcast{Title: title, URL: feedURL}
	if err := db.CreatePodcast(&p); err != nil {
		t.Fatal(err)
	}

	return p
}

func addEpisode(t *testing.T, item db.PodcastItem) db.PodcastItem {
	t.Helper()
	if err := db.CreatePodcastItem(&item); err != nil {
		t.Fatal(err)
	}

	return item
}

func addDownloaded(t *testing.T, p db.Podcast, path string) db.PodcastItem {
	t.Helper()
	write(t, path, "original")

	return addEpisode(t, db.PodcastItem{PodcastID: p.ID, DownloadPath: path, DownloadStatus: db.Downloaded})
}

func queue(t *testing.T, p db.Podcast, feeds *fakefeed.Server, title string) db.PodcastItem {
	t.Helper()

	return addEpisode(t, db.PodcastItem{PodcastID: p.ID, Title: title, FileURL: feeds.URL + "/media/" + title + ".mp3", DownloadStatus: db.NotDownloaded})
}

func downloadQueue(t *testing.T) {
	t.Helper()
	if err := service.DownloadMissingEpisodes(); err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o666); err != nil {
		t.Fatal(err)
	}
}

func read(path string) string {
	b, _ := os.ReadFile(path)

	return string(b)
}

func gone(path string) bool {
	_, err := os.Stat(path)

	return os.IsNotExist(err)
}

func reload(id string) db.PodcastItem {
	return *service.GetPodcastItemById(id)
}

func episodes(t *testing.T, p db.Podcast) map[string]db.PodcastItem {
	t.Helper()
	var items []db.PodcastItem
	if err := db.GetAllPodcastItemsByPodcastId(p.ID, &items); err != nil {
		t.Fatal(err)
	}

	m := map[string]db.PodcastItem{}
	for _, i := range items {
		if _, dup := m[i.GUID]; dup {
			t.Fatalf("episode %q was recorded twice", i.GUID)
		}
		m[i.GUID] = i
	}

	return m
}

func TestAddPodcast(t *testing.T) {
	data, feeds := newLibrary(t)
	configure(t, func(s *db.Setting) { s.GenerateNFOFile = true })
	url := feeds.Show("s", "Show", fakefeed.Ep("s", 1, 1, "A"))
	p, err := service.AddPodcast(url)
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "Show" || p.Author != "Author of s" || p.Summary != "About s" || p.Image != feeds.URL+"/img/s.jpg" || p.URL != url {
		t.Errorf("stored %+v", p)
	}

	fakefeed.Eventually(t, "cover art and album.nfo", func() bool {
		return read(filepath.Join(data, "Show", "folder.jpg")) != "" && read(filepath.Join(data, "Show", "album.nfo")) != ""
	})

	var exists *model.PodcastAlreadyExistsError
	if _, err := service.AddPodcast(url); !errors.As(err, &exists) {
		t.Errorf("adding it twice: %v", err)
	}
	if _, err := service.AddPodcast(feeds.FeedURL("nope")); err == nil {
		t.Error("a missing feed was accepted")
	}
}

func threeEpisodes(f *fakefeed.Server) string {
	return f.Show("s", "Show", fakefeed.Ep("s", 3, 3, "C"), fakefeed.Ep("s", 2, 2, "B"), fakefeed.Ep("s", 1, 1, "A"))
}

func refresh(t *testing.T, p db.Podcast, newPodcast bool) {
	t.Helper()
	if err := service.AddPodcastItems(&p, newPodcast); err != nil {
		t.Fatal(err)
	}
}

func TestRefresh_KnownEpisodesAreMatchedByGUIDAndKeepTheirHistory(t *testing.T) {
	_, feeds := newLibrary(t)
	p := addPodcast(t, "Show", threeEpisodes(feeds))
	refresh(t, p, true)
	before := episodes(t, p)
	service.SetPodcastItemAsDownloaded(before["s-guid-3"].ID, "/somewhere/3.mp3")
	service.SetPodcastItemAsNotDownloaded(before["s-guid-2"].ID, db.Deleted)
	service.SetPodcastItemPlayedStatus(before["s-guid-1"].ID, true)
	service.SetPodcastItemBookmarkStatus(before["s-guid-1"].ID, true)
	before = episodes(t, p)

	// Hosts often rewrite titles, addresses, and dates of old episodes.
	moved := []fakefeed.Episode{fakefeed.Ep("s", 3, 20, "C (remastered)"), fakefeed.Ep("s", 2, 21, "B2"), fakefeed.Ep("s", 1, 22, "A2")}
	for i := range moved {
		moved[i].AudioPath = "/media/new-cdn" + moved[i].AudioPath[len("/media"):]
	}
	feeds.Show("s", "Show", moved...)
	refresh(t, p, false)
	after := episodes(t, p)
	if len(after) != 3 {
		t.Fatalf("%d episodes, want 3", len(after))
	}

	for guid, b := range before {
		a := after[guid]
		if a.ID != b.ID || a.Title != b.Title || a.DownloadStatus != b.DownloadStatus ||
			a.DownloadPath != b.DownloadPath || a.IsPlayed != b.IsPlayed || a.BookmarkDate != b.BookmarkDate {
			t.Errorf("%s changed\nbefore %+v\nafter  %+v", guid, b, a)
		}
		var want string
		for _, m := range moved {
			if m.GUID == guid {
				want = feeds.URL + m.AudioPath
			}
		}
		switch a.DownloadStatus {
		case db.Downloaded:
			if a.FileURL != b.FileURL {
				t.Errorf("%s downloaded episode's url changed to %q", guid, a.FileURL)
			}
		default:
			if a.FileURL != want {
				t.Errorf("%s file url %q, want %q", guid, a.FileURL, want)
			}
		}
	}
}

func TestRefresh_UnchangedFeedDoesNotRewriteEpisodes(t *testing.T) {
	_, feeds := newLibrary(t)
	p := addPodcast(t, "Show", threeEpisodes(feeds))
	for n := 1; n <= 3; n++ {
		addEpisode(t, db.PodcastItem{PodcastID: p.ID, Title: fmt.Sprintf("Part %d", n),
			GUID: fmt.Sprintf("s-guid-%d", n), FileURL: feeds.URL + fmt.Sprintf("/media/s-%d.mp3", n),
			DownloadStatus: db.NotDownloaded})
	}

	before := episodes(t, p)
	time.Sleep(20 * time.Millisecond)
	refresh(t, p, false)

	for guid, b := range episodes(t, p) {
		if !b.UpdatedAt.Equal(before[guid].UpdatedAt) {
			t.Errorf("%s row was rewritten (updated_at %v -> %v)", guid, before[guid].UpdatedAt, b.UpdatedAt)
		}
		if b.FileURL != before[guid].FileURL {
			t.Errorf("%s url changed to %q", guid, b.FileURL)
		}
	}
}

func TestRefresh_EmptyEnclosureKeepsStoredURL(t *testing.T) {
	_, feeds := newLibrary(t)
	empty := fakefeed.Ep("s", 1, 1, "e")
	empty.AudioPath = ""
	p := addPodcast(t, "Show", feeds.Show("s", "Show", empty))
	item := addEpisode(t, db.PodcastItem{PodcastID: p.ID, Title: "e", GUID: "s-guid-1",
		FileURL: "https://old.example.com/e.mp3", DownloadStatus: db.NotDownloaded})

	refresh(t, p, false)

	if got := reload(item.ID); got.FileURL != "https://old.example.com/e.mp3" {
		t.Errorf("stored url was replaced with %q", got.FileURL)
	}
}

func TestRefresh_CalculatesEpisodeSizesAsTheyAreAdded(t *testing.T) {
	_, feeds := newLibrary(t)
	dead := fakefeed.Ep("s", 4, 4, "Dead link")
	dead.AudioPath = "/nope/dead.mp3" // a path fakefeed 404s on
	p := addPodcast(t, "Show", feeds.Show("s", "Show",
		fakefeed.Ep("s", 1, 1, "One"), fakefeed.Ep("s", 2, 2, "Two"), dead))
	refresh(t, p, true)

	fakefeed.Eventually(t, "episodes to be sized", func() bool {
		items := episodes(t, p)
		return items["s-guid-1"].FileSize == int64(len(fakefeed.Audio("/media/s-1.mp3"))) &&
			items["s-guid-2"].FileSize == int64(len(fakefeed.Audio("/media/s-2.mp3")))
	})

	// Give the dead scan time to fail.
	time.Sleep(100 * time.Millisecond)
	if got := episodes(t, p)["s-guid-4"].FileSize; got != 0 {
		t.Errorf("dead link sized at %d bytes, want 0", got)
	}
}

func TestRefresh_WhichEpisodesGetQueued(t *testing.T) {
	const q, s = db.NotDownloaded, db.Deleted
	for _, c := range []struct {
		name                    string
		auto, onAdd, newPodcast bool
		paused                  bool
		initial                 int
		want                    [3]db.DownloadStatus // newest first
	}{
		{"new podcast takes the newest N", true, true, true, false, 2, [3]db.DownloadStatus{q, q, s}},
		{"initial count zero", true, true, true, false, 0, [3]db.DownloadStatus{s, s, s}},
		{"download-on-add off", true, false, true, false, 2, [3]db.DownloadStatus{s, s, s}},
		{"auto-download off", false, true, true, false, 2, [3]db.DownloadStatus{s, s, s}},
		{"existing podcast ignores the limit", true, false, false, false, 1, [3]db.DownloadStatus{q, q, q}},
		{"existing podcast, auto off", false, true, false, false, 2, [3]db.DownloadStatus{s, s, s}},
		{"paused", true, true, false, true, 2, [3]db.DownloadStatus{s, s, s}},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, feeds := newLibrary(t)
			configure(t, func(x *db.Setting) {
				x.AutoDownload, x.DownloadOnAdd, x.InitialDownloadCount = c.auto, c.onAdd, c.initial
			})
			p := addPodcast(t, "Show", threeEpisodes(feeds))
			p.IsPaused = c.paused
			refresh(t, p, c.newPodcast)
			got := episodes(t, p)
			for i, guid := range []string{"s-guid-3", "s-guid-2", "s-guid-1"} {
				if got[guid].DownloadStatus != c.want[i] {
					t.Errorf("%s: status %d, want %d", guid, got[guid].DownloadStatus, c.want[i])
				}
			}
		})
	}
}

func TestRefresh_ParsesDatesSummariesAndDurations(t *testing.T) {
	_, feeds := newLibrary(t)
	dates := []string{
		"Tue, 05 Mar 2024 10:00:00 +0000",
		"Tue, 5 Mar 2024 10:00:00 +0000",
		"Tue, 05 Mar 2024 10:00:00 GMT",
		"Tue, 5 Mar 2024 10:00:00 GMT",
		"  Tue, 05 Mar 2024 12:00:00 +0200  ",
	}
	var eps []fakefeed.Episode
	for i, d := range dates {
		e := fakefeed.Ep("s", i, 1, "x")
		e.PubDate = d
		eps = append(eps, e)
	}
	eps[0].Summary, eps[0].Desc = "<p>Hello <b>there</b></p>", "ignored"
	eps[1].Summary, eps[1].Desc = "", "<i>from description</i>"
	eps[2].Duration = "01:02:03" // only plain seconds are read
	p := addPodcast(t, "Show", feeds.Show("s", "Show", eps...))
	refresh(t, p, false)
	got := episodes(t, p)
	want := time.Date(2024, 3, 5, 10, 0, 0, 0, time.UTC)
	for i, d := range dates {
		if g := got[eps[i].GUID].PubDate; !g.Equal(want) {
			t.Errorf("date %q parsed as %v", d, g)
		}
	}
	if s := got[eps[0].GUID].Summary; s != "Hello there" {
		t.Errorf("summary %q", s)
	}
	if s := got[eps[1].GUID].Summary; s != "from description" {
		t.Errorf("fallback summary %q", s)
	}
	if a, b := got[eps[0].GUID].Duration, got[eps[2].GUID].Duration; a != 600 || b != 0 {
		t.Errorf("durations %d and %d, want 600 and 0", a, b)
	}
}

func TestRefresh_UnreachableFeedKeepsEverything(t *testing.T) {
	_, feeds := newLibrary(t)
	p := addPodcast(t, "Show", threeEpisodes(feeds))
	refresh(t, p, true)
	for _, url := range []string{"http://127.0.0.1:1/feed", feeds.URL + "/feed/gone"} {
		p.URL = url
		if err := service.AddPodcastItems(&p, false); err == nil {
			t.Errorf("%s: expected an error", url)
		}
		if n := len(episodes(t, p)); n != 3 {
			t.Errorf("%s: %d episodes left, want 3", url, n)
		}
	}
}

func TestSetAllEpisodesToDownload_RequeuesOnlySkippedEpisodesOfThatPodcast(t *testing.T) {
	_, feeds := newLibrary(t)
	configure(t, func(s *db.Setting) { s.InitialDownloadCount = 1 })
	p := addPodcast(t, "Show", threeEpisodes(feeds))
	other := addPodcast(t, "Other", feeds.Show("o", "Other", fakefeed.Ep("o", 1, 1, "A"), fakefeed.Ep("o", 0, 1, "Z")))
	refresh(t, p, true)
	refresh(t, other, true)
	service.SetPodcastItemAsDownloaded(episodes(t, p)["s-guid-3"].ID, "/x.mp3")
	if err := service.SetAllEpisodesToDownload(p.ID); err != nil {
		t.Fatal(err)
	}

	got := episodes(t, p)
	if got["s-guid-3"].DownloadStatus != db.Downloaded || got["s-guid-2"].DownloadStatus != db.NotDownloaded || got["s-guid-1"].DownloadStatus != db.NotDownloaded {
		t.Errorf("unexpected statuses: %+v", got)
	}
	if episodes(t, other)["o-guid-0"].DownloadStatus != db.Deleted {
		t.Error("another podcast's episodes were queued")
	}
}

func TestDownloadQueue_FetchesOnlyQueuedEpisodes(t *testing.T) {
	for _, concurrency := range []int{1, 3, 5} {
		t.Run(fmt.Sprint(concurrency), func(t *testing.T) {
			data, feeds := newLibrary(t)
			configure(t, func(s *db.Setting) { s.MaxDownloadConcurrency, s.UserAgent = concurrency, "me/1" })
			p := addPodcast(t, "Show", "u")
			var queued []db.PodcastItem
			for i := range 7 {
				queued = append(queued, queue(t, p, feeds, fmt.Sprintf("e%d", i)))
			}
			skip := addEpisode(t, db.PodcastItem{PodcastID: p.ID, Title: "skip", FileURL: feeds.URL + "/media/skip.mp3", DownloadStatus: db.Deleted})
			have := addDownloaded(t, p, filepath.Join(data, "Show", "Have.mp3"))

			downloadQueue(t)
			downloadQueue(t) // this should be a no-op

			for _, q := range queued {
				got := reload(q.ID)
				body := fakefeed.Audio("/media/" + q.Title + ".mp3")
				if got.DownloadStatus != db.Downloaded || read(got.DownloadPath) != body || got.FileSize != int64(len(body)) || got.DownloadDate.IsZero() {
					t.Errorf("%s not recorded correctly: %+v", q.Title, got)
				}
			}
			if n := feeds.MediaHits(); n != 7 {
				t.Errorf("%d downloads, want 7", n)
			}
			if reload(skip.ID).DownloadStatus != db.Deleted || read(have.DownloadPath) != "original" {
				t.Error("an episode that was not queued was touched")
			}

			for _, ua := range feeds.UserAgents() {
				if ua != "me/1" {
					t.Errorf("User-Agent %q", ua)
				}
			}
		})
	}
}

func TestDownloadQueue_LockStopsOverlappingRuns(t *testing.T) {
	_, feeds := newLibrary(t)
	item := queue(t, addPodcast(t, "Show", "u"), feeds, "a")
	db.Lock("DownloadMissingEpisodes", 120)
	downloadQueue(t)
	service.UnlockMissedJobs()
	downloadQueue(t)
	if feeds.MediaHits() != 0 {
		t.Fatal("downloaded while another run held the lock")
	}

	// A crash should expire the lock.
	db.DB.Model(&db.JobLock{}).Where("name = ?", "DownloadMissingEpisodes").Update("date", time.Now().Add(-3*time.Hour))
	service.UnlockMissedJobs()
	downloadQueue(t)
	if reload(item.ID).DownloadStatus != db.Downloaded {
		t.Error("stale lock was not released")
	}
}

func TestDownloadQueue_FailuresStayQueued(t *testing.T) {
	notFound := httptest.NewServer(http.NotFoundHandler())
	defer notFound.Close()
	cutOff := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "1000")
		w.Write(make([]byte, 100))
	}))
	defer cutOff.Close()

	for name, url := range map[string]string{
		"unreachable": "http://127.0.0.1:1",
		"not found":   notFound.URL,
		"cut off":     cutOff.URL,
	} {
		t.Run(name, func(t *testing.T) {
			data, _ := newLibrary(t)
			p := addPodcast(t, "Show", "u")
			item := addEpisode(t, db.PodcastItem{PodcastID: p.ID, Title: "e", FileURL: url + "/a.mp3", DownloadStatus: db.NotDownloaded})

			// Twice: a leftover file would make the second attempt "succeed".
			downloadQueue(t)
			downloadQueue(t)

			if got := reload(item.ID); got.DownloadStatus != db.NotDownloaded || got.DownloadPath != "" {
				t.Errorf("status %d path %q", got.DownloadStatus, got.DownloadPath)
			}
			if left, _ := filepath.Glob(filepath.Join(data, "*", "*")); len(left) != 0 {
				t.Errorf("files left behind: %v", left)
			}
		})
	}
}

func TestDownloadQueue_RefreshFollowsMovedEnclosures(t *testing.T) {
	notFound := httptest.NewServer(http.NotFoundHandler())
	defer notFound.Close()

	_, feeds := newLibrary(t)
	p := addPodcast(t, "Show", feeds.Show("s", "Show", fakefeed.Ep("s", 1, 1, "e")))
	item := addEpisode(t, db.PodcastItem{PodcastID: p.ID, Title: "e", GUID: "s-guid-1",
		FileURL: notFound.URL + "/dead.mp3", DownloadStatus: db.NotDownloaded})

	downloadQueue(t)
	if got := reload(item.ID); got.DownloadStatus != db.NotDownloaded {
		t.Fatalf("status %d, want still queued", got.DownloadStatus)
	}

	refresh(t, p, false)
	downloadQueue(t)

	got := reload(item.ID)
	if got.DownloadStatus != db.Downloaded || got.FileURL != feeds.URL+"/media/s-1.mp3" ||
		read(got.DownloadPath) != fakefeed.Audio("/media/s-1.mp3") || feeds.Hits("/media/s-1.mp3") != 1 {
		t.Errorf("episode not healed: %+v", got)
	}
}

func TestDownloadQueue_MalformedURLsStayQueued(t *testing.T) {
	for _, raw := range []string{"http://[::1", "100%.mp3", "javascript:alert(1)"} {
		t.Run(raw, func(t *testing.T) {
			newLibrary(t)
			p := addPodcast(t, "Show", "u")
			item := addEpisode(t, db.PodcastItem{PodcastID: p.ID, Title: "e", FileURL: raw, DownloadStatus: db.NotDownloaded})

			downloadQueue(t)

			if got := reload(item.ID); got.DownloadStatus != db.NotDownloaded || got.DownloadPath != "" {
				t.Errorf("status %d path %q", got.DownloadStatus, got.DownloadPath)
			}
		})
	}
}

func TestRemovePartialDownloads(t *testing.T) {
	data, _ := newLibrary(t)
	partial := filepath.Join(data, "Show", ".partial-123")
	episode := filepath.Join(data, "Show", "e.mp3")
	os.MkdirAll(filepath.Dir(partial), 0o755)
	os.WriteFile(partial, nil, 0o644)
	os.WriteFile(episode, nil, 0o644)

	service.RemovePartialDownloads()

	if _, err := os.Stat(partial); !os.IsNotExist(err) {
		t.Error("partial file was kept")
	}
	if _, err := os.Stat(episode); err != nil {
		t.Error("episode was removed")
	}
}

func TestPrefix_DateAndEpisodeNumber(t *testing.T) {
	newLibrary(t)
	p := addPodcast(t, "Show", "u")
	day := func(d int) time.Time { return time.Date(2024, 3, d, 23, 0, 0, 0, time.UTC) }
	second := addEpisode(t, db.PodcastItem{PodcastID: p.ID, PubDate: day(9)})
	addEpisode(t, db.PodcastItem{PodcastID: p.ID, PubDate: day(1)})

	for _, c := range []struct {
		number, date bool
		want         string
	}{{false, false, ""}, {true, false, "2"}, {false, true, "2024-03-09"}, {true, true, "2-2024-03-09"}} {
		got := service.GetPodcastPrefix(&second, &db.Setting{AppendEpisodeNumberToFileName: c.number, AppendDateToFileName: c.date})
		if got != c.want {
			t.Errorf("number=%v date=%v: prefix %q, want %q", c.number, c.date, got, c.want)
		}
	}
}

func TestCheckMissingFiles(t *testing.T) {
	for _, c := range []struct {
		dontRedownload bool
		want           db.DownloadStatus
	}{{false, db.NotDownloaded}, {true, db.Deleted}} {
		t.Run(fmt.Sprintf("dontRedownload=%v", c.dontRedownload), func(t *testing.T) {
			data, _ := newLibrary(t)
			configure(t, func(s *db.Setting) { s.DontDownloadDeletedFromDisk = c.dontRedownload })
			p := addPodcast(t, "Show", "u")
			here := addDownloaded(t, p, filepath.Join(data, "99% Invisible", "Who's-There.mp3"))
			missing := addDownloaded(t, p, filepath.Join(data, "99% Invisible", "Gone.mp3"))
			os.Remove(missing.DownloadPath)
			if err := service.CheckMissingFiles(); err != nil {
				t.Fatal(err)
			}
			if got := reload(here.ID); got.DownloadStatus != db.Downloaded || got.DownloadPath != here.DownloadPath {
				t.Errorf("a file that exists was marked %d", got.DownloadStatus)
			}
			if got := reload(missing.ID); got.DownloadStatus != c.want || got.DownloadPath != "" {
				t.Errorf("missing file: status %d path %q", got.DownloadStatus, got.DownloadPath)
			}
		})
	}
}

// two creates two podcasts with one downloaded episode each, plus artwork for the first podcast.
func two(t *testing.T, data string) (a, b db.Podcast, ea, eb db.PodcastItem) {
	a, b = addPodcast(t, "Alpha", "a"), addPodcast(t, "Beta", "b")
	ea = addDownloaded(t, a, filepath.Join(data, "Alpha", "One.mp3"))
	eb = addDownloaded(t, b, filepath.Join(data, "Beta", "One.mp3"))
	ea.LocalImage = filepath.Join(data, "Alpha", "images", "1.jpg")
	write(t, ea.LocalImage, "img")
	db.UpdatePodcastItem(&ea)

	return
}

func TestDeleteEpisodeFile(t *testing.T) {
	data, _ := newLibrary(t)
	_, _, ea, eb := two(t, data)
	for range 2 { // a file that's already missing is not an error
		if err := service.DeleteEpisodeFile(ea.ID); err != nil {
			t.Fatal(err)
		}
	}
	fakefeed.Eventually(t, "image removal", func() bool { return gone(ea.LocalImage) })
	if got := reload(ea.ID); got.DownloadStatus != db.Deleted || !gone(ea.DownloadPath) || read(eb.DownloadPath) != "original" {
		t.Errorf("status %d", got.DownloadStatus)
	}
}

func TestDismissEpisode_KeepsTheEpisodeButStopsRetryingIt(t *testing.T) {
	data, feeds := newLibrary(t)
	p := addPodcast(t, "Show", threeEpisodes(feeds))
	refresh(t, p, true)
	doomed := episodes(t, p)["s-guid-2"]

	if err := service.DismissEpisode(doomed.ID); err != nil {
		t.Fatal(err)
	}
	if got := reload(doomed.ID); got.DownloadStatus != db.Deleted {
		t.Fatalf("status = %d, want Deleted", got.DownloadStatus)
	}

	pending, err := db.GetPendingPodcastItems()
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range *pending {
		if item.ID == doomed.ID {
			t.Error("dismissed episode is still pending")
		}
	}

	downloadQueue(t)
	if got := reload(doomed.ID); got.DownloadStatus != db.Deleted || got.DownloadPath != "" {
		t.Errorf("dismissed episode was downloaded: %+v", got)
	}
	if got := reload(episodes(t, p)["s-guid-1"].ID); got.DownloadStatus != db.Downloaded {
		t.Error("the remaining episodes should still download")
	}

	refresh(t, p, false) // a feed refresh should not trigger a requeue
	if got := reload(doomed.ID); got.DownloadStatus != db.Deleted {
		t.Errorf("refresh re-queued the dismissed episode: %d", got.DownloadStatus)
	}

	if err := service.SetAllEpisodesToDownload(p.ID); err != nil {
		t.Fatal(err)
	}
	if got := reload(doomed.ID); got.DownloadStatus != db.NotDownloaded {
		t.Errorf("download-all did not re-queue the episode: %d", got.DownloadStatus)
	}

	downloaded := addDownloaded(t, p, filepath.Join(data, "done.mp3"))
	if err := service.DismissEpisode(downloaded.ID); err == nil {
		t.Error("dismissing a downloaded episode should fail")
	}
	if err := service.DismissEpisode("does-not-exist"); err == nil {
		t.Error("dismissing a missing episode should fail")
	}
}

func TestDeletePodcastEpisodes_KeepsThePodcastAndItsHistory(t *testing.T) {
	data, _ := newLibrary(t)
	a, _, ea, eb := two(t, data)
	if err := service.DeletePodcastEpisodes(a.ID); err != nil {
		t.Fatal(err)
	}
	if !gone(ea.DownloadPath) || !gone(ea.LocalImage) || read(eb.DownloadPath) != "original" {
		t.Error("wrong files removed")
	}
	if service.GetPodcastById(a.ID).ID == "" || reload(ea.ID).DownloadStatus != db.Deleted {
		t.Error("podcast or episode record lost")
	}
}

func TestDeletePodcast(t *testing.T) {
	data, _ := newLibrary(t)
	a, b, _, eb := two(t, data)
	if err := service.DeletePodcast(a.ID, true); err != nil {
		t.Fatal(err)
	}
	if !gone(filepath.Join(data, "Alpha")) || len(episodes(t, a)) != 0 {
		t.Error("podcast not fully removed")
	}
	if read(eb.DownloadPath) != "original" || len(episodes(t, b)) != 1 {
		t.Error("the other podcast was affected")
	}
	if err := service.DeletePodcast("no-such-id", true); err == nil || read(eb.DownloadPath) != "original" {
		t.Error("deleting an unknown id must fail without touching files")
	}
}

// Current behavior, not desired: "keep files" still removes the podcast's folder.
func TestDeletePodcast_KeepFilesLeavesEverythingOnDisk(t *testing.T) {
	data, _ := newLibrary(t)
  a, _, ea, _ := two(t, data)
	notes := filepath.Join(data, "Alpha", "transcript.txt") // simulate random file in folder
	write(t, notes, "original")
	if err := service.DeletePodcast(a.ID, false); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{ea.DownloadPath, ea.LocalImage, notes} {
		if gone(path) {
			t.Errorf("%s was deleted", path)
		}
	}
	if len(episodes(t, a)) != 0 || service.GetPodcastById(a.ID).ID != "" {
		t.Error("the podcast is still in the library")
	}
}

func TestDeletePodcast_BlankTitleLeavesOtherFilesAlone(t *testing.T) {
	for _, title := range []string{"", "   "} {
		t.Run(fmt.Sprintf("%q", title), func(t *testing.T) {
			data, _ := newLibrary(t)
			neighbour := addDownloaded(t, addPodcast(t, "Neighbour", "n"), filepath.Join(data, "Neighbour", "One.mp3"))
			blank := addPodcast(t, title, "x")
			own := addDownloaded(t, blank, filepath.Join(data, "own.mp3"))
			if err := service.DeletePodcast(blank.ID, true); err != nil {
				t.Fatal(err)
			}

			if read(neighbour.DownloadPath) != "original" {
				t.Error("the other podcast's file was deleted")
			}

			if !gone(own.DownloadPath) || service.GetPodcastById(blank.ID).ID != "" {
				t.Error("the blank-titled podcast was not deleted")
			}
		})
	}
}

func TestDeletePodcast_SharedFolderKeepsTheOtherPodcastsFiles(t *testing.T) {
	data, _ := newLibrary(t)
	first, second := addPodcast(t, "News", "1"), addPodcast(t, "News", "2")
	mine := addDownloaded(t, first, filepath.Join(data, "News", "first.mp3"))
	theirs := addDownloaded(t, second, filepath.Join(data, "News", "second.mp3"))
	if err := service.DeletePodcast(first.ID, true); err != nil {
		t.Fatal(err)
	}

	if !gone(mine.DownloadPath) || read(theirs.DownloadPath) != "original" {
		t.Error("want only the deleted podcast's file removed")
	}
}

func TestDeletePodcast_UnusualTitlesStayInsideTheirOwnFolder(t *testing.T) {
	for _, title := range []string{"Это подкаст", "ゆるい話", "???", "...", "..", "/", "../..", "Normal"} {
		for _, deleteFiles := range []bool{true, false} {
			t.Run(fmt.Sprintf("%q/files=%v", title, deleteFiles), func(t *testing.T) {
				data, _ := newLibrary(t)
				keep := addDownloaded(t, addPodcast(t, "Neighbour", "n"), filepath.Join(data, "Neighbour", "One.mp3"))
				loose := filepath.Join(data, "loose-file")
				write(t, loose, "original")
				if err := service.DeletePodcast(addPodcast(t, title, "x").ID, deleteFiles); err != nil {
					t.Fatal(err)
				}
				if read(keep.DownloadPath) != "original" || read(loose) != "original" {
					t.Error("deleted files that belong to something else")
				}
			})
		}
	}
}

func TestUpdateAllFileSizes(t *testing.T) {
	data, feeds := newLibrary(t)
	p := addPodcast(t, "Show", "u")
	onDisk := addDownloaded(t, p, filepath.Join(data, "Show", "One.mp3"))
	remote := queue(t, p, feeds, "remote")
	unreachable := addEpisode(t, db.PodcastItem{PodcastID: p.ID, FileURL: "http://127.0.0.1:1/a.mp3"})

	service.UpdateAllFileSizes()

	for name, c := range map[string]struct {
		id   string
		want int
	}{
		"on disk":     {onDisk.ID, len("original")},
		"remote":      {remote.ID, len(fakefeed.Audio("/media/remote.mp3"))},
		"unreachable": {unreachable.ID, 0},
	} {
		if got := reload(c.id).FileSize; got != int64(c.want) {
			t.Errorf("%s: size %d, want %d", name, got, c.want)
		}
	}
}

// Current behavior, not desired: the job looks for a NULL local_image, but the app
// stores an empty string instead so episodes never get their image.
func TestDownloadMissingImages_SkipsEpisodesCreatedByTheApp(t *testing.T) {
	_, feeds := newLibrary(t)
	configure(t, func(s *db.Setting) { s.DownloadEpisodeImages = true })
	p := addPodcast(t, "Show", "u")
	item := addEpisode(t, db.PodcastItem{PodcastID: p.ID, Image: feeds.URL + "/img/e.jpg", DownloadStatus: db.Downloaded})
	if err := service.DownloadMissingImages(); err != nil {
		t.Fatal(err)
	}
	if reload(item.ID).LocalImage != "" || feeds.Hits("/img/e.jpg") != 0 {
		t.Error("the image was downloaded")
	}
}

func TestDownloadMissingImages_FetchesRowsWithNoValue(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		t.Run(fmt.Sprintf("enabled=%v", enabled), func(t *testing.T) {
			data, feeds := newLibrary(t)
			configure(t, func(s *db.Setting) { s.DownloadEpisodeImages = enabled })
			p := addPodcast(t, "Show", "u")
			item := addEpisode(t, db.PodcastItem{PodcastID: p.ID, Image: feeds.URL + "/img/e.jpg", DownloadStatus: db.Downloaded})
			db.DB.Exec("update podcast_items set local_image = null")
			if err := service.DownloadMissingImages(); err != nil {
				t.Fatal(err)
			}

			want := ""
			if enabled {
				want = filepath.Join(data, "Show", "images", item.ID+".jpg")
			}

			var got string
			db.DB.Raw("select coalesce(local_image, '') from podcast_items").Scan(&got)
			if got != want {
				t.Errorf("local image %q, want %q", got, want)
			}
		})
	}
}

func TestDownloadSingleEpisode_AlsoSavesItsImageWhenEnabled(t *testing.T) {
	_, feeds := newLibrary(t)
	configure(t, func(s *db.Setting) { s.DownloadEpisodeImages = true })
	p := addPodcast(t, "Show", "u")
	item := addEpisode(t, db.PodcastItem{PodcastID: p.ID, Title: "e", FileURL: feeds.URL + "/media/e.mp3", Image: feeds.URL + "/img/e.jpg"})
	if err := service.DownloadSingleEpisode(item.ID); err != nil {
		t.Fatal(err)
	}
	if got := reload(item.ID); got.DownloadStatus != db.Downloaded || read(got.LocalImage) == "" {
		t.Errorf("status %d, image %q", got.DownloadStatus, got.LocalImage)
	}
}

func TestOPML_ExportAndParse(t *testing.T) {
	newLibrary(t)
	addPodcast(t, `Q&A "Show"`, "https://example.com/feed?a=1&b=2")
	out, err := service.ExportOmpl(false, "")
	if err != nil {
		t.Fatal(err)
	}

	doc, err := service.ParseOpml(string(out))
	if err != nil {
		t.Fatal(err)
	}
	if o := doc.Body.Outline; len(o) != 1 || o[0].XmlUrl != "https://example.com/feed?a=1&b=2" || o[0].Title != `Q&A "Show"` {
		t.Errorf("exported %+v", o)
	}

	nested, err := service.ParseOpml(`<opml version="1.0"><body><outline text="group"><outline xmlUrl="u1"/></outline></body></opml>`)
	if err != nil || nested.Body.Outline[0].Outline[0].XmlUrl != "u1" {
		t.Errorf("nested outlines: %v %+v", err, nested)
	}
}

// refreshAndSettle also waits for the size lookups which would
// otherwise race with the next test that opens the database.
func refreshAndSettle(t *testing.T, p db.Podcast, newPodcast bool) {
	t.Helper()
	refresh(t, p, newPodcast)
	fakefeed.Eventually(t, "episode sizes", func() bool {
		var unsized int64
		db.DB.Model(&db.PodcastItem{}).Where("file_size = 0").Count(&unsized)

		return unsized == 0
	})
}

func storedEpisodes(t *testing.T, p db.Podcast) map[string][]string {
	t.Helper()
	var items []db.PodcastItem
	if err := db.GetAllPodcastItemsByPodcastId(p.ID, &items); err != nil {
		t.Fatal(err)
	}

	urls := map[string][]string{} // title -> file URLs
	for _, i := range items {
		urls[i.Title] = append(urls[i.Title], i.FileURL)
	}

	return urls
}

func withoutGUID(n int, title string) fakefeed.Episode {
	e := fakefeed.Ep("s", n, n, title)
	e.GUID = ""

	return e
}

func TestRefresh_FeedWithoutGUIDsAddsNewEpisodes(t *testing.T) {
	_, feeds := newLibrary(t)
	p := addPodcast(t, "Show", feeds.Show("s", "Show", withoutGUID(2, "B"), withoutGUID(1, "A")))
	refreshAndSettle(t, p, true)
	feeds.Publish("s", withoutGUID(3, "C"))
	refreshAndSettle(t, p, false)
	refreshAndSettle(t, p, false)

	want := map[string][]string{
		"A": {feeds.URL + "/media/s-1.mp3"},
		"B": {feeds.URL + "/media/s-2.mp3"},
		"C": {feeds.URL + "/media/s-3.mp3"},
	}
	if got := storedEpisodes(t, p); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestRefresh_FeedWithoutGUIDsFollowsMovedURLs(t *testing.T) {
	_, feeds := newLibrary(t)
	a, b := withoutGUID(1, "A"), withoutGUID(2, "B")
	p := addPodcast(t, "Show", feeds.Show("s", "Show", b, a))
	refreshAndSettle(t, p, true)
	a.AudioPath, b.AudioPath = "/media/cdn/a.mp3", "/media/cdn/b.mp3"
	feeds.Show("s", "Show", b, a)
	refreshAndSettle(t, p, false)

	want := map[string][]string{"A": {feeds.URL + a.AudioPath}, "B": {feeds.URL + b.AudioPath}}
	if got := storedEpisodes(t, p); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestRefresh_FeedWithoutGUIDsRepairsRewrittenURLs(t *testing.T) {
	_, feeds := newLibrary(t)
	p := addPodcast(t, "Show", feeds.Show("s", "Show", withoutGUID(2, "B"), withoutGUID(1, "A")))
	refreshAndSettle(t, p, true)
	db.DB.Exec("update podcast_items set file_url = ?", feeds.URL+"/media/s-2.mp3")
	refreshAndSettle(t, p, false)

	want := map[string][]string{"A": {feeds.URL + "/media/s-1.mp3"}, "B": {feeds.URL + "/media/s-2.mp3"}}
	if got := storedEpisodes(t, p); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestRefresh_FeedWithoutGUIDsKeepsTwinsApart(t *testing.T) {
	_, feeds := newLibrary(t)
	first, second := withoutGUID(1, "Part"), withoutGUID(1, "Part") // same title and date
	second.AudioPath = "/media/other.mp3"
	p := addPodcast(t, "Show", feeds.Show("s", "Show", first, second))
	refreshAndSettle(t, p, true)
	refreshAndSettle(t, p, false)

	got := storedEpisodes(t, p)["Part"]
	slices.Sort(got)
	if want := []string{feeds.URL + "/media/other.mp3", feeds.URL + "/media/s-1.mp3"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestDownloadQueue_HonorsTheConcurrencyLimit(t *testing.T) {
	for limit, wantPeak := range map[int]int32{-1: 1, 0: 1, 1: 1, 3: 3} {
		t.Run(fmt.Sprintf("limit=%d", limit), func(t *testing.T) {
			newLibrary(t)
			configure(t, func(s *db.Setting) { s.MaxDownloadConcurrency = limit })

			var active, peak, served atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				now := active.Add(1)
				for old := peak.Load(); now > old && !peak.CompareAndSwap(old, now); old = peak.Load() {
				}
				time.Sleep(50 * time.Millisecond) // long enough for downloads to overlap
				active.Add(-1)
				served.Add(1)
				w.Write([]byte("audio"))
			}))
			defer srv.Close()

			p := addPodcast(t, "Show", "u")
			for i := range 7 {
				title := fmt.Sprintf("Episode %d", i)
				addEpisode(t, db.PodcastItem{PodcastID: p.ID, Title: title, FileURL: fmt.Sprintf("%s/%d.mp3", srv.URL, i)})
			}

			downloadQueue(t)
			if served.Load() != 7 || peak.Load() != wantPeak {
				t.Errorf("served %d with peak %d, want 7 with peak %d", served.Load(), peak.Load(), wantPeak)
			}
		})
	}
}
