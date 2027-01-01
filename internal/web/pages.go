package web

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kmagameguy/podgrab/internal/db"
	"github.com/kmagameguy/podgrab/internal/model"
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
	q, source := r.URL.Query().Get("q"), r.URL.Query().Get("searchSource")
	data := map[string]any{
		"title":         "Add Podcast",
		"setting":       currentSetting(r),
		"searchOptions": availableSearchOptions(),
		"q":             q,
		"searchSource":  source,
	}
	if q != "" {
		data["results"] = searchPodcasts(q, source)
	}
	render(w, "addPodcast.html", data)
}

func HomePage(w http.ResponseWriter, r *http.Request) {
	podcasts := service.GetAllPodcasts("")
	tags, _ := db.GetAllTags("")
	render(w, "index.html", map[string]any{"title": "Podgrab", "podcasts": podcasts, "tags": tags, "setting": currentSetting(r)})
}

func PodcastPage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var podcast db.Podcast
	if err := db.DB.First(&podcast, "id = ?", id).Error; err != nil {
		writeJSON(w, http.StatusBadRequest, err)

		return
	}
	if _, err := parsePagination(r.URL.Query()); err != nil {
		writeJSON(w, http.StatusBadRequest, nil)

		return
	}

	filter, _ := parseEpisodesFilter(r.URL.Query())
	if filter.Count <= 0 {
		filter.Count = 10
	}
	filter.PodcastIds = []string{id}
	renderEpisodes(w, r, filter, "/podcasts/"+id+"/view", map[string]any{"title": podcast.Title, "podcastId": id})
}

func EpisodeRow(w http.ResponseWriter, r *http.Request) {
	var item db.PodcastItem
	if err := db.GetPodcastItemById(r.PathValue("id"), &item); err != nil {
		http.NotFound(w, r)

		return
	}
	render(w, "episode", item)
}

func TagEditor(w http.ResponseWriter, r *http.Request) {
	var podcast db.Podcast
	if err := db.DB.Preload("Tags").First(&podcast, "id = ?", r.PathValue("id")).Error; err != nil {
		http.NotFound(w, r)

		return
	}
	all, err := db.GetAllTags("")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": err.Error()})

		return
	}
	var available []db.Tag
	for _, tag := range *all {
		if !slices.ContainsFunc(podcast.Tags, func(t *db.Tag) bool { return t.ID == tag.ID }) {
			available = append(available, tag)
		}
	}
	render(w, "tagEditor", map[string]any{"podcast": podcast, "available": available})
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

func PlayQueue(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	writeJSON(w, http.StatusOK, getItemsToPlay(query["itemIds"], query.Get("podcastId"), query["tagIds"]))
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
		"version":   Version,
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
	renderEpisodes(w, r, filter, "/episodes", map[string]any{"title": "All Episodes"})
}

func DownloadsPage(w http.ResponseWriter, r *http.Request) {
	items, err := db.GetPendingPodcastItems()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": err.Error()})

		return
	}

	var pendingSize int64
	for _, item := range *items {
		pendingSize += item.FileSize
	}

	render(w, "downloads.html", map[string]any{
		"title":       "Downloads",
		"items":       *items,
		"pendingSize": pendingSize,
		"setting":     currentSetting(r),
		"action":      "/downloads",
	})
}

type pageLink struct {
	Number  int
	URL     string
	Current bool
}

func renderEpisodes(w http.ResponseWriter, r *http.Request, filter model.EpisodesFilter, action string, data map[string]any) {
	filter.VerifyPaginationValues()
	items, total, err := db.GetPaginatedPodcastItemsNew(filter)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": err.Error()})

		return
	}
	filter.SetCounts(total)

	pageURL := func(page int) string {
		query := r.URL.Query()
		query.Set("page", strconv.Itoa(page))

		return action + "?" + query.Encode()
	}
	var pages []pageLink
	for n := 1; n <= filter.TotalPages; n++ {
		pages = append(pages, pageLink{Number: n, URL: pageURL(n), Current: n == filter.Page})
	}
	if filter.Page > 1 {
		data["firstURL"], data["previousURL"] = pageURL(1), pageURL(filter.Page-1)
	}
	if filter.Page < filter.TotalPages {
		data["nextURL"], data["lastURL"] = pageURL(filter.Page+1), pageURL(filter.TotalPages)
	}

	if _, onePodcast := data["podcastId"]; !onePodcast {
		data["heading"] = fmt.Sprintf("Episodes (%d)", total)
		data["podcasts"] = service.GetAllPodcasts("")
		data["tags"], _ = db.GetAllTags("")
	}
	data["setting"] = currentSetting(r)
	data["action"] = action
	data["filter"] = filter
	data["pages"] = pages
	data["podcastItems"] = items
	data["sortOptions"] = getSortOptions()
	data["countOptions"] = []int{10, 20, 50, 100}
	data["isPlayed"] = r.URL.Query().Get("isPlayed")
	data["isDownloaded"] = r.URL.Query().Get("isDownloaded")
	render(w, "episodes.html", data)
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
		writeJSON(w, http.StatusOK, searchPodcasts(searchQuery.Q, searchQuery.SearchSource))
	}
}

func searchPodcasts(q, source string) []*model.CommonSearchResultModel {
	results := pickSearcher(source).Query(q)
	saved := map[string]bool{}
	for _, pod := range *service.GetAllPodcasts("") {
		saved[pod.URL] = true
	}
	for _, result := range results {
		result.AlreadySaved = saved[result.URL]
	}

	return results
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
	defer file.Close() // panics (500) if no file was sent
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
