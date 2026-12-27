package web

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/kmagameguy/podgrab/internal/db"
	"github.com/kmagameguy/podgrab/internal/service"
)

type SearchGPodderData struct {
	Q            string `json:"q"`
	SearchSource string `json:"searchSource"`
}
type SettingModel struct {
	DownloadOnAdd                 bool   `json:"downloadOnAdd"`
	InitialDownloadCount          int    `json:"initialDownloadCount"`
	AutoDownload                  bool   `json:"autoDownload"`
	AppendDateToFileName          bool   `json:"appendDateToFileName"`
	AppendEpisodeNumberToFileName bool   `json:"appendEpisodeNumberToFileName"`
	DarkMode                      bool   `json:"darkMode"`
	DownloadEpisodeImages         bool   `json:"downloadEpisodeImages"`
	GenerateNFOFile               bool   `json:"generateNFOFile"`
	DontDownloadDeletedFromDisk   bool   `json:"dontDownloadDeletedFromDisk"`
	BaseUrl                       string `json:"baseUrl"`
	MaxDownloadConcurrency        int    `json:"maxDownloadConcurrency"`
	UserAgent                     string `json:"userAgent"`
}

var searchProvider = map[string]service.SearchService{
	"itunes":       new(service.ItunesService),
	"podcastindex": new(service.PodcastIndexService),
}

func availableSearchOptions() map[string]string {
	options := map[string]string{"itunes": "iTunes"}
	if service.PodcastIndexConfigured() {
		options["podcastindex"] = "PodcastIndex"
	}

	return options
}

func pickSearcher(source string) service.SearchService {
	if _, available := availableSearchOptions()[source]; available {
		return searchProvider[source]
	}
	if service.PodcastIndexConfigured() {
		return searchProvider["podcastindex"]
	}

	return searchProvider["itunes"]
}

func AddPage(w http.ResponseWriter, r *http.Request) {
	setting := currentSetting(r)
	render(w, "addPodcast.html", map[string]any{"title": "Add Podcast", "setting": setting, "searchOptions": availableSearchOptions()})
}

func HomePage(w http.ResponseWriter, r *http.Request) {
	podcasts := service.GetAllPodcasts("")
	setting := currentSetting(r)
	render(w, "index.html", map[string]any{"title": "Podgrab", "podcasts": podcasts, "setting": setting})
}

func PodcastPage(w http.ResponseWriter, r *http.Request) {
	var podcast db.Podcast
	if err := db.GetPodcastById(r.PathValue("id"), &podcast); err != nil {
		writeJSON(w, http.StatusBadRequest, err)

		return
	}
	pagination, err := parsePagination(r.URL.Query())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, nil)

		return
	}

	var page, count int
	if page = pagination.Page; page == 0 {
		page = 1
	}
	if count = pagination.Count; count == 0 {
		count = 10
	}
	setting := currentSetting(r)
	totalCount := len(podcast.PodcastItems)
	totalPages := int(math.Ceil(float64(totalCount) / float64(count)))
	nextPage, previousPage := 0, 0
	if page < totalPages {
		nextPage = page + 1
	}
	if page > 1 {
		previousPage = page - 1
	}

	from := (page - 1) * count
	to := page * count
	if to > totalCount {
		to = totalCount
	}

	render(w, "episodes.html", map[string]any{
		"title":          podcast.Title,
		"podcastItems":   podcast.PodcastItems[from:to],
		"setting":        setting,
		"page":           page,
		"count":          count,
		"totalCount":     totalCount,
		"totalPages":     totalPages,
		"nextPage":       nextPage,
		"previousPage":   previousPage,
		"downloadedOnly": false,
		"podcastId":      r.PathValue("id"),
	})
}

func getItemsToPlay(itemIds []string, podcastId string, tagIds []string) []db.PodcastItem {
	var items []db.PodcastItem
	if len(itemIds) > 0 {
		toAdd, _ := service.GetAllPodcastItemsByIds(itemIds)
		items = *toAdd
	} else if podcastId != "" {
		pod := service.GetPodcastById(podcastId)
		items = pod.PodcastItems
	} else if len(tagIds) != 0 {
		tags := service.GetTagsByIds(tagIds)
		var tagNames []string
		var podIds []string
		for _, tag := range *tags {
			tagNames = append(tagNames, tag.Label)
			for _, pod := range tag.Podcasts {
				podIds = append(podIds, pod.ID)
			}
		}
		items = *service.GetAllPodcastItemsByPodcastIds(podIds)
	}

	return items
}

func PlayerPage(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	itemIds, hasItemIds := query["itemIds"]
	podcastId, hasPodcastId := query.Get("podcastId"), query.Has("podcastId")
	tagIds, hasTagIds := query["tagIds"]
	title := "Podgrab"
	var items []db.PodcastItem
	var totalCount int64
	if hasItemIds {
		toAdd, _ := service.GetAllPodcastItemsByIds(itemIds)
		items = *toAdd
		totalCount = int64(len(items))
	} else if hasPodcastId {
		pod := service.GetPodcastById(podcastId)
		items = pod.PodcastItems
		title = "Playing: " + pod.Title
		totalCount = int64(len(items))
	} else if hasTagIds {
		tags := service.GetTagsByIds(tagIds)
		var tagNames []string
		var podIds []string
		for _, tag := range *tags {
			tagNames = append(tagNames, tag.Label)
			for _, pod := range tag.Podcasts {
				podIds = append(podIds, pod.ID)
			}
		}
		items = *service.GetAllPodcastItemsByPodcastIds(podIds)
		if len(tagNames) == 1 {
			title = fmt.Sprintf("Playing episodes with tag : %s", (tagNames[0]))
		} else {
			title = fmt.Sprintf("Playing episodes with tags : %s", strings.Join(tagNames, ", "))
		}
	} else {
		title = "Playing Latest Episodes"
		if err := db.GetPaginatedPodcastItems(1, 20, nil, nil, time.Time{}, &items, &totalCount); err != nil {
			fmt.Println(err.Error())
		}
	}

	setting := currentSetting(r)

	render(w, "player.html", map[string]any{
		"title":          title,
		"podcastItems":   items,
		"setting":        setting,
		"count":          len(items),
		"totalCount":     totalCount,
		"downloadedOnly": true,
	})
}

func SettingsPage(w http.ResponseWriter, r *http.Request) {
	setting := currentSetting(r)
	diskStats, _ := db.GetPodcastEpisodeDiskStats()
	render(w, "settings.html", map[string]any{
		"setting":   setting,
		"title":     "Update your preferences",
		"diskStats": diskStats,
		"version": Version,
	})
}

func BackupsPage(w http.ResponseWriter, r *http.Request) {
	files, err := service.GetAllBackupFiles()
	var allFiles []interface{}
	setting := currentSetting(r)

	for _, file := range files {
		arr := strings.Split(file, string(os.PathSeparator))
		name := arr[len(arr)-1]
		subsplit := strings.Split(name, "_")
		dateStr := subsplit[2]
		date, err := time.Parse("2006.01.02", dateStr)
		if err == nil {
			toAdd := map[string]interface{}{
				"date": date,
				"name": name,
				"path": strings.ReplaceAll(file, string(os.PathSeparator), "/"),
			}
			allFiles = append(allFiles, toAdd)
		}
	}

	if err == nil {
		render(w, "backups.html", map[string]any{
			"backups": allFiles,
			"title":   "Backups",
			"setting": setting,
		})
	} else {
		writeJSON(w, http.StatusBadRequest, err)
	}
}

func getSortOptions() interface{} {
	return []struct {
		Label, Value string
	}{
		{"Release (asc)", "release_asc"},
		{"Release (desc)", "release_desc"},
		{"Duration (asc)", "duration_asc"},
		{"Duration (desc)", "duration_desc"},
	}
}

func AllEpisodesPage(w http.ResponseWriter, r *http.Request) {
	filter, _ := parseEpisodesFilter(r.URL.Query()) // a bad number falls back to defaults
	filter.VerifyPaginationValues()
	setting := currentSetting(r)
	podcasts := service.GetAllPodcasts("")
	tags, _ := db.GetAllTags("")
	toReturn := map[string]any{
		"title":        "All Episodes",
		"podcastItems": []db.PodcastItem{},
		"setting":      setting,
		"page":         filter.Page,
		"count":        filter.Count,
		"filter":       filter,
		"podcasts":     podcasts,
		"tags":         tags,
		"sortOptions":  getSortOptions(),
	}

	render(w, "episodes_new.html", toReturn)
}

func AllTagsPage(w http.ResponseWriter, r *http.Request) {
	pagination, _ := parsePagination(r.URL.Query())
	var page, count int
	if page = pagination.Page; page == 0 {
		page = 1
	}
	if count = pagination.Count; count == 0 {
		count = 10
	}

	var tags []db.Tag
	var totalCount int64

	if err := db.GetPaginatedTags(page, count,
		&tags, &totalCount); err == nil {
		setting := currentSetting(r)
		totalPages := math.Ceil(float64(totalCount) / float64(count))
		nextPage, previousPage := 0, 0
		if float64(page) < totalPages {
			nextPage = page + 1
		}
		if page > 1 {
			previousPage = page - 1
		}
		toReturn := map[string]any{
			"title":        "Tags",
			"tags":         tags,
			"setting":      setting,
			"page":         page,
			"count":        count,
			"totalCount":   totalCount,
			"totalPages":   totalPages,
			"nextPage":     nextPage,
			"previousPage": previousPage,
		}

		render(w, "tags.html", toReturn)
	} else {
		writeJSON(w, http.StatusBadRequest, err)
	}
}

func Search(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	searchQuery := SearchGPodderData{Q: query.Get("q"), SearchSource: query.Get("searchSource")}
	if searchQuery.Q != "" && searchQuery.SearchSource != "" {
		searcher := pickSearcher(searchQuery.SearchSource)
		data := searcher.Query(searchQuery.Q)
		allPodcasts := service.GetAllPodcasts("")
		urls := make(map[string]string, len(*allPodcasts))

		for _, pod := range *allPodcasts {
			urls[pod.URL] = pod.ID
		}

		for _, pod := range data {
			_, ok := urls[pod.URL]
			pod.AlreadySaved = ok
		}

		writeJSON(w, http.StatusOK, data)
	}

}

func GetOmpl(w http.ResponseWriter, r *http.Request) {
	usePodgrabLink := r.URL.Query().Get("usePodgrabLink") == "true"
	data, err := service.ExportOmpl(usePodgrabLink, getBaseUrl(r))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Invalid request"})

		return
	}

	w.Header().Set("Content-Disposition", "attachment; filename=podgrab-export.opml")
	w.Header().Set("Content-Type", "text/xml")
	_, _ = w.Write(data)
}

func UploadOpml(w http.ResponseWriter, r *http.Request) {
	file, _, err := r.FormFile("file")
	defer file.Close() // panics (500) if no file was sent; unchanged by the net/http move
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Invalid request"})

		return
	}

	buf := bytes.NewBuffer(nil)
	if _, err := io.Copy(buf, file); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Invalid request"})

		return
	}

	content := string(buf.Bytes())
	err = service.AddOpml(content)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": err.Error()})
	} else {
		writeJSON(w, http.StatusOK, map[string]any{"success": "File uploaded"})
	}
}
