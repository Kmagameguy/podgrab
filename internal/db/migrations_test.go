package db

import (
	"fmt"
	"os"
	"testing"
)

func openTestDB(t *testing.T) {
	t.Helper()
	t.Setenv("CONFIG", t.TempDir())
	conn, err := Init()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if s, err := conn.DB(); err == nil {
			s.Close()
		}
	})
}

func openExistingLibrary(t *testing.T) {
	t.Helper()
	openTestDB(t)
	script, err := os.ReadFile("testdata/existing_library.sql")
	if err != nil {
		t.Fatal(err)
	}

	sqlDB, err := DB.DB()
	if err != nil {
		t.Fatal(err)
	}

	if _, err := sqlDB.Exec(string(script)); err != nil {
		t.Fatal(err)
	}
}

func allRows(t *testing.T) map[string][]map[string]string {
	t.Helper()
	var tables []string
	DB.Raw("select name from sqlite_master where type='table'").Scan(&tables)
	out := map[string][]map[string]string{}
	for _, table := range tables {
		var found []map[string]any
		if err := DB.Table(table).Order("rowid").Find(&found).Error; err != nil {
			t.Fatal(err)
		}
		for _, r := range found {
			m := map[string]string{}
			for k, v := range r {
				m[k] = fmt.Sprint(v)
			}
			out[table] = append(out[table], m)
		}
	}
	return out
}

func assertRowsPreserved(t *testing.T, before, after map[string][]map[string]string) {
	t.Helper()
	for table, want := range before {
		got := after[table]
		if len(got) != len(want) {
			t.Errorf("%s: %d rows, had %d", table, len(got), len(want))
			continue
		}

		for i := range want {
			for column, v := range want[i] { // new columns are fine, changed or missing ones are not
				if g, ok := got[i][column]; !ok || g != v {
					t.Errorf("%s row %d, %s: %q became %q", table, i, column, v, g)
				}
			}
		}
	}
}

func TestMigrate_KeepsEveryRowOfAnExistingDatabase(t *testing.T) {
	openExistingLibrary(t)
	before := allRows(t)
	if len(before["podcasts"]) != 2 || len(before["podcast_items"]) != 3 || len(before["settings"]) != 1 {
		t.Fatalf("fixture did not load: %v", before)
	}
	Migrate()
	assertRowsPreserved(t, before, allRows(t))
	Migrate() // every restart runs migrations
	assertRowsPreserved(t, before, allRows(t))
}

func TestMigrate_ExistingDataStillLoadsThroughTheModels(t *testing.T) {
	openExistingLibrary(t)
	Migrate()

	s := GetOrCreateSetting()
	if s.DownloadOnAdd || s.InitialDownloadCount != 2 || !s.DontDownloadDeletedFromDisk || s.MaxDownloadConcurrency != 3 ||
		s.UserAgent != "my-agent/1.0" || s.BaseUrl != "https://pods.example.com" {
		t.Errorf("settings: %+v", s)
	}

	var podcasts []Podcast
	if err := GetAllPodcasts(&podcasts, "created_at"); err != nil || len(podcasts) != 2 {
		t.Fatalf("%d podcasts, %v", len(podcasts), err)
	}
	if podcasts[0].Title != "The Daily" || len(podcasts[0].Tags) != 1 || !podcasts[1].IsPaused {
		t.Errorf("podcasts: %+v", podcasts)
	}

	var item PodcastItem
	if err := GetPodcastItemById("episode-downloaded", &item); err != nil {
		t.Fatal(err)
	}
	if item.DownloadStatus != Downloaded || !item.IsPlayed || item.BookmarkDate.IsZero() ||
		item.DownloadPath != "/assets/The Daily/Episode-3-What's-Next.mp3" || item.PubDate.Year() != 2024 {
		t.Errorf("episode: %+v", item)
	}
}

// Very old libraries may have files but no download status.
func TestMigrate_OldRowsWithFilesAreMarkedDownloaded(t *testing.T) {
	openTestDB(t)
	Migrate()
	DB.Exec("delete from migrations")
	withFile, without := PodcastItem{DownloadPath: "/assets/a.mp3"}, PodcastItem{}
	CreatePodcastItem(&withFile)
	CreatePodcastItem(&without)
	Migrate()
	for id, want := range map[string]DownloadStatus{withFile.ID: Downloaded, without.ID: NotDownloaded} {
		var got PodcastItem
		GetPodcastItemById(id, &got)
		if got.DownloadStatus != want {
			t.Errorf("status %d, want %d", got.DownloadStatus, want)
		}
	}
}
