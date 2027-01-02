package service_test

// These tests record what the app does today. Tests that involve known bugs
// are commented with things like: "Current behavior, not desired" just so they're
// captured. Remember to update or remove these tests once the bug(s) are addressed.
import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/kmagameguy/podgrab/internal/db"
	"github.com/kmagameguy/podgrab/internal/fakefeed"
	"github.com/kmagameguy/podgrab/internal/service"
	"github.com/libtnb/sqlite"
	"gorm.io/gorm"
)

func TestDownload_Filenames(t *testing.T) {
	raw, err := os.ReadFile("testdata/filenames.json")
	if err != nil {
		t.Fatal(err)
	}

	var cases []struct{ Title, Folder, File string }
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}

	data, feeds := newLibrary(t)
	for _, c := range cases {
		t.Run(c.Title, func(t *testing.T) {
			got, err := service.Download(feeds.URL+"/media/a.mp3?tok=1", c.Title, c.Title, "")
			if err != nil {
				t.Fatal(err)
			}
			if want := filepath.Join(data, c.Folder, c.File); got != want {
				rel, _ := filepath.Rel(data, got)
				t.Errorf("saved to %q, want %q", rel, c.Folder+"/"+c.File)
			}
			os.Remove(got)
			if got, want := service.GetPodcastLocalImagePath(feeds.URL+"/img/x.jpg", c.Title), filepath.Join(data, c.Folder, "folder.jpg"); got != want {
				t.Errorf("cover art looked for at %q, want %q", got, want)
			}
		})
	}
}

func TestDownload_ExtensionComesFromTheURL(t *testing.T) {
	_, feeds := newLibrary(t)
	for url, want := range map[string]string{
		"/media/a.m4a":            "Ep.m4a",
		"/media/a.mp3?x=y.zip":    "Ep.mp3",
		"/media/no-extension?a=1": "Ep.mp3",
	} {
		got, err := service.Download(feeds.URL+url, "Ep", "Show", "")
		if err != nil || filepath.Base(got) != want {
			t.Errorf("%s saved as %q (%v), want %q", url, filepath.Base(got), err, want)
		}
	}
}

func TestDownload_AnExistingFileIsAdoptedNotOverwritten(t *testing.T) {
	data, feeds := newLibrary(t)
	existing := filepath.Join(data, "My Show", "Old-Episode.mp3")
	write(t, existing, "original")
	item := queue(t, addPodcast(t, "My Show", "u"), feeds, "Old Episode")
	downloadQueue(t)
	if got := reload(item.ID); got.DownloadPath != existing || read(existing) != "original" {
		t.Errorf("path %q, content %q", got.DownloadPath, read(got.DownloadPath))
	}
}

// Current behavior, not desired: Two episodes without a date or number prefix and a matching title share
// a file/filename. This conflict breaks the second audio track.
func TestDownload_EpisodesWithTheSameTitleShareAFile(t *testing.T) {
	_, feeds := newLibrary(t)
	configure(t, func(s *db.Setting) { s.MaxDownloadConcurrency = 1 })
	p := addPodcast(t, "Show", "u")
	var ids []string
	for _, url := range []string{"/media/first.mp3", "/media/second.mp3"} {
		ids = append(ids, addEpisode(t, db.PodcastItem{PodcastID: p.ID, Title: "Trailer", FileURL: feeds.URL + url}).ID)
	}

	downloadQueue(t)
	a, b := reload(ids[0]), reload(ids[1])
	if a.DownloadStatus != db.Downloaded || b.DownloadStatus != db.Downloaded || a.DownloadPath != b.DownloadPath {
		t.Fatalf("statuses %d/%d, paths %q and %q", a.DownloadStatus, b.DownloadStatus, a.DownloadPath, b.DownloadPath)
	}

	kept := read(a.DownloadPath)
	if feeds.MediaHits() != 1 || (kept != fakefeed.Audio("/media/first.mp3") && kept != fakefeed.Audio("/media/second.mp3")) {
		t.Errorf("%d requests, file holds %q", feeds.MediaHits(), kept)
	}

	service.DeleteEpisodeFile(a.ID)
	if !gone(b.DownloadPath) {
		t.Error("deleting one kept the other's file")
	}
}

func TestDownloadImageAndNfo_PlacedBesideTheEpisodes(t *testing.T) {
	data, feeds := newLibrary(t)
	id := "0b7c6f0e-1d2a-4c3b-9e8f-112233445566"
	got, err := service.DownloadImage(feeds.URL+"/img/art.png", id, "Show")
	if want := filepath.Join(data, "Show", "images", id+".png"); err != nil || got != want {
		t.Errorf("episode image at %q (%v), want %q", got, err, want)
	}
	if err := service.CreateNfoFile(&db.Podcast{Title: "Show", Image: fakefeed.Audio("x")}); err != nil {
		t.Fatal(err)
	}
	if read(filepath.Join(data, "Show", "album.nfo")) == "" {
		t.Error("album.nfo not written")
	}
}

func TestCreateBackup_ContainsTheDatabaseAndKeepsFive(t *testing.T) {
	newLibrary(t)
	addPodcast(t, "Show", "u")
	config := os.Getenv("CONFIG")
	for i := 1; i <= 5; i++ {
		write(t, filepath.Join(config, "backups", fmt.Sprintf("podgrab_backup_2020.01.0%d_000000.tar.gz", i)), "old")
	}

	name, err := service.CreateBackup()
	if err != nil {
		t.Fatal(err)
	}

	files, _ := service.GetAllBackupFiles()
	if len(files) != 5 || filepath.Base(files[0]) != name || filepath.Base(files[4]) != "podgrab_backup_2020.01.02_000000.tar.gz" {
		t.Errorf("kept the wrong backups: %v", files)
	}

	f, err := os.Open(files[0])
	if err != nil {
		t.Fatal(err)
	}

	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}

	r := tar.NewReader(z)
	h, err := r.Next()
	if err != nil {
		t.Fatal(err)
	}

	if filepath.Base(h.Name) != "podgrab.db" {
		t.Fatalf("backup holds %s", h.Name)
	}

	body, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}

	restored := filepath.Join(t.TempDir(), "restored.db")
	write(t, restored, string(body))
	conn, err := gorm.Open(sqlite.Open(restored), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}

	var podcasts int64
	if err := conn.Model(&db.Podcast{}).Count(&podcasts).Error; err != nil || podcasts != 1 {
		t.Errorf("restored backup has %d podcasts, want 1 (err %v)", podcasts, err)
	}
}

func TestCreateBackup_FailureLeavesNoPartialArchive(t *testing.T) {
	newLibrary(t)
	conn, err := db.DB.DB()
	if err != nil {
		t.Fatal(err)
	}

	conn.Close() // force an error

	if _, err := service.CreateBackup(); err == nil {
		t.Fatal("want an error")
	}

	if files, _ := service.GetAllBackupFiles(); len(files) != 0 {
		t.Errorf("left behind: %v", files)
	}
}
