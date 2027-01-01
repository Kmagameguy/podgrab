package db

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/libtnb/sqlite"
	"gorm.io/gorm"
)

func setupTestDB(t *testing.T) {
	t.Helper()

	oldDB := DB

	dsn := fmt.Sprintf(
		"file:%s?mode=memory&cache=shared",
		t.Name(),
	)

	testDB, err := gorm.Open(
		sqlite.Open(dsn),
		&gorm.Config{},
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := testDB.AutoMigrate(
		&Podcast{},
		&PodcastItem{},
	); err != nil {
		t.Fatal(err)
	}

	DB = testDB

	t.Cleanup(func() {
		DB = oldDB

		sqlDB, err := testDB.DB()
		if err == nil {
			sqlDB.Close()
		}
	})
}

func DBNowForTest() time.Time {
	return time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
}

func TestSetAllEpisodesToDownload(t *testing.T) {
	setupTestDB(t)

	items := []PodcastItem{
		{
			PodcastID:      "podcast-1",
			Title:          "Deleted episode",
			DownloadStatus: Deleted,
		},
		{
			PodcastID:      "podcast-1",
			Title:          "Downloaded episode",
			DownloadStatus: Downloaded,
		},
		{
			PodcastID:      "podcast-2",
			Title:          "Other podcast episode",
			DownloadStatus: Deleted,
		},
	}

	if err := DB.Create(&items).Error; err != nil {
		t.Fatal(err)
	}

	if err := SetAllEpisodesToDownload("podcast-1"); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		title string
		want  DownloadStatus
	}{
		{"Deleted episode", NotDownloaded},
		{"Downloaded episode", Downloaded},
		{"Other podcast episode", Deleted},
	}

	for _, tt := range tests {
		t.Run(tt.title, func(t *testing.T) {
			var item PodcastItem

			if err := DB.Where(
				"title = ?", tt.title,
			).First(&item).Error; err != nil {
				t.Fatal(err)
			}

			if item.DownloadStatus != tt.want {
				t.Errorf(
					"got status %v, want %v",
					item.DownloadStatus,
					tt.want,
				)
			}
		})
	}
}

func TestJobLockIsLocked(t *testing.T) {
	tests := []struct {
		name string
		lock *JobLock
		want bool
	}{
		{
			name: "nil lock",
			lock: nil,
			want: false,
		},
		{
			name: "zero date",
			lock: &JobLock{},
			want: false,
		},
		{
			name: "active lock",
			lock: &JobLock{
				Name:     "refresh-episodes",
				Duration: 30,
				Date:     DBNowForTest(),
			},
			want: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.lock.IsLocked(); got != tt.want {
				t.Errorf("IsLocked() = %v, want %v",
					got, tt.want)
			}
		})
	}
}

func TestGetEpisodeNumber(t *testing.T) {
	setupTestDB(t)

	baseDate := time.Date(
		2026, 1, 1, 12, 0, 0, 0, time.UTC,
	)

	items := []PodcastItem{
		{
			PodcastID: "podcast-1",
			Title:     "First",
			PubDate:   baseDate,
		},
		{
			PodcastID: "podcast-1",
			Title:     "Second",
			PubDate:   baseDate.Add(24 * time.Hour),
		},
		{
			PodcastID: "podcast-1",
			Title:     "Third",
			PubDate:   baseDate.Add(48 * time.Hour),
		},
	}

	if err := DB.Create(&items).Error; err != nil {
		t.Fatal(err)
	}

	for i, item := range items {
		var stored PodcastItem

		if err := DB.Where(
			"title = ?", item.Title,
		).First(&stored).Error; err != nil {
			t.Fatal(err)
		}

		got, err := GetEpisodeNumber(
			stored.ID,
			"podcast-1",
		)
		if err != nil {
			t.Fatalf("GetEpisodeNumber: %v", err)
		}

		want := i + 1

		if got != want {
			t.Errorf(
				"episode %q: got %d, want %d",
				item.Title, got, want,
			)
		}
	}
}

func TestGetEpisodeNumberUnknownEpisode(t *testing.T) {
	setupTestDB(t)

	_, err := GetEpisodeNumber(
		"missing-episode",
		"missing-podcast",
	)

	if err == nil {
		t.Fatal("expected error for nonexistent episode")
	}
}

func TestGetAllPodcastItemsByIds(t *testing.T) {
	setupTestDB(t)

	items := []PodcastItem{{Title: "one"}, {Title: "two"}, {Title: "three"}}
	if err := DB.Create(&items).Error; err != nil {
		t.Fatal(err)
	}
	one, two, three := items[0].ID, items[1].ID, items[2].ID

	for name, test := range map[string]struct {
		ids  []string
		want string
	}{
		"order given":         {[]string{three, one, two}, "three one two"},
		"first repeat wins":   {[]string{two, one, two}, "two one"},
		"quote":               {[]string{"x'", two}, "two"},
		"rewrites the clause": {[]string{"x' THEN 0 WHEN '" + two + "' THEN -1 WHEN 'y", one, two}, "one two"},
	} {
		t.Run(name, func(t *testing.T) {
			found, err := GetAllPodcastItemsByIds(test.ids)
			if err != nil {
				t.Fatal(err)
			}
			var titles []string
			for _, item := range *found {
				titles = append(titles, item.Title)
			}
			if got := strings.Join(titles, " "); got != test.want {
				t.Errorf("got %q, want %q", got, test.want)
			}
		})
	}
}

func TestGetPendingPodcastItems(t *testing.T) {
	setupTestDB(t)

	podcast := Podcast{Title: "Show"}
	if err := DB.Create(&podcast).Error; err != nil {
		t.Fatal(err)
	}

	for _, item := range []PodcastItem{
		{PodcastID: podcast.ID, Title: "Downloaded episode", DownloadStatus: Downloaded},
		{PodcastID: podcast.ID, Title: "Deleted episode", DownloadStatus: Deleted},
	} {
		if err := DB.Create(&item).Error; err != nil {
			t.Fatal(err)
		}
	}

	// Queued first, then one that is mid-download; the queue lists oldest first.
	if err := DB.Create(&PodcastItem{PodcastID: podcast.ID, Title: "Queued episode", DownloadStatus: NotDownloaded}).Error; err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	if err := DB.Create(&PodcastItem{PodcastID: podcast.ID, Title: "In-flight episode", DownloadStatus: Downloading}).Error; err != nil {
		t.Fatal(err)
	}

	got, err := GetPendingPodcastItems()
	if err != nil {
		t.Fatal(err)
	}

	var titles []string
	for _, item := range *got {
		titles = append(titles, item.Title)
		if item.Podcast.Title != "Show" {
			t.Errorf("%q: podcast not preloaded", item.Title)
		}
	}

	if joined := strings.Join(titles, ","); joined != "Queued episode,In-flight episode" {
		t.Errorf("pending: %v, want [Queued episode In-flight episode]", titles)
	}
}
