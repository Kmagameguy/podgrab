package web

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"html/template"
	"log"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/kmagameguy/podgrab/internal/db"
	"github.com/kmagameguy/podgrab/internal/model"
)

var Templates *template.Template

type settingKey struct{}

func LoadSettings(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Clacks-Overhead", "GNU Terry Pratchett")
		ctx := context.WithValue(r.Context(), settingKey{}, db.GetOrCreateSetting())
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func currentSetting(r *http.Request) *db.Setting {
	return r.Context().Value(settingKey{}).(*db.Setting)
}

func ok(w http.ResponseWriter) {
	writeJSON(w, http.StatusOK, map[string]any{})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return
	}
	body, err := json.Marshal(v)
	w.WriteHeader(status)
	if err != nil {
		log.Println("encoding response:", err)
		return
	}
	_, _ = w.Write(body)
}

func decodeJSON(r *http.Request, v any) error {
	return json.NewDecoder(r.Body).Decode(v)
}

func writeXML(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	if err := xml.NewEncoder(w).Encode(v); err != nil {
		log.Println("encoding response:", err)
	}
}

func render(w http.ResponseWriter, name string, data map[string]any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := Templates.ExecuteTemplate(w, name, data); err != nil {
		log.Println("rendering", name+":", err)
	}
}

func queryInt(values url.Values, key string, dst *int) error {
	v := strings.TrimSpace(values.Get(key))
	if v == "" {
		return nil
	}
	n, err := strconv.Atoi(v)
	if err == nil {
		*dst = n
	}

	return err
}

func queryBool(values url.Values, key string, dst *bool) error {
	v := strings.TrimSpace(values.Get(key))
	if v == "" {
		return nil
	}
	b, err := strconv.ParseBool(v)
	if err == nil {
		*dst = b
	}

	return err
}

func queryOptional(values url.Values, key string) *string {
	if !values.Has(key) {
		return nil
	}

	v := values.Get(key)

	return &v
}

// Note: Parsing stops at the first bad input.
func parsePagination(q url.Values) (p model.Pagination, err error) {
	for _, field := range []struct {
		key string
		dst *int
	}{
		{"page", &p.Page},
		{"count", &p.Count},
		{"nextPage", &p.NextPage},
		{"previousPage", &p.PreviousPage},
		{"totalCount", &p.TotalCount},
		{"totalPages", &p.TotalPages},
	} {
		if err = queryInt(q, field.key, field.dst); err != nil {
			return p, err
		}
	}

	return p, nil
}

func parseEpisodesFilter(q url.Values) (f model.EpisodesFilter, err error) {
	if f.Pagination, err = parsePagination(q); err != nil {
		return f, err
	}
	f.IsDownloaded = queryOptional(q, "isDownloaded")
	f.IsPlayed = queryOptional(q, "isPlayed")
	f.Sorting = model.EpisodeSort(q.Get("sorting"))
	f.Q = q.Get("q")
	f.TagIds = q["tagIds[]"]
	f.PodcastIds = q["podcastIds[]"]

	return f, nil
}

func parseSettings(r *http.Request) (s SettingModel, err error) {
	if mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mediaType == "application/json" {
		err = decodeJSON(r, &s)

		return s, err
	}
	if err = r.ParseMultipartForm(32 << 20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		return s, err
	}

	for key, dst := range map[string]*bool{
		"downloadOnAdd":                 &s.DownloadOnAdd,
		"autoDownload":                  &s.AutoDownload,
		"darkMode":                      &s.DarkMode,
		"appendDateToFileName":          &s.AppendDateToFileName,
		"appendEpisodeNumberToFileName": &s.AppendEpisodeNumberToFileName,
		"downloadEpisodeImages":         &s.DownloadEpisodeImages,
		"generateNFOFile":               &s.GenerateNFOFile,
		"dontDownloadDeletedFromDisk":   &s.DontDownloadDeletedFromDisk,
	} {
		if err = queryBool(r.Form, key, dst); err != nil {
			return s, err
		}
	}

	for key, dst := range map[string]*int{
		"initialDownloadCount":   &s.InitialDownloadCount,
		"maxDownloadConcurrency": &s.MaxDownloadConcurrency,
	} {
		if err = queryInt(r.Form, key, dst); err != nil {
			return s, err
		}
	}
	s.BaseUrl, s.UserAgent = r.Form.Get("baseUrl"), r.Form.Get("userAgent")

	return s, nil
}
