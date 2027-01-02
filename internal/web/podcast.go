package web

import (
	"cmp"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path"
	"strings"

	"github.com/kmagameguy/podgrab/internal/model"
	"github.com/kmagameguy/podgrab/internal/service"

	"github.com/kmagameguy/podgrab/internal/db"
)

const (
	DateAdded   = "dateadded"
	Name        = "name"
	LastEpisode = "lastepisode"
)

const (
	Asc  = "asc"
	Desc = "desc"
)

type PatchPodcastItem struct {
	IsPlayed bool   `json:"isPlayed"`
	Title    string `json:"title"`
}

type AddPodcastData struct {
	Url string `json:"url"`
}

type AddTagData struct {
	Label       string `json:"label"`
	Description string `json:"description"`
}

func GetAllPodcasts(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	var order = strings.ToLower(query.Get("order"))
	var sorting = "created_at"

	switch sort := strings.ToLower(query.Get("sort")); sort {
	case DateAdded:
		sorting = "created_at"
	case Name:
		sorting = "title"
	case LastEpisode:
		sorting = "last_episode"
	}
	if order == Desc {
		sorting = fmt.Sprintf("%s desc", sorting)
	}

	writeJSON(w, http.StatusOK, service.GetAllPodcasts(sorting))
}

func GetPodcastById(w http.ResponseWriter, r *http.Request) {
	var podcast db.Podcast
	err := db.GetPodcastById(r.PathValue("id"), &podcast)
	fmt.Println(err)

	writeJSON(w, http.StatusOK, podcast)
}

func PausePodcastById(w http.ResponseWriter, r *http.Request) {
	err := service.TogglePodcastPause(r.PathValue("id"), true)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, err)

		return
	}

	ok(w)
}

func UnpausePodcastById(w http.ResponseWriter, r *http.Request) {
	err := service.TogglePodcastPause(r.PathValue("id"), false)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, err)

		return
	}

	ok(w)
}

func DeletePodcastById(w http.ResponseWriter, r *http.Request) {
	service.DeletePodcast(r.PathValue("id"), true)

	writeJSON(w, http.StatusNoContent, nil)
}

func DeleteOnlyPodcastById(w http.ResponseWriter, r *http.Request) {
	service.DeletePodcast(r.PathValue("id"), false)

	writeJSON(w, http.StatusNoContent, nil)
}

func DeletePodcastEpisodesById(w http.ResponseWriter, r *http.Request) {
	service.DeletePodcastEpisodes(r.PathValue("id"))

	writeJSON(w, http.StatusNoContent, nil)
}

func GetPodcastItemsByPodcastId(w http.ResponseWriter, r *http.Request) {
	var podcastItems []db.PodcastItem
	err := db.GetAllPodcastItemsByPodcastId(r.PathValue("id"), &podcastItems)
	fmt.Println(err)

	writeJSON(w, http.StatusOK, podcastItems)
}

func DownloadAllEpisodesByPodcastId(w http.ResponseWriter, r *http.Request) {
	err := service.SetAllEpisodesToDownload(r.PathValue("id"))
	fmt.Println(err)
	go service.RefreshEpisodes()

	ok(w)
}

func GetAllPodcastItems(w http.ResponseWriter, r *http.Request) {
	filter, err := parseEpisodesFilter(r.URL.Query())
	if err != nil {
		fmt.Println(err.Error())
	}
	filter.VerifyPaginationValues()
	if podcastItems, totalCount, err := db.GetPaginatedPodcastItemsNew(filter); err == nil {
		filter.SetCounts(totalCount)
		toReturn := map[string]any{
			"podcastItems": podcastItems,
			"filter":       &filter,
		}
		writeJSON(w, http.StatusOK, toReturn)
	} else {
		writeJSON(w, http.StatusBadRequest, err)
	}
}

func GetPodcastItemById(w http.ResponseWriter, r *http.Request) {
	var podcast db.PodcastItem
	err := db.GetPodcastItemById(r.PathValue("id"), &podcast)
	fmt.Println(err)

	writeJSON(w, http.StatusOK, podcast)
}

func GetPodcastItemImageById(w http.ResponseWriter, r *http.Request) {
	var item db.PodcastItem
	if err := db.GetPodcastItemById(r.PathValue("id"), &item); err != nil {
		return
	}

	if _, err := os.Stat(item.LocalImage); err == nil {
		http.ServeFile(w, r, item.LocalImage)
		return
	}

	if item.Image != "" {
		http.Redirect(w, r, item.Image, http.StatusFound)
		return
	}

	servePodcastImage(w, r, item.Podcast)
}

func GetPodcastImageById(w http.ResponseWriter, r *http.Request) {
	var podcast db.Podcast
	err := db.GetPodcastById(r.PathValue("id"), &podcast)
	if err == nil {
		servePodcastImage(w, r, podcast)
	}
}

func servePodcastImage(w http.ResponseWriter, r *http.Request, podcast db.Podcast) {
	localPath := service.GetPodcastLocalImagePath(podcast.Image, podcast.Title)
	if _, err := os.Stat(localPath); !os.IsNotExist(err) {
		http.ServeFile(w, r, localPath)
	} else if podcast.Image != "" {
		http.Redirect(w, r, podcast.Image, http.StatusFound)
	} else {
		http.Redirect(w, r, "/webassets/blank.png", http.StatusFound)
	}
}

func GetPodcastItemFileById(w http.ResponseWriter, r *http.Request) {
	var podcast db.PodcastItem
	err := db.GetPodcastItemById(r.PathValue("id"), &podcast)
	if err == nil {
		if _, err = os.Stat(podcast.DownloadPath); !os.IsNotExist(err) {
			w.Header().Set("Content-Description", "File Transfer")
			w.Header().Set("Content-Transfer-Encoding", "binary")
			w.Header().Set("Content-Disposition", "attachment; filename="+path.Base(podcast.DownloadPath))
			w.Header().Set("Content-Type", GetFileContentType(podcast.DownloadPath))
			http.ServeFile(w, r, podcast.DownloadPath)
		} else {
			http.Redirect(w, r, podcast.FileURL, http.StatusFound)
		}
	}
}

func GetFileContentType(filePath string) string {
	file, err := os.Open(filePath)
	if err != nil {
		return "application/octet-stream"
	}

	defer file.Close()
	buffer := make([]byte, 512)
	if _, err := file.Read(buffer); err != nil {
		return "application/octet-stream"
	}

	return http.DetectContentType(buffer)
}

func MarkPodcastItemAsUnplayed(w http.ResponseWriter, r *http.Request) {
	service.SetPodcastItemPlayedStatus(r.PathValue("id"), false)
}

func MarkPodcastItemAsPlayed(w http.ResponseWriter, r *http.Request) {
	service.SetPodcastItemPlayedStatus(r.PathValue("id"), true)
}

func BookmarkPodcastItem(w http.ResponseWriter, r *http.Request) {
	service.SetPodcastItemBookmarkStatus(r.PathValue("id"), true)
}

func UnbookmarkPodcastItem(w http.ResponseWriter, r *http.Request) {
	service.SetPodcastItemBookmarkStatus(r.PathValue("id"), false)
}

func PatchPodcastItemById(w http.ResponseWriter, r *http.Request) {
	var podcast db.PodcastItem
	err := db.GetPodcastItemById(r.PathValue("id"), &podcast)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Invalid request"})

		return
	}

	var input PatchPodcastItem
	if err := decodeJSON(r, &input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})

		return
	}

	db.DB.Model(&podcast).Updates(input)
	writeJSON(w, http.StatusOK, podcast)
}

func DownloadPodcastItem(w http.ResponseWriter, r *http.Request) {
	go service.DownloadSingleEpisode(r.PathValue("id"))

	ok(w)
}

func DeletePodcastItem(w http.ResponseWriter, r *http.Request) {
	// Synchronous, so the page shows the new state when it refreshes the row.
	if err := service.DeleteEpisodeFile(r.PathValue("id")); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": err.Error()})

		return
	}
	ok(w)
}

func DismissPodcastItem(w http.ResponseWriter, r *http.Request) {
	if err := service.DismissEpisode(r.PathValue("id")); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": err.Error()})

		return
	}
	ok(w)
}

func AddPodcast(w http.ResponseWriter, r *http.Request) {
	var addPodcastData AddPodcastData
	err := decodeJSON(r, &addPodcastData)
	if err == nil && addPodcastData.Url == "" {
		err = errors.New("url is required")
	}
	if err == nil {
		pod, err := service.AddPodcast(addPodcastData.Url)
		if err == nil {
			go service.RefreshEpisodes()
			writeJSON(w, http.StatusOK, pod)
		} else {
			if v, ok := err.(*model.PodcastAlreadyExistsError); ok {
				writeJSON(w, http.StatusConflict, map[string]any{"message": v.Error()})
			} else {
				log.Println(err.Error())
				writeJSON(w, http.StatusBadRequest, map[string]any{"message": err.Error()})
			}
		}
	} else {
		log.Println(err.Error())
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": err.Error()})
	}
}

func GetAllTags(w http.ResponseWriter, r *http.Request) {
	tags, err := db.GetAllTags("")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": err.Error()})
	} else {
		writeJSON(w, http.StatusOK, tags)
	}
}

func GetTagById(w http.ResponseWriter, r *http.Request) {
	tag, err := db.GetTagById(r.PathValue("id"))
	if err == nil {
		writeJSON(w, http.StatusOK, tag)
	}
}

func getBaseUrl(r *http.Request) string {
	if setting := currentSetting(r); setting.BaseUrl != "" {
		return setting.BaseUrl
	}

	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	host := cmp.Or(r.Header.Get("X-Forwarded-For"), r.Header.Get("X-Host"), r.Host, "localhost:8080")

	return scheme + "://" + host
}

func createRss(items []db.PodcastItem, title, description, image string, r *http.Request) model.RssPodcastData {
	var rssItems []model.RssItem
	url := getBaseUrl(r)
	for _, item := range items {
		rssItem := model.RssItem{
			Title:       item.Title,
			Description: item.Summary,
			Summary:     item.Summary,
			Image: model.RssItemImage{
				Text: item.Title,
				Href: fmt.Sprintf("%s/podcastitems/%s/image", url, item.ID),
			},
			EpisodeType: item.EpisodeType,
			Enclosure: model.RssItemEnclosure{
				URL:    fmt.Sprintf("%s/podcastitems/%s/file", url, item.ID),
				Length: fmt.Sprint(item.FileSize),
				Type:   "audio/mpeg",
			},
			PubDate: item.PubDate.Format("Mon, 02 Jan 2006 15:04:05 -0700"),
			Guid: model.RssItemGuid{
				IsPermaLink: "false",
				Text:        item.ID,
			},
			Link:     fmt.Sprintf("%s/allTags", url),
			Text:     item.Title,
			Duration: fmt.Sprint(item.Duration),
		}
		rssItems = append(rssItems, rssItem)
	}

	imagePath := fmt.Sprintf("%s/webassets/blank.png", url)
	if image != "" {
		imagePath = image
	}

	return model.RssPodcastData{
		Itunes:  "http://www.itunes.com/dtds/podcast-1.0.dtd",
		Media:   "http://search.yahoo.com/mrss/",
		Version: "2.0",
		Atom:    "http://www.w3.org/2005/Atom",
		Psc:     "https://podlove.org/simple-chapters/",
		Content: "http://purl.org/rss/1.0/modules/content/",
		Channel: model.RssChannel{
			Item:        rssItems,
			Title:       title,
			Description: description,
			Summary:     description,
			Author:      "Podgrab Aggregation",
			Link:        fmt.Sprintf("%s/allTags", url),
			Image:       model.RssItemImage{Text: title, URL: imagePath},
		},
	}
}

func GetRssForPodcastById(w http.ResponseWriter, r *http.Request) {
	var podcast db.Podcast
	err := db.GetPodcastById(r.PathValue("id"), &podcast)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Invalid request"})
	}

	var podIds []string
	podIds = append(podIds, r.PathValue("id"))
	items := *service.GetAllPodcastItemsByPodcastIds(podIds)
	description := podcast.Summary
	title := podcast.Title
	if err == nil {
		writeXML(w, createRss(items, title, description, podcast.Image, r))
	}
}

func GetRssForTagById(w http.ResponseWriter, r *http.Request) {
	tag, err := db.GetTagById(r.PathValue("id"))
	var podIds []string
	for _, pod := range tag.Podcasts {
		podIds = append(podIds, pod.ID)
	}
	items := *service.GetAllPodcastItemsByPodcastIds(podIds)
	description := fmt.Sprintf("Playing episodes with tag : %s", tag.Label)
	title := fmt.Sprintf(" %s | Podgrab", tag.Label)
	if err == nil {
		writeXML(w, createRss(items, title, description, "", r))
	}
}

func GetRss(w http.ResponseWriter, r *http.Request) {
	var items []db.PodcastItem
	if err := db.GetAllPodcastItems(&items); err != nil {
		fmt.Println(err.Error())
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Invalid request"})
	}

	title := "Podgrab"
	description := "Pograb playlist"

	writeXML(w, createRss(items, title, description, "", r))
}

func DeleteTagById(w http.ResponseWriter, r *http.Request) {
	err := service.DeleteTag(r.PathValue("id"))
	if err == nil {
		writeJSON(w, http.StatusNoContent, nil)
	}
}

func AddTag(w http.ResponseWriter, r *http.Request) {
	var addTagData AddTagData
	err := decodeJSON(r, &addTagData)
	if err == nil && addTagData.Label == "" {
		err = errors.New("label is required")
	}
	if err == nil {
		tag, err := service.AddTag(addTagData.Label, addTagData.Description)
		if err == nil {
			writeJSON(w, http.StatusOK, tag)
		} else {
			if v, ok := err.(*model.TagAlreadyExistsError); ok {
				writeJSON(w, http.StatusConflict, map[string]any{"message": v.Error()})
			} else {
				log.Println(err.Error())
				writeJSON(w, http.StatusBadRequest, map[string]any{"message": err.Error()})
			}
		}
	} else {
		log.Println(err.Error())
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": err.Error()})
	}
}

func AddTagToPodcast(w http.ResponseWriter, r *http.Request) {
	err := db.AddTagToPodcast(r.PathValue("id"), r.PathValue("tagId"))
	if err == nil {
		ok(w)
	}
}

func RemoveTagFromPodcast(w http.ResponseWriter, r *http.Request) {
	err := db.RemoveTagFromPodcast(r.PathValue("id"), r.PathValue("tagId"))
	if err == nil {
		ok(w)
	}
}

func UpdateSetting(w http.ResponseWriter, r *http.Request) {
	settings, err := parseSettings(r)
	if err == nil {
		err = service.UpdateSettings(
			settings.DownloadOnAdd,
			settings.InitialDownloadCount,
			settings.AutoDownload,
			settings.AppendDateToFileName,
			settings.AppendEpisodeNumberToFileName,
			settings.DarkMode,
			settings.DownloadEpisodeImages,
			settings.GenerateNFOFile,
			settings.DontDownloadDeletedFromDisk,
			settings.BaseUrl,
			settings.MaxDownloadConcurrency,
			settings.UserAgent,
		)
		if err == nil {
			writeJSON(w, http.StatusOK, map[string]any{"message": "Success"})
		} else {
			writeJSON(w, http.StatusBadRequest, map[string]any{"message": err.Error()})
		}
	} else {
		fmt.Println(err.Error())
		writeJSON(w, http.StatusBadRequest, err)
	}
}
