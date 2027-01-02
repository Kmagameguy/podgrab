package web_test

// These tests record what the app does today. Tests that involve known bugs
// are commented with things like: "Current behavior, not desired" just so they're
// captured. Remember to update or remove these tests once the bug(s) are addressed.

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kmagameguy/podgrab/internal/db"
	"github.com/kmagameguy/podgrab/internal/fakefeed"
	"github.com/kmagameguy/podgrab/internal/model"
	"github.com/kmagameguy/podgrab/internal/service"
	"github.com/kmagameguy/podgrab/internal/web"
	"golang.org/x/net/html"
)

func TestMain(m *testing.M) {
	// Templates and webassets are loaded relative to the repository root.
	if err := os.Chdir("../.."); err != nil {
		panic(err)
	}

	os.Exit(m.Run())
}

type app struct {
	t                 *testing.T
	url, config, data string
	feeds             *fakefeed.Server
}

func newApp(t *testing.T, password ...string) *app {
	t.Helper()
	a := &app{t: t, config: t.TempDir(), data: t.TempDir(), feeds: fakefeed.New(t)}
	t.Setenv("CONFIG", a.config)
	t.Setenv("DATA", a.data)
	t.Setenv("PASSWORD", strings.Join(password, ""))
	t.Setenv("PUID", "")
	t.Setenv("PGID", "")
	conn, err := db.Init()
	if err != nil {
		t.Fatal(err)
	}

	db.DB = conn
	db.Migrate()
	t.Cleanup(func() {
		if s, err := conn.DB(); err == nil {
			s.Close()
		}
	})
	srv := httptest.NewServer(web.NewRouter())
	t.Cleanup(srv.Close)
	a.url = srv.URL

	return a
}

var client = &http.Client{
	Timeout:       20 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// send makes a request without following redirects. headers are key/value pairs.
func (a *app) send(method, path, body string, headers ...string) (*http.Response, string) {
	a.t.Helper()
	req, err := http.NewRequest(method, a.url+path, strings.NewReader(body))
	if err != nil {
		a.t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}

	for i := 0; i+1 < len(headers); i += 2 {
		if headers[i] == "Host" {
			req.Host = headers[i+1]
		} else {
			req.Header.Set(headers[i], headers[i+1])
		}
	}

	res, err := client.Do(req)
	if err != nil {
		a.t.Fatalf("%s %s: %v", method, path, err)
	}

	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		a.t.Fatal(err)
	}

	return res, string(b)
}

func (a *app) ok(method, path, body string, headers ...string) string {
	a.t.Helper()
	res, out := a.send(method, path, body, headers...)
	if res.StatusCode >= 300 {
		a.t.Fatalf("%s %s: status %d: %s", method, path, res.StatusCode, out)
	}

	return out
}

func (a *app) json(path string, into any) {
	a.t.Helper()
	if err := json.Unmarshal([]byte(a.ok("GET", path, "")), into); err != nil {
		a.t.Fatalf("GET %s: %v", path, err)
	}
}

func (a *app) podcasts() (p []db.Podcast) {
	a.json("/podcasts", &p)

	return p
}

func (a *app) podcast(title string) db.Podcast {
	a.t.Helper()
	for _, p := range a.podcasts() {
		if p.Title == title {
			return p
		}
	}
	a.t.Fatalf("podcast %q is not in the library", title)

	return db.Podcast{}
}

func (a *app) episodes(title string) (e []db.PodcastItem) {
	a.t.Helper()
	a.json("/podcasts/"+a.podcast(title).ID+"/items", &e)

	return e
}

func (a *app) episode(title, guid string) db.PodcastItem {
	a.t.Helper()
	for _, e := range a.episodes(title) {
		if e.GUID == guid {
			return e
		}
	}
	a.t.Fatalf("no episode %q in %q", guid, title)

	return db.PodcastItem{}
}

func (a *app) show(slug, title string, n int) string {
	var eps []fakefeed.Episode
	for ; n >= 1; n-- {
		eps = append(eps, fakefeed.Ep(slug, n, n, fmt.Sprintf("Part %d", n)))
	}

	return a.feeds.Show(slug, title, eps...)
}

func (a *app) subscribe(slug, title string, n, wantDownloaded int) {
	a.t.Helper()
	a.ok("POST", "/podcasts", fmt.Sprintf(`{"url":%q}`, a.show(slug, title, n)))
	a.waitFor(title, wantDownloaded)
}

func (a *app) waitFor(title string, downloaded int) {
	a.t.Helper()
	fakefeed.Eventually(a.t, fmt.Sprintf("%d downloads for %q", downloaded, title), func() bool {
		_, noArt := os.Stat(service.GetPodcastLocalImagePath("art.jpg", title))
		return noArt == nil && a.podcast(title).DownloadedEpisodesCount == downloaded &&
			!db.GetLock("DownloadMissingEpisodes").IsLocked()
	})
}

func TestSubscribe_DownloadsTheFiveNewest(t *testing.T) {
	a := newApp(t)
	a.subscribe("s", "My Great Show", 7, 5)
	for n := 1; n <= 7; n++ {
		e := a.episode("My Great Show", fmt.Sprintf("s-guid-%d", n))
		if n <= 2 {
			if e.DownloadStatus != db.Deleted {
				t.Errorf("old episode %d: status %d, want skipped", n, e.DownloadStatus)
			}
		} else if want := filepath.Join(a.data, "My Great Show", fmt.Sprintf("Part-%d.mp3", n)); e.DownloadPath != want {
			t.Errorf("episode %d saved to %q, want %q", n, e.DownloadPath, want)
		}
	}
}

func TestSubscribe_RejectsDuplicatesAndBadFeeds(t *testing.T) {
	a := newApp(t)
	a.subscribe("s", "Show", 1, 1)
	for body, want := range map[string]int{
		fmt.Sprintf(`{"url":%q}`, a.feeds.FeedURL("s")):    409,
		fmt.Sprintf(`{"url":%q}`, a.feeds.FeedURL("nope")): 400,
		`{}`:        400,
		`{not json`: 400,
	} {
		if res, out := a.send("POST", "/podcasts", body); res.StatusCode != want || !strings.Contains(out, `"message"`) {
			t.Errorf("POST %s: %d %s, want %d", body, res.StatusCode, out, want)
		}
	}
	if _, out := a.send("POST", "/podcasts", `{}`); !strings.Contains(out, `url is required`) {
		t.Errorf("message for a missing url: %s", out)
	}
	if n := len(a.podcasts()); n != 1 {
		t.Errorf("%d podcasts, want 1", n)
	}
}

func TestEpisodeActions(t *testing.T) {
	a := newApp(t)
	a.subscribe("s", "Show", 7, 5)
	get := func() db.PodcastItem { return a.episode("Show", "s-guid-7") }
	base := "/podcastitems/" + get().ID

	a.ok("POST", base+"/markPlayed", "")
	a.ok("POST", base+"/bookmark", "")
	if e := get(); !e.IsPlayed || e.BookmarkDate.IsZero() {
		t.Errorf("played and bookmark not saved: %+v", e)
	}

	a.ok("POST", base+"/markUnplayed", "")
	a.ok("POST", base+"/unbookmark", "")
	if e := get(); e.IsPlayed || !e.BookmarkDate.IsZero() {
		t.Errorf("unplayed and unbookmark not saved: %+v", e)
	}

	file := get().DownloadPath
	a.ok("DELETE", base+"/file", "")
	fakefeed.Eventually(t, "delete", func() bool { return get().DownloadStatus == db.Deleted })
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Error("file still on disk after delete")
	}
	if res, _ := a.send("GET", base+"/file", ""); res.StatusCode != 302 || res.Header.Get("Location") != get().FileURL {
		t.Errorf("status %d, Location %q", res.StatusCode, res.Header.Get("Location"))
	}

	a.ok("POST", base+"/download", "")
	fakefeed.Eventually(t, "download again", func() bool { return get().DownloadStatus == db.Downloaded })

	a.ok("POST", "/podcasts/"+a.podcast("Show").ID+"/download", "")
	a.waitFor("Show", 7)
}

// Current behavior, not desired: every PATCH adds a copy of the podcast.
func TestPatchEpisode_AddsADuplicatePodcast(t *testing.T) {
	a := newApp(t)
	a.subscribe("s", "Show", 1, 1)
	original, e := a.podcast("Show"), a.episode("Show", "s-guid-1")

	a.ok("PATCH", "/podcastitems/"+e.ID, `{"isPlayed":true,"title":"Renamed"}`)
	if got := a.episode("Show", "s-guid-1"); !got.IsPlayed || got.Title != "Renamed" {
		t.Errorf("PATCH not applied: %+v", got)
	}

	all := a.podcasts()
	if len(all) != 2 {
		t.Fatalf("%d podcasts, want the original and its copy", len(all))
	}

	for _, p := range all {
		if p.ID != original.ID {
			a.ok("DELETE", "/podcasts/"+p.ID, "")
		}
	}
	if _, err := os.Stat(e.DownloadPath); err != nil {
		t.Errorf("deleting the copy removed the real podcast's file: %v", err)
	}
}

func TestEpisodeList_FiltersSortingAndPaging(t *testing.T) {
	a := newApp(t)
	a.subscribe("s", "Show", 7, 5)
	a.ok("POST", "/podcastitems/"+a.episode("Show", "s-guid-4").ID+"/markPlayed", "")
	id := a.podcast("Show").ID

	for query, want := range map[string]string{
		"":                               "7,6,5,4,3,2,1",
		"sorting=release_asc":            "1,2,3,4,5,6,7",
		"sorting=duration_asc&count=3":   "1,2,3",
		"isDownloaded=true":              "7,6,5,4,3",
		"isDownloaded=false":             "2,1",
		"isDownloaded=nil":               "7,6,5,4,3,2,1",
		"isPlayed=true":                  "4",
		"q=part%202":                     "2",
		"q=s-guid-3":                     "3", // search also matches GUIDs
		"count=3&page=2":                 "4,3,2",
		"count=abc&isPlayed=true":        "7,6,5,4,3,2,1", // a bad number breaks subsequent filters
		"podcastIds[]=" + id + "&q=rt+7": "7",
		"podcastIds[]=missing":           "",
		"tagIds[]=missing":               "",
	} {
		var out struct{ PodcastItems []db.PodcastItem }
		a.json("/podcastitems?"+query, &out)
		var got []string
		for _, e := range out.PodcastItems {
			got = append(got, strings.TrimPrefix(e.GUID, "s-guid-"))
		}
		if strings.Join(got, ",") != want {
			t.Errorf("?%s returned %v, want %s", query, got, want)
		}
	}
}

func TestDownloadsPage(t *testing.T) {
	a := newApp(t)
	a.subscribe("s", "Show", 2, 2)
	if _, body := a.send("GET", "/downloads", ""); !strings.Contains(body, "queue is empty") {
		t.Errorf("empty queue not reported: %s", body)
	}

	podID := a.podcast("Show").ID
	seed := func(title string, status db.DownloadStatus, size int64) string {
		item := db.PodcastItem{PodcastID: podID, Title: title, GUID: "tag:test-" + title, FileSize: size, DownloadStatus: status}
		if err := db.DB.Create(&item).Error; err != nil {
			a.t.Fatal(err)
		}

		return item.ID
	}
	stuck := seed("Stuck episode", db.NotDownloaded, 0)
	if _, body := a.send("GET", "/downloads", ""); !strings.Contains(body, "1 pending") || strings.Contains(body, "(0 bytes") {
		t.Errorf("summary should not claim a zero-byte total: %s", body)
	}

	time.Sleep(10 * time.Millisecond)
	other := seed("Other episode", db.NotDownloaded, 2048)
	done := seed("Done episode", db.Downloaded, 4096)

	_, body := a.send("GET", "/downloads", "")
	for _, want := range []string{"2 pending (2.00 KB)", "size unknown", "// Show", stuck, other, `data-episode="` + stuck + `"`,
		"/view?q=tag%3atest-Stuck%20episode#episode-" + stuck, `data-post="/podcastitems/` + stuck + `/dismiss"`} {
		if !strings.Contains(body, want) {
			t.Errorf("downloads page missing %q", want)
		}
	}
	for _, unwanted := range []string{"Done episode", done} {
		if strings.Contains(body, unwanted) {
			t.Errorf("downloads page lists %q", unwanted)
		}
	}
	if strings.Index(body, "Stuck episode") > strings.Index(body, "Other episode") {
		t.Error("queue is not ordered oldest-queued-first")
	}
}

func TestDismissPodcastItem(t *testing.T) {
	a := newApp(t)
	a.subscribe("s", "Show", 2, 2)
	podID := a.podcast("Show").ID
	seed := func(title string, status db.DownloadStatus) string {
		item := db.PodcastItem{PodcastID: podID, Title: title, GUID: "tag:test-" + title, DownloadStatus: status}
		if err := db.DB.Create(&item).Error; err != nil {
			a.t.Fatal(err)
		}

		return item.ID
	}
	stuck := seed("Stuck episode", db.NotDownloaded)
	done := seed("Done episode", db.Downloaded)

	a.ok("POST", "/podcastitems/"+stuck+"/dismiss", "")
	if e := a.episode("Show", "tag:test-Stuck episode"); e.DownloadStatus != db.Deleted {
		t.Errorf("status = %d, want Deleted", e.DownloadStatus)
	}
	if _, body := a.send("GET", "/downloads", ""); strings.Contains(body, "Stuck episode") {
		t.Error("dismissed episode is still in the queue")
	}

	res, body := a.send("POST", "/podcastitems/"+done+"/dismiss", "")
	if res.StatusCode != http.StatusBadRequest || !strings.Contains(body, "already downloaded") {
		t.Errorf("downloaded episode: status %d: %s", res.StatusCode, body)
	}
	if res, _ := a.send("POST", "/podcastitems/does-not-exist/dismiss", ""); res.StatusCode != http.StatusBadRequest {
		t.Errorf("missing episode: status %d", res.StatusCode)
	}
}

func TestPauseAndUnpause(t *testing.T) {
	a := newApp(t)
	a.subscribe("s", "Show", 1, 1)
	id := a.podcast("Show").ID

	a.ok("POST", "/podcasts/"+id+"/pause", "")
	a.feeds.Publish("s", fakefeed.Ep("s", 2, 2, "While paused"))
	service.RefreshEpisodes()
	if e := a.episode("Show", "s-guid-2"); !a.podcast("Show").IsPaused || e.DownloadStatus != db.Deleted {
		t.Errorf("paused podcast: episode status %d", e.DownloadStatus)
	}

	a.ok("POST", "/podcasts/"+id+"/unpause", "")
	a.feeds.Publish("s", fakefeed.Ep("s", 3, 3, "After unpausing"))
	service.RefreshEpisodes()
	a.waitFor("Show", 2)
	if a.episode("Show", "s-guid-3").DownloadStatus != db.Downloaded || a.episode("Show", "s-guid-2").DownloadStatus != db.Deleted {
		t.Error("only episodes published after unpausing should download")
	}
}

func TestTags(t *testing.T) {
	a := newApp(t)
	a.subscribe("s", "Show", 1, 1)
	a.ok("POST", "/tags", `{"label":"Tech","description":"d"}`)
	var tags []db.Tag
	a.json("/tags", &tags)
	if len(tags) != 1 || tags[0].Label != "Tech" || tags[0].Description != "d" {
		t.Fatalf("tags: %+v", tags)
	}

	id := tags[0].ID
	if res, out := a.send("POST", "/tags", `{"label":"Tech"}`); res.StatusCode != 409 || !strings.Contains(out, `"message"`) {
		t.Errorf("duplicate tag: %d %s", res.StatusCode, out)
	}

	link := "/podcasts/" + a.podcast("Show").ID + "/tags/" + id
	a.ok("POST", link, "")
	if got := a.podcast("Show").Tags; len(got) != 1 || got[0].ID != id {
		t.Errorf("podcast tags: %+v", got)
	}

	var tag db.Tag
	a.json("/tags/"+id, &tag)
	if tag.Label != "Tech" || !strings.Contains(a.ok("GET", "/tags/"+id+"/rss", ""), "Part 1") {
		t.Error("tag or its feed is wrong")
	}
	if !strings.Contains(a.ok("GET", "/player?tagIds="+id, ""), "Playing episodes with tag : Tech") {
		t.Error("player does not play by tag")
	}

	a.ok("DELETE", link, "")
	if n := len(a.podcast("Show").Tags); n != 0 {
		t.Errorf("%d tags left after removing", n)
	}

	a.ok("POST", link, "")
	if res, out := a.send("DELETE", "/tags/"+id, ""); res.StatusCode != 204 || out != "" {
		t.Errorf("delete tag: %d %q", res.StatusCode, out)
	}
	if len(a.podcast("Show").Tags) != 0 || a.ok("GET", "/tags", "") != "[]" {
		t.Error("tag or its link survived deletion")
	}
}

func TestSettings_EveryFieldIsSavedAndUsed(t *testing.T) {
	a := newApp(t)
	body := `{
	  "downloadOnAdd":true,
		"initialDownloadCount":1,
		"autoDownload":true,
		"appendDateToFileName":true,
		"appendEpisodeNumberToFileName":true,
		"darkMode":true,
		"downloadEpisodeImages":true,
		"generateNFOFile":true,
		"dontDownloadDeletedFromDisk":true,
		"baseUrl":"https://pods.example.com",
		"maxDownloadConcurrency":2,
		"userAgent":"mine/2"
	}`
	if out := a.ok("POST", "/settings", body); out != `{"message":"Success"}` {
		t.Errorf("response %s", out)
	}

	var want, got map[string]any
	json.Unmarshal([]byte(body), &want)
	saved, _ := json.Marshal(db.GetOrCreateSetting())
	json.Unmarshal(saved, &got)
	for field, v := range want {
		name := strings.ToUpper(field[:1]) + field[1:]
		if !reflect.DeepEqual(got[name], v) {
			t.Errorf("%s: saved %v, sent %v", field, got[name], v)
		}
	}

	a.subscribe("s", "Show", 3, 1)
	if got, want := a.episode("Show", "s-guid-3").DownloadPath, filepath.Join(a.data, "Show", "3-2024-03-03-Part-3.mp3"); got != want {
		t.Errorf("saved to %q, want %q", got, want)
	}
}

func TestSettings_AcceptFormPostsAndRejectBadValues(t *testing.T) {
	a := newApp(t)
	form := "application/x-www-form-urlencoded"
	a.ok("POST", "/settings", "userAgent=form%2F1&maxDownloadConcurrency=2&autoDownload=true", "Content-Type", form)
	if s := db.GetOrCreateSetting(); s.UserAgent != "form/1" || s.MaxDownloadConcurrency != 2 || !s.AutoDownload {
		t.Errorf("%+v", s)
	}
	for body, contentType := range map[string]string{
		"maxDownloadConcurrency=lots":     form,
		`{"initialDownloadCount":"five"}`: "application/json",
		"maxDownloadConcurrency=":         form, // a cleared field
		`{"maxDownloadConcurrency":-1}`:   "application/json",
	} {
		if res, _ := a.send("POST", "/settings", body, "Content-Type", contentType); res.StatusCode != 400 {
			t.Errorf("%s: status %d, want 400", body, res.StatusCode)
		}
	}
	if got := db.GetOrCreateSetting().MaxDownloadConcurrency; got != 2 {
		t.Errorf("a rejected post changed the limit to %d", got)
	}
}

func (a *app) upload(opml string) (*http.Response, string) {
	a.t.Helper()
	var body strings.Builder
	w := multipart.NewWriter(&body)
	part, _ := w.CreateFormFile("file", "subs.opml")
	part.Write([]byte(opml))
	w.Close()

	return a.send("POST", "/opml", body.String(), "Content-Type", w.FormDataContentType())
}

func TestOPML_ExportThenImportRestoresSubscriptions(t *testing.T) {
	a := newApp(t)
	a.subscribe("one", "First", 2, 2)
	a.subscribe("two", "Second", 1, 1)
	opml := a.ok("GET", "/opml", "")
	if !strings.Contains(a.ok("GET", "/opml?usePodgrabLink=true", ""), a.url+"/podcasts/"+a.podcast("Second").ID+"/rss") {
		t.Error("podgrab links missing from export")
	}

	for _, p := range a.podcasts() {
		a.ok("DELETE", "/podcasts/"+p.ID, "")
	}
	if res, out := a.upload(opml); res.StatusCode != 200 || out != `{"success":"File uploaded"}` {
		t.Fatalf("import: %d %s", res.StatusCode, out)
	}

	a.waitFor("First", 2)
	a.waitFor("Second", 1)
	if res, _ := a.upload("not xml"); res.StatusCode != 400 {
		t.Errorf("bad file: status %d", res.StatusCode)
	}
}

// Current behavior, not desired: posting no file causes a panic which raises a 500.
func TestOPML_UploadWithoutAFileIs500AndTheServerSurvives(t *testing.T) {
	a := newApp(t)
	if res, _ := a.send("POST", "/opml", ""); res.StatusCode != 500 {
		t.Errorf("status %d, want 500", res.StatusCode)
	}

	a.ok("GET", "/", "")
}

func TestRSS_GUIDsAndFileLinks(t *testing.T) {
	a := newApp(t)
	a.subscribe("s", "Show", 2, 2)
	for _, path := range []string{"/rss", "/podcasts/" + a.podcast("Show").ID + "/rss"} {
		var feed struct {
			Items []struct {
				GUID      string `xml:"guid"`
				Enclosure struct {
					URL string `xml:"url,attr"`
				} `xml:"enclosure"`
			} `xml:"channel>item"`
		}
		if err := xml.Unmarshal([]byte(a.ok("GET", path, "")), &feed); err != nil || len(feed.Items) != 2 {
			t.Fatalf("%s: %v, %d items", path, err, len(feed.Items))
		}

		for _, item := range feed.Items {
			if want := a.url + "/podcastitems/" + item.GUID + "/file"; item.Enclosure.URL != want {
				t.Errorf("%s: enclosure %q, want %q", path, item.Enclosure.URL, want)
			}
		}
		if got, want := feed.Items[0].GUID, a.episode("Show", "s-guid-2").ID; got != want {
			t.Errorf("%s: GUID %q, want the episode ID %q", path, got, want)
		}
	}
}

// Current behavior, partially not desired: the host is taken from X-Forwarded-For, which
// normally matches the client's address but may not always do so.
func TestRSS_LinkHostFollowsTheRequest(t *testing.T) {
	a := newApp(t)
	a.subscribe("s", "Show", 1, 1)
	expect := func(prefix string, headers ...string) {
		t.Helper()
		for _, p := range []string{"/rss", "/opml?usePodgrabLink=true"} {
			if _, body := a.send("GET", p, "", headers...); !strings.Contains(body, prefix+"/podcast") {
				t.Errorf("%s with %v: links do not start with %q", p, headers, prefix)
			}
		}
	}
	expect(a.url)
	expect("http://nas.local:9000", "Host", "nas.local:9000")
	expect("https://nas.local", "Host", "nas.local", "X-Forwarded-Proto", "https")
	expect("http://via-xhost", "X-Host", "via-xhost")
	expect("http://10.1.2.3", "X-Host", "via-xhost", "X-Forwarded-For", "10.1.2.3")
	a.ok("POST", "/settings", `{"baseUrl":"https://pods.example.com","maxDownloadConcurrency":5}`)
	expect("https://pods.example.com", "Host", "nas.local", "X-Forwarded-For", "10.1.2.3")
}

// A template error part-way through still returns 200, so also check pages are complete.
func TestPages_Render(t *testing.T) {
	a := newApp(t)
	a.subscribe("s", "My Great Show", 7, 5)
	a.ok("POST", "/tags", `{"label":"Favourites"}`)
	id := a.podcast("My Great Show").ID
	for path, contains := range map[string]string{
		"/":                         "My Great Show",
		"/add":                      "",
		"/episodes":                 "",
		"/episodes?page=abc":        "",
		"/downloads":                "",
		"/allTags":                  "Favourites",
		"/settings":                 "",
		"/backups":                  "",
		"/player":                   "",
		"/player?podcastId=" + id:   "Part 7",
		"/podcasts/" + id + "/view": "Part 7",
		"/podcasts/" + id + "/view?page=2&count=3": "Part 4",
	} {
		res, body := a.send("GET", path, "")
		if res.StatusCode != 200 || !strings.HasSuffix(strings.TrimSpace(body), "</html>") || !strings.Contains(body, contains) {
			t.Errorf("%s: status %d, page incomplete or missing %q", path, res.StatusCode, contains)
		}
	}
}

func TestRoutes_UnknownPathsAndWrongMethodsAre404(t *testing.T) {
	a := newApp(t)
	for _, r := range [][2]string{
		{"GET", "/nope"},
		{"GET", "/podcasts/x/nope"},
		{"PUT", "/podcasts"},
		{"DELETE", "/settings"},
		{"POST", "/"},
		{"OPTIONS", "/podcasts"},
		{"POST", "/rss"},
		{"GET", "/nope/"},
	} {
		if res, _ := a.send(r[0], r[1], ""); res.StatusCode != 404 {
			t.Errorf("%s %s: status %d, want 404", r[0], r[1], res.StatusCode)
		}
	}
}

func TestRoutes_Redirects(t *testing.T) {
	a := newApp(t)
	for _, c := range []struct {
		method, path, location string
		status                 int
	}{
		{"GET", "/podcasts/", "/podcasts", 301},
		{"GET", "/rss/", "/rss", 301},
		{"GET", "/podcasts/x/rss/", "/podcasts/x/rss", 301},
		{"GET", "/podcastitems/?count=2", "/podcastitems?count=2", 301},
		{"POST", "/settings/", "/settings", 307},
		{"GET", "/assets", "/assets/", 301},
		{"GET", "/webassets", "/webassets/", 301},
		{"GET", "//podcasts", "/podcasts", 307},
		{"GET", "/assets//x.mp3", "/assets/x.mp3", 307},
	} {
		res, _ := a.send(c.method, c.path, "")
		if res.StatusCode != c.status || res.Header.Get("Location") != c.location {
			t.Errorf("%s %s: %d %q, want %d %q", c.method, c.path, res.StatusCode, res.Header.Get("Location"), c.status, c.location)
		}
	}
}

// Several GET links mutate data. HEAD requests from e.g. link checkers must not run the mutations.
func TestRoutes_GETCannotChangeData(t *testing.T) {
	a := newApp(t)
	a.subscribe("s", "Show", 1, 1)
	e, id := a.episode("Show", "s-guid-1"), a.podcast("Show").ID
	episode, podcast := "/podcastitems/"+e.ID+"/", "/podcasts/"+id+"/"
	for _, p := range []string{
		episode + "delete", episode + "download", episode + "markPlayed", episode + "markUnplayed",
		episode + "bookmark", episode + "unbookmark", podcast + "download", podcast + "pause", podcast + "unpause",
	} {
		if res, _ := a.send("GET", p, ""); res.StatusCode != 404 {
			t.Errorf("GET %s: status %d, want 404", p, res.StatusCode)
		}
	}
	if got := a.episode("Show", "s-guid-1"); got.IsPlayed || !got.BookmarkDate.IsZero() || a.podcast("Show").IsPaused {
		t.Error("a GET request changed data")
	}
}

func TestPages_ScriptsComeOnlyFromTheApp(t *testing.T) {
	a := newApp(t)
	hostile := `<img src=x onerror=alert(1)>`
	a.feeds.Show("s", "Show "+hostile, fakefeed.Ep("s", 1, 1, "Title </script><script>alert(2)</script>"))
	a.ok("POST", "/podcasts", `{"url":"`+a.feeds.FeedURL("s")+`"}`)
	a.waitFor("Show "+hostile, 1)
	id := a.podcast("Show " + hostile).ID

	for _, p := range []string{"/", "/add", "/episodes", "/player", "/allTags", "/settings", "/backups", "/podcasts/" + id + "/view"} {
		res, body := a.send("GET", p, "")
		if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self';") {
			t.Errorf("%s: policy %q", p, csp)
		}
		page, err := html.Parse(strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		for n := range page.Descendants() {
			if n.Type != html.ElementNode {
				continue
			}
			attrs := map[string]string{}
			for _, attr := range n.Attr {
				attrs[attr.Key] = attr.Val
				if strings.HasPrefix(attr.Key, "on") {
					t.Errorf("%s: <%s> has an inline handler %s", p, n.Data, attr.Key)
				}
			}
			if n.Data == "script" && attrs["src"] == "" && attrs["type"] != "application/json" {
				t.Errorf("%s: inline script", p)
			}
			if n.Data == "img" && attrs["src"] == "x" {
				t.Errorf("%s: markup from the feed became an element", p)
			}
		}
	}
}

func TestStaticFiles_UIIsRevalidated(t *testing.T) {
	a := newApp(t)
	page := a.ok("GET", "/", "")
	for _, file := range []string{"/webassets/css/base.css", "/webassets/css/app.css", "/webassets/js/app.js"} {
		if !strings.Contains(page, `"`+file+`"`) {
			t.Errorf("page does not load %s", file)
		}
	}
	for _, file := range []string{"/webassets/js/app.js", "/webassets/js/ui.js", "/webassets/vendor/htmx.esm.min.js", "/webassets/vendor/icons.svg"} {
		res, _ := a.send("GET", file, "")
		if res.StatusCode != 200 || res.Header.Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: status %d, Cache-Control %q", file, res.StatusCode, res.Header.Get("Cache-Control"))
		}
		again, _ := a.send("GET", file, "", "If-Modified-Since", res.Header.Get("Last-Modified"))
		if again.StatusCode != 304 {
			t.Errorf("%s: revalidation status %d, want 304", file, again.StatusCode)
		}
	}
}

func TestCrossOriginRequests(t *testing.T) {
	a := newApp(t)

	for name, test := range map[string]struct {
		headers []string
		allowed bool
	}{
		"another site":               {[]string{"Sec-Fetch-Site", "cross-site"}, false},
		"same host, other port":      {[]string{"Sec-Fetch-Site", "same-site"}, false},
		"another site, plain HTTP":   {[]string{"Origin", "http://evil.example"}, false},
		"sandboxed frame":            {[]string{"Origin", "null"}, false},
		"this app":                   {[]string{"Sec-Fetch-Site", "same-origin"}, true},
		"this app, plain HTTP":       {[]string{"Origin", a.url}, true},
		"script, no browser headers": {nil, true},
	} {
		t.Run(name, func(t *testing.T) {
			a.t = t
			label := `{"label":"` + name + `"}`
			res, body := a.send("POST", "/tags", label, test.headers...)
			created := strings.Contains(a.ok("GET", "/tags", ""), name)
			if created != test.allowed || (res.StatusCode == 403) == test.allowed {
				t.Errorf("status %d, created %v, want allowed %v", res.StatusCode, created, test.allowed)
			}
			// The page shows "message" to the user.
			if !test.allowed && !strings.Contains(body, `"message":`) {
				t.Errorf("refusal has no message: %s", body)
			}
		})
	}

	a.t = t
	if res, _ := a.send("DELETE", "/tags/anything", "", "Sec-Fetch-Site", "cross-site"); res.StatusCode != 403 {
		t.Errorf("cross-site DELETE: status %d, want 403", res.StatusCode)
	}
	if res, _ := a.send("GET", "/tags", "", "Sec-Fetch-Site", "cross-site"); res.StatusCode != 200 {
		t.Errorf("cross-site GET, such as following a link: status %d, want 200", res.StatusCode)
	}
}

func TestHomePage_WelcomesAnEmptyLibrary(t *testing.T) {
	a := newApp(t)
	if body := a.ok("GET", "/", ""); !strings.Contains(body, "Welcome") {
		t.Error("no welcome message with no podcasts")
	}
}

// Saving the settings form unchanged must be a no-op.
func TestSettingsForm_RoundTrips(t *testing.T) {
	a := newApp(t)
	a.ok(
		"POST",
		"/settings",
		`{
		"downloadOnAdd":true,
		"initialDownloadCount":3,
		"autoDownload":true,
		"darkMode":true,
		"appendDateToFileName":true,
		"appendEpisodeNumberToFileName":true,
		"downloadEpisodeImages":true,
		"generateNFOFile":true,
		"dontDownloadDeletedFromDisk":true,
		"baseUrl":"http://pod.example",
		"maxDownloadConcurrency":4,
		"userAgent":"agent/1"
		}`,
		"Content-Type", "application/json",
	)

	form := func() url.Values {
		page, err := html.Parse(strings.NewReader(a.ok("GET", "/settings", "")))
		if err != nil {
			t.Fatal(err)
		}
		values := url.Values{}
		for n := range page.Descendants() {
			attrs := map[string]string{}
			for _, attr := range n.Attr {
				attrs[attr.Key] = attr.Val
			}
			if _, checked := attrs["checked"]; n.Data == "input" && attrs["name"] != "" && (attrs["type"] != "checkbox" || checked) {
				values.Set(attrs["name"], attrs["value"])
			}
		}

		return values
	}

	before := form()
	if len(before) != 12 {
		t.Fatalf("form has %d fields, want 12: %v", len(before), before)
	}
	a.ok("POST", "/settings", before.Encode(), "Content-Type", "application/x-www-form-urlencoded")
	if after := form(); !reflect.DeepEqual(before, after) {
		t.Errorf("settings changed:\nbefore %v\nafter  %v", before, after)
	}
}

func TestBackupsPage_ListsBackups(t *testing.T) {
	a := newApp(t)
	name, err := service.CreateBackup()
	if err != nil {
		t.Fatal(err)
	}
	body := a.ok("GET", "/backups", "")
	if !strings.Contains(body, filepath.Base(name)) || !strings.HasSuffix(strings.TrimSpace(body), "</html>") {
		t.Errorf("backup %q not listed in a complete page", name)
	}
}

func TestSearchResultsPage(t *testing.T) {
	a := newApp(t)
	feed := a.show("s", "Show", 1)
	a.subscribe("s", "Show", 1, 1)
	real := web.SearchProviders["itunes"]
	t.Cleanup(func() { web.SearchProviders["itunes"] = real })
	web.SearchProviders["itunes"] = stubSearch{
		{Title: "Saved one", URL: feed},
		{Title: "<b>New one</b>", URL: "http://example.test/feed.xml"},
	}

	body := a.ok("GET", "/add?q=x&searchSource=itunes", "")
	for _, want := range []string{"Saved one", "Already Added", "&lt;b&gt;New one", `data-add="http://example.test/feed.xml"`} {
		if !strings.Contains(body, want) {
			t.Errorf("results page is missing %q", want)
		}
	}
}

type stubSearch []model.CommonSearchResultModel

func (s stubSearch) Query(string) []*model.CommonSearchResultModel {
	results := make([]*model.CommonSearchResultModel, len(s))
	for i := range s {
		copied := s[i]
		results[i] = &copied
	}

	return results
}

func TestUIFragments(t *testing.T) {
	a := newApp(t)
	a.subscribe("s", "Show", 1, 1)
	e, id := a.episode("Show", "s-guid-1"), a.podcast("Show").ID
	a.ok("POST", "/tags", `{"label":"Unused"}`)

	if row := a.ok("GET", "/ui/episodes/"+e.ID, ""); !strings.Contains(row, `data-episode="`+e.ID+`"`) || !strings.Contains(row, `id="episode-`+e.ID+`"`) || strings.Contains(row, "<html") {
		t.Errorf("episode row: %s", row)
	}
	if editor := a.ok("GET", "/ui/podcasts/"+id+"/tags", ""); !strings.Contains(editor, "Unused") {
		t.Errorf("tag editor: %s", editor)
	}
	for _, p := range []string{"/ui/episodes/missing", "/ui/podcasts/missing/tags"} {
		if res, _ := a.send("GET", p, ""); res.StatusCode != 404 {
			t.Errorf("%s: status %d, want 404", p, res.StatusCode)
		}
	}
}

func TestRoutes_HEADNeverRunsAHandler(t *testing.T) {
	a := newApp(t)
	a.subscribe("s", "Show", 1, 1)
	e, id := a.episode("Show", "s-guid-1"), a.podcast("Show").ID
	for _, p := range []string{"/podcastitems/" + e.ID + "/file", "/podcasts/" + id + "/rss", "/podcasts", "/"} {
		if res, _ := a.send("HEAD", p, ""); res.StatusCode != 404 {
			t.Errorf("HEAD %s: status %d, want 404", p, res.StatusCode)
		}
	}

	time.Sleep(200 * time.Millisecond)
	if _, err := os.Stat(e.DownloadPath); err != nil || a.podcast("Show").IsPaused {
		t.Error("a HEAD request changed data")
	}
	if res, _ := a.send("HEAD", "/webassets/blank.png", ""); res.StatusCode != 200 {
		t.Errorf("HEAD on a static file: status %d", res.StatusCode)
	}
}

func TestRoutes_HeadersAndContentTypes(t *testing.T) {
	a := newApp(t)
	a.subscribe("s", "Show", 1, 1)
	file := "/podcastitems/" + a.episode("Show", "s-guid-1").ID + "/file"
	for path, contentType := range map[string]string{
		"/podcasts":               "application/json; charset=utf-8",
		"/rss":                    "application/xml; charset=utf-8",
		"/":                       "text/html; charset=utf-8",
		"/opml":                   "text/xml",
		file:                      "application/octet-stream",
		"/assets/Show/Part-1.mp3": "audio/mpeg",
	} {
		res, _ := a.send("GET", path, "")
		if got := res.Header.Get("Content-Type"); got != contentType {
			t.Errorf("%s: Content-Type %q, want %q", path, got, contentType)
		}
		if res.Header.Get("X-Clacks-Overhead") != "GNU Terry Pratchett" {
			t.Errorf("%s: X-Clacks-Overhead missing", path)
		}
	}

	for path, disposition := range map[string]string{
		file:    "attachment; filename=Part-1.mp3",
		"/opml": "attachment; filename=podgrab-export.opml",
	} {
		if res, _ := a.send("GET", path, ""); res.Header.Get("Content-Disposition") != disposition {
			t.Errorf("%s: Content-Disposition %q", path, res.Header.Get("Content-Disposition"))
		}
	}
}

func TestRoutes_BadAndMissingInput(t *testing.T) {
	a := newApp(t)
	a.subscribe("s", "Show", 1, 1)
	id := a.podcast("Show").ID
	for _, c := range []struct {
		method, path, body string
		status             int
		contains           string // "" with status 200 means the body is empty
	}{
		{"POST", "/tags", `{}`, 400, `"message"`},
		{"PATCH", "/podcastitems/missing", `{}`, 400, `Invalid request`},
		{"GET", "/podcasts/missing", "", 200, `"ID":""`},
		{"GET", "/podcasts/missing/rss", "", 400, `Invalid request`},
		{"GET", "/podcasts/missing/view", "", 400, `{}`},
		{"GET", "/podcasts/" + id + "/view?page=abc", "", 400, "null"},
		{"POST", "/podcasts/missing/pause", "", 400, `{}`},
		{"GET", "/podcasts/missing/image", "", 200, ""},
		{"GET", "/podcastitems/missing/file", "", 200, ""},
		{"GET", "/tags/missing", "", 200, ""},
		{"GET", "/search", "", 200, ""},
		{"DELETE", "/podcasts/missing", "", 204, ""},
	} {
		res, body := a.send(c.method, c.path, c.body)
		if res.StatusCode != c.status || !strings.Contains(body, c.contains) || (c.status == 200 && c.contains == "" && body != "") {
			t.Errorf("%s %s %s: %d %.100q, want %d %q", c.method, c.path, c.body, res.StatusCode, body, c.status, c.contains)
		}
	}
}

func TestStaticFiles(t *testing.T) {
	a := newApp(t)
	a.subscribe("s", "My Great Show", 1, 1)
	asset := "/assets/My%20Great%20Show/Part-1.mp3"
	if res, body := a.send("GET", asset, ""); res.StatusCode != 200 || body != fakefeed.Audio("/media/s-1.mp3") {
		t.Errorf("%s: %d %q", asset, res.StatusCode, body)
	}

	// Seeking in the player relies on range requests.
	for _, p := range []string{asset, "/podcastitems/" + a.episode("My Great Show", "s-guid-1").ID + "/file"} {
		if res, body := a.send("GET", p, "", "Range", "bytes=0-4"); res.StatusCode != 206 || body != "audio" {
			t.Errorf("range request %s: %d %q", p, res.StatusCode, body)
		}
	}

	// No directory listings.
	for _, p := range []string{"/assets/", "/assets/My%20Great%20Show/", "/assets/My%20Great%20Show", "/webassets/"} {
		res, body := a.send("GET", p, "")
		if res.StatusCode == 200 || strings.Contains(body, "Part-1") || strings.Contains(body, "My%20Great") || strings.Contains(body, "blank.png") {
			t.Errorf("%s exposes a directory: %d %q", p, res.StatusCode, body)
		}
	}

	for _, p := range []string{"/assets/missing.mp3", "/assets/%2e%2e/%2e%2e/etc/passwd"} {
		if res, body := a.send("GET", p, ""); res.StatusCode != 404 || strings.Contains(body, "root:") {
			t.Errorf("%s: status %d", p, res.StatusCode)
		}
	}
}

func TestStaticFiles_BackupsCanBeDownloadedButNotListed(t *testing.T) {
	a := newApp(t)
	name := "podgrab_backup_2024.01.01_000000.tar.gz"
	os.MkdirAll(filepath.Join(a.config, "backups"), 0o777)
	os.WriteFile(filepath.Join(a.config, "backups", name), []byte("backup"), 0o666)
	prefix := filepath.ToSlash(filepath.Join(a.config, "backups"))
	if res, body := a.send("GET", prefix+"/"+name, ""); res.StatusCode != 200 || body != "backup" {
		t.Errorf("backup download: %d", res.StatusCode)
	}
	if res, _ := a.send("GET", prefix+"/", ""); res.StatusCode != 404 {
		t.Errorf("backup listing: %d", res.StatusCode)
	}
	if !strings.Contains(a.ok("GET", "/backups", ""), prefix+"/"+name) {
		t.Error("backups page does not link to the file")
	}
}

func TestPassword(t *testing.T) {
	a := newApp(t, "hunter2")
	os.WriteFile(filepath.Join(a.data, "private.mp3"), []byte("secret"), 0o666)
	right := "Basic cG9kZ3JhYjpodW50ZXIy" // podgrab:hunter2
	for _, p := range []string{"/", "/settings", "/podcasts", "/rss", "/opml", "/assets/private.mp3", "/webassets/blank.png"} {
		res, _ := a.send("GET", p, "")
		if res.StatusCode != 401 || res.Header.Get("WWW-Authenticate") != `Basic realm="Authorization Required"` {
			t.Errorf("%s without a password: %d %q", p, res.StatusCode, res.Header.Get("WWW-Authenticate"))
		}
		a.ok("GET", p, "", "Authorization", right)
	}

	for _, wrong := range []string{"Basic cG9kZ3JhYjp3cm9uZw==", "Basic YWRtaW46aHVudGVyMg==", "Bearer hunter2", "Basic !!!"} {
		if res, _ := a.send("GET", "/", "", "Authorization", wrong); res.StatusCode != 401 {
			t.Errorf("Authorization %q: status %d", wrong, res.StatusCode)
		}
	}
	if res, _ := a.send("GET", "/nope", ""); res.StatusCode != 404 {
		t.Errorf("unknown path without a password: %d", res.StatusCode)
	}
}

func TestPlayQueue(t *testing.T) {
	a := newApp(t)
	a.subscribe("s", "Show", 2, 2)
	item, podcast := a.episode("Show", "s-guid-1"), a.podcast("Show")
	for _, query := range []string{"itemIds=" + item.ID, "podcastId=" + podcast.ID} {
		if body := a.ok("GET", "/ui/queue?"+query, ""); !strings.Contains(body, item.ID) {
			t.Errorf("%s: %.200s", query, body)
		}
	}
}

func TestEpisodeImage_FallsBackToThePodcastCover(t *testing.T) {
	a := newApp(t)
	a.subscribe("s", "Show", 1, 1)
	podcast, item := a.podcast("Show"), a.episode("Show", "s-guid-1")
	image := "/podcastitems/" + item.ID + "/image"
	redirect := func(path, to string) {
		t.Helper()
		if res, _ := a.send("GET", path, ""); res.StatusCode != 302 || res.Header.Get("Location") != to {
			t.Errorf("GET %s: %d %q, want a redirect to %q", path, res.StatusCode, res.Header.Get("Location"), to)
		}
	}

	if body := a.ok("GET", image, ""); body != "image-bytes-for:/img/s.jpg" {
		t.Errorf("got %q, want the podcast cover", body)
	}

	os.Remove(service.GetPodcastLocalImagePath(podcast.Image, podcast.Title))
	redirect(image, podcast.Image)

	db.DB.Model(&db.PodcastItem{}).Where("id = ?", item.ID).Update("image", "http://example.test/episode.jpg")
	redirect(image, "http://example.test/episode.jpg")

	db.DB.Model(&db.PodcastItem{}).Where("id = ?", item.ID).Update("image", "")
	db.DB.Model(&db.Podcast{}).Where("id = ?", podcast.ID).Update("image", "")
	redirect(image, "/webassets/blank.png")
	redirect("/podcasts/"+podcast.ID+"/image", "/webassets/blank.png")
}
