package main

import (
	"cmp"
	"context"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"path"
	"strconv"
	"time"

	_ "github.com/joho/godotenv/autoload"
	"github.com/kmagameguy/podgrab/controllers"
	"github.com/kmagameguy/podgrab/db"
	"github.com/kmagameguy/podgrab/internal/scheduler"
	"github.com/kmagameguy/podgrab/internal/web"
	"github.com/kmagameguy/podgrab/service"
)

func main() {
	var err error
	db.DB, err = db.Init()
	if err != nil {
		fmt.Println("statuse: ", err)
	} else {
		db.Migrate()
	}

	go controllers.HandleWebsocketMessages()
	go assetEnv()
	go initCron()

	// listen and serve on 0.0.0.0:8080
	port := cmp.Or(os.Getenv("PORT"), "8080")
	log.Printf("Listening on :%s", port)
	log.Fatal(http.ListenAndServe(":"+port, newRouter()))
}

func newRouter() http.Handler {
	funcMap := template.FuncMap{
		"intRange": func(start, end int) []int {
			n := end - start + 1
			result := make([]int, n)
			for i := 0; i < n; i++ {
				result[i] = start + i
			}

			return result
		},
		"removeStartingSlash": func(raw string) string {
			fmt.Println(raw)
			if string(raw[0]) == "/" {
				return raw
			}

			return "/" + raw
		},
		"isDateNull": func(raw time.Time) bool {
			return raw == (time.Time{})
		},
		"formatDate": func(raw time.Time) string {
			if raw == (time.Time{}) {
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
	controllers.Templates = template.Must(template.New("main").Funcs(funcMap).ParseGlob("client/*"))
	mux := http.NewServeMux()
	auth := web.BasicAuth("podgrab", os.Getenv("PASSWORD"))

	handle := func(pattern string, handler http.HandlerFunc) {
		mux.Handle(pattern, web.NoHEAD(auth(handler)))
	}

	static := func(prefix, dir string) {
		mux.Handle("GET "+web.Subtree(prefix), auth(web.Files(prefix, dir)))
	}

	dataPath := os.Getenv("DATA")
	backupPath := path.Join(os.Getenv("CONFIG"), "backups")

	static("/webassets", "./webassets")
	static("/assets", dataPath)
	static(path.Join("/", backupPath), backupPath)

	for _, dir := range []string{"/webassets", "/assets"} {
		mux.Handle("GET "+dir, http.RedirectHandler(dir+"/", http.StatusMovedPermanently))
	}

	handle("POST /podcasts", controllers.AddPodcast)
	handle("GET /podcasts", controllers.GetAllPodcasts)
	handle("GET /podcasts/{id}", controllers.GetPodcastById)
	handle("GET /podcasts/{id}/image", controllers.GetPodcastImageById)
	handle("DELETE /podcasts/{id}", controllers.DeletePodcastById)
	handle("GET /podcasts/{id}/items", controllers.GetPodcastItemsByPodcastId)
	handle("GET /podcasts/{id}/download", controllers.DownloadAllEpisodesByPodcastId)
	handle("DELETE /podcasts/{id}/items", controllers.DeletePodcastEpisodesById)
	handle("DELETE /podcasts/{id}/podcast", controllers.DeleteOnlyPodcastById)
	handle("GET /podcasts/{id}/pause", controllers.PausePodcastById)
	handle("GET /podcasts/{id}/unpause", controllers.UnpausePodcastById)
	handle("GET /podcasts/{id}/rss", controllers.GetRssForPodcastById)

	handle("GET /podcastitems", controllers.GetAllPodcastItems)
	handle("GET /podcastitems/{id}", controllers.GetPodcastItemById)
	handle("GET /podcastitems/{id}/image", controllers.GetPodcastItemImageById)
	handle("GET /podcastitems/{id}/file", controllers.GetPodcastItemFileById)
	handle("GET /podcastitems/{id}/markUnplayed", controllers.MarkPodcastItemAsUnplayed)
	handle("GET /podcastitems/{id}/markPlayed", controllers.MarkPodcastItemAsPlayed)
	handle("GET /podcastitems/{id}/bookmark", controllers.BookmarkPodcastItem)
	handle("GET /podcastitems/{id}/unbookmark", controllers.UnbookmarkPodcastItem)
	handle("PATCH /podcastitems/{id}", controllers.PatchPodcastItemById)
	handle("GET /podcastitems/{id}/download", controllers.DownloadPodcastItem)
	handle("GET /podcastitems/{id}/delete", controllers.DeletePodcastItem)

	handle("GET /tags", controllers.GetAllTags)
	handle("GET /tags/{id}", controllers.GetTagById)
	handle("GET /tags/{id}/rss", controllers.GetRssForTagById)
	handle("DELETE /tags/{id}", controllers.DeleteTagById)
	handle("POST /tags", controllers.AddTag)
	handle("POST /podcasts/{id}/tags/{tagId}", controllers.AddTagToPodcast)
	handle("DELETE /podcasts/{id}/tags/{tagId}", controllers.RemoveTagFromPodcast)

	handle("GET /add", controllers.AddPage)
	handle("GET /search", controllers.Search)
	handle("GET /{$}", controllers.HomePage)
	handle("GET /podcasts/{id}/view", controllers.PodcastPage)
	handle("GET /episodes", controllers.AllEpisodesPage)
	handle("GET /allTags", controllers.AllTagsPage)
	handle("GET /settings", controllers.SettingsPage)
	handle("POST /settings", controllers.UpdateSetting)
	handle("GET /backups", controllers.BackupsPage)
	handle("POST /opml", controllers.UploadOpml)
	handle("GET /opml", controllers.GetOmpl)
	handle("GET /player", controllers.PlayerPage)
	handle("GET /rss", controllers.GetRss)

	mux.Handle("GET /ws", web.NoHEAD(http.HandlerFunc(controllers.Wshandler)))
	mux.Handle("/", web.NoHEAD(web.NotFound(mux)))

	return web.Log(web.Recover(controllers.LoadSettings(mux)))
}

func initCron() {
	checkFrequency, err := strconv.Atoi(os.Getenv("CHECK_FREQUENCY"))
	if err != nil {
		checkFrequency = 30
		log.Print(err)
	} else if checkFrequency < 1 {
		log.Printf("CHECK_FREQUENCY must be at least 1 minute, using the default of 30")
		checkFrequency = 30
	}
	service.UnlockMissedJobs()
	every := time.Duration(checkFrequency) * time.Minute
	s := scheduler.New()
	s.Every("RefreshEpisodes", every, logJobError("RefreshEpisodes", service.RefreshEpisodes))
	s.Every("CheckMissingFiles", every, logJobError("CheckMissingFiles", service.CheckMissingFiles))
	s.Every("UnlockMissedJobs", every*2, service.UnlockMissedJobs)
	s.Every("UpdateAllFileSizes", every*3, service.UpdateAllFileSizes)
	s.Every("DownloadMissingImages", every, logJobError("DownloadMissingImages", service.DownloadMissingImages))
	s.EveryNDaysAtMidnight("CreateBackup", 2, logJobError("CreateBackup", func() error {
		_, err := service.CreateBackup()
		return err
	}))
	s.Run(context.Background())
}

func logJobError(name string, job func() error) func() {
	return func() {
		if err := job(); err != nil {
			log.Printf("scheduled job %s failed: %v", name, err)
		}
	}
}

func assetEnv() {
	log.Println("Config Dir: ", os.Getenv("CONFIG"))
	log.Println("Assets Dir: ", os.Getenv("DATA"))
	log.Println("Check Frequency (mins): ", os.Getenv("CHECK_FREQUENCY"))
}
