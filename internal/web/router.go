package web

import (
	"fmt"
	"html/template"
	"net/http"
	"os"
	"path"
	"slices"
	"time"

	"github.com/kmagameguy/podgrab/internal/db"
	"github.com/kmagameguy/podgrab/internal/service"
)

var Version = "dev"

func NewRouter() http.Handler {
	funcMap := template.FuncMap{
		"contains": slices.Contains[[]string],
		"removeStartingSlash": func(raw string) string {
			fmt.Println(raw)
			if string(raw[0]) == "/" {
				return raw
			}

			return "/" + raw
		},
		"isDateNull": func(raw time.Time) bool {
			return raw.IsZero()
		},
		"formatDate": func(raw time.Time) string {
			if raw.IsZero() {
				return ""
			}

			return raw.Format("Jan 2 2006")
		},
		"naturalDate": func(raw time.Time) string {
			return service.NatualTime(time.Now(), raw)
		},
		"latestEpisodeDate": func(podcastItems []db.PodcastItem) string {
			var latest time.Time
			for _, item := range podcastItems {
				if item.PubDate.After(latest) {
					latest = item.PubDate
				}
			}

			return latest.Format("Jan 2 2006")
		},
		"downloadedEpisodes": func(podcastItems []db.PodcastItem) int {
			count := 0
			for _, item := range podcastItems {
				if item.DownloadStatus == db.Downloaded {
					count++
				}
			}

			return count
		},
		"downloadingEpisodes": func(podcastItems []db.PodcastItem) int {
			count := 0
			for _, item := range podcastItems {
				if item.DownloadStatus == db.NotDownloaded {
					count++
				}
			}

			return count
		},
		"formatFileSize": func(inputSize int64) string {
			size := float64(inputSize)
			const divisor float64 = 1024
			if size < divisor {
				return fmt.Sprintf("%.0f bytes", size)
			}

			size = size / divisor
			if size < divisor {
				return fmt.Sprintf("%.2f KB", size)
			}

			size = size / divisor
			if size < divisor {
				return fmt.Sprintf("%.2f MB", size)
			}

			size = size / divisor
			if size < divisor {
				return fmt.Sprintf("%.2f GB", size)
			}

			size = size / divisor
			return fmt.Sprintf("%.2f TB", size)
		},
		"formatDuration": func(total int) string {
			if total <= 0 {
				return ""
			}

			mins := total / 60
			secs := total % 60
			hrs := 0
			if mins >= 60 {
				hrs = mins / 60
				mins = mins % 60
			}
			if hrs > 0 {
				return fmt.Sprintf("%02d:%02d:%02d", hrs, mins, secs)
			}

			return fmt.Sprintf("%02d:%02d", mins, secs)
		},
	}
	Templates = template.Must(template.New("main").Funcs(funcMap).ParseGlob("client/*"))
	mux := http.NewServeMux()
	auth := BasicAuth("podgrab", os.Getenv("PASSWORD"))

	handle := func(pattern string, handler http.HandlerFunc) {
		mux.Handle(pattern, NoHEAD(auth(handler)))
	}

	static := func(prefix, dir string) {
		mux.Handle("GET "+Subtree(prefix), auth(Files(prefix, dir)))
	}

	dataPath := os.Getenv("DATA")
	backupPath := path.Join(os.Getenv("CONFIG"), "backups")

	// The UI's scripts import each other by plain URL so validate they are unchanged before caching.
	mux.Handle("GET "+Subtree("/webassets"), auth(Revalidate(Files("/webassets", "./webassets"))))
	static("/assets", dataPath)
	static(path.Join("/", backupPath), backupPath)

	for _, dir := range []string{"/webassets", "/assets"} {
		mux.Handle("GET "+dir, http.RedirectHandler(dir+"/", http.StatusMovedPermanently))
	}

	handle("POST /podcasts", AddPodcast)
	handle("GET /podcasts", GetAllPodcasts)
	handle("GET /podcasts/{id}", GetPodcastById)
	handle("GET /podcasts/{id}/image", GetPodcastImageById)
	handle("DELETE /podcasts/{id}", DeletePodcastById)
	handle("GET /podcasts/{id}/items", GetPodcastItemsByPodcastId)
	handle("POST /podcasts/{id}/download", DownloadAllEpisodesByPodcastId)
	handle("DELETE /podcasts/{id}/items", DeletePodcastEpisodesById)
	handle("DELETE /podcasts/{id}/podcast", DeleteOnlyPodcastById)
	handle("POST /podcasts/{id}/pause", PausePodcastById)
	handle("POST /podcasts/{id}/unpause", UnpausePodcastById)
	handle("GET /podcasts/{id}/rss", GetRssForPodcastById)

	handle("GET /podcastitems", GetAllPodcastItems)
	handle("GET /podcastitems/{id}", GetPodcastItemById)
	handle("GET /podcastitems/{id}/image", GetPodcastItemImageById)
	handle("GET /podcastitems/{id}/file", GetPodcastItemFileById)
	handle("POST /podcastitems/{id}/markUnplayed", MarkPodcastItemAsUnplayed)
	handle("POST /podcastitems/{id}/markPlayed", MarkPodcastItemAsPlayed)
	handle("POST /podcastitems/{id}/bookmark", BookmarkPodcastItem)
	handle("POST /podcastitems/{id}/unbookmark", UnbookmarkPodcastItem)
	handle("PATCH /podcastitems/{id}", PatchPodcastItemById)
	handle("POST /podcastitems/{id}/download", DownloadPodcastItem)
	handle("POST /podcastitems/{id}/dismiss", DismissPodcastItem)
	handle("DELETE /podcastitems/{id}/file", DeletePodcastItem)

	// HTML fragments for the web UI.
	handle("GET /ui/episodes/{id}", EpisodeRow)
	handle("GET /ui/podcasts/{id}/tags", TagEditor)
	handle("GET /ui/queue", PlayQueue)

	handle("GET /tags", GetAllTags)
	handle("GET /tags/{id}", GetTagById)
	handle("GET /tags/{id}/rss", GetRssForTagById)
	handle("DELETE /tags/{id}", DeleteTagById)
	handle("POST /tags", AddTag)
	handle("POST /podcasts/{id}/tags/{tagId}", AddTagToPodcast)
	handle("DELETE /podcasts/{id}/tags/{tagId}", RemoveTagFromPodcast)

	handle("GET /add", AddPage)
	handle("GET /search", Search)
	handle("GET /{$}", HomePage)
	handle("GET /podcasts/{id}/view", PodcastPage)
	handle("GET /episodes", AllEpisodesPage)
	handle("GET /downloads", DownloadsPage)
	handle("GET /allTags", AllTagsPage)
	handle("GET /settings", SettingsPage)
	handle("POST /settings", UpdateSetting)
	handle("GET /backups", BackupsPage)
	handle("POST /opml", UploadOpml)
	handle("GET /opml", GetOmpl)
	handle("GET /player", PlayerPage)
	handle("GET /rss", GetRss)

	mux.Handle("/", NoHEAD(NotFound(mux)))

	app := Log(Recover(ContentSecurityPolicy(CrossOriginProtection(LoadSettings(mux)))))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/healthz" {
			fmt.Fprintln(w, Version)
			return
		}
		app.ServeHTTP(w, r)
	})
}
