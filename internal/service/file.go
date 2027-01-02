package service

import (
	"archive/tar"
	"compress/gzip"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	stringy "github.com/gobeam/stringy"
	"github.com/kmagameguy/podgrab/internal/db"
	"github.com/kmagameguy/podgrab/internal/sanitize"
)

const partialPrefix = ".partial-"

func fetch(link, finalPath string) (_ string, err error) {
	if _, statErr := os.Stat(finalPath); !os.IsNotExist(statErr) {
		changeOwnership(finalPath)
		return finalPath, nil
	}
	defer func() {
		if err != nil {
			Logger.Error("Download failed: "+link, "error", err)
		}
	}()

	req, err := getRequest(link)
	if err != nil {
		return "", err
	}
	resp, err := httpClient().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("unexpected status %s", resp.Status)
	}

	tmp, err := os.CreateTemp(filepath.Dir(finalPath), partialPrefix+"*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name()) // does nothing once renamed

	_, err = io.Copy(tmp, resp.Body)
	_ = tmp.Chmod(0o644)
	if err = errors.Join(err, tmp.Close()); err != nil {
		return "", err
	}
	if err = os.Rename(tmp.Name(), finalPath); err != nil {
		return "", err
	}
	changeOwnership(finalPath)

	return finalPath, nil
}

func RemovePartialDownloads() {
	filepath.WalkDir(os.Getenv("DATA"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasPrefix(d.Name(), partialPrefix) {
			os.Remove(p)
		}
		return nil
	})
}

func Download(link string, episodeTitle string, podcastName string, prefix string) (string, error) {
	if link == "" {
		return "", errors.New("Download path empty")
	}

	fileName, err := getFileName(link, episodeTitle, ".mp3")
	if err != nil {
		Logger.Error("Download failed: "+link, "error", err)
		return "", err
	}
	if prefix != "" {
		fileName = fmt.Sprintf("%s-%s", prefix, fileName)
	}
	folder := createDataFolderIfNotExists(podcastName)

	return fetch(link, path.Join(folder, fileName))
}

func GetPodcastLocalImagePath(link string, podcastName string) string {
	fileName, err := getFileName(link, "folder", ".jpg")
	if err != nil {
		return ""
	}
	folder := createDataFolderIfNotExists(podcastName)

	finalPath := path.Join(folder, fileName)
	return finalPath
}

func CreateNfoFile(podcast *db.Podcast) error {
	fileName := "album.nfo"
	folder := createDataFolderIfNotExists(podcast.Title)

	finalPath := path.Join(folder, fileName)

	type NFO struct {
		XMLName xml.Name `xml:"album"`
		Title   string   `xml:"title"`
		Type    string   `xml:"type"`
		Thumb   string   `xml:"thumb"`
	}

	toSave := NFO{
		Title: podcast.Title,
		Type:  "Broadcast",
		Thumb: podcast.Image,
	}
	out, err := xml.MarshalIndent(toSave, " ", "  ")
	if err != nil {
		return err
	}
	toPersist := xml.Header + string(out)
	return os.WriteFile(finalPath, []byte(toPersist), 0644)
}

func DownloadPodcastCoverImage(link string, podcastName string) (string, error) {
	if link == "" {
		return "", errors.New("Download path empty")
	}

	fileName, err := getFileName(link, "folder", ".jpg")
	if err != nil {
		return "", err
	}
	folder := createDataFolderIfNotExists(podcastName)

	return fetch(link, path.Join(folder, fileName))
}

func DownloadImage(link string, episodeId string, podcastName string) (string, error) {
	if link == "" {
		return "", errors.New("Download path empty")
	}

	fileName, err := getFileName(link, episodeId, ".jpg")
	if err != nil {
		return "", err
	}
	folder := createDataFolderIfNotExists(podcastName)
	imageFolder := createFolder("images", folder)

	return fetch(link, path.Join(imageFolder, fileName))
}
func changeOwnership(path string) {
	uid, err1 := strconv.Atoi(os.Getenv("PUID"))
	gid, err2 := strconv.Atoi(os.Getenv("PGID"))
	fmt.Println(path)
	if err1 == nil && err2 == nil {
		fmt.Println(path + " : Attempting change")
		os.Chown(path, uid, gid)
	}

}
func DeleteFile(filePath string) error {
	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		return err
	}
	if err := os.Remove(filePath); err != nil {
		return err
	}
	return nil
}
func FileExists(filePath string) bool {
	_, err := os.Stat(filePath)
	return err == nil

}

func GetAllBackupFiles() ([]string, error) {
	var files []string
	folder := createConfigFolderIfNotExists("backups")
	err := filepath.Walk(folder, func(path string, info os.FileInfo, err error) error {
		if !info.IsDir() {
			files = append(files, path)
		}
		return nil
	})
	sort.Sort(sort.Reverse(sort.StringSlice(files)))
	return files, err
}

func GetFileSize(path string) (int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

func deleteOldBackup() {
	files, err := GetAllBackupFiles()
	if err != nil {
		return
	}
	if len(files) <= 5 {
		return
	}

	toDelete := files[5:]
	for _, file := range toDelete {
		fmt.Println(file)
		DeleteFile(file)
	}
}

func GetFileSizeFromUrl(url string) (int64, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Head(url)
	if err != nil {
		return 0, err
	}

	// Is our request ok?

	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("Did not receive 200")
	}

	size, err := strconv.Atoi(resp.Header.Get("Content-Length"))
	if err != nil {
		return 0, err
	}

	return int64(size), nil
}

func CreateBackup() (string, error) {
	backupFileName := "podgrab_backup_" + time.Now().Format("2006.01.02_150405") + ".tar.gz"
	folder := createConfigFolderIfNotExists("backups")
	configPath := os.Getenv("CONFIG")

	scratch, err := os.MkdirTemp(configPath, ".backup-*")
	if err != nil {
		return "", fmt.Errorf("create snapshot folder: %w", err)
	}
	defer os.RemoveAll(scratch)

	// use VACUUM INTO to collect everything since the db runs w/WAL mode
	snapshot := filepath.Join(scratch, "podgrab.db")
	if err := db.DB.Exec("VACUUM INTO ?", snapshot).Error; err != nil {
		return "", fmt.Errorf("snapshot database: %w", err)
	}

	tarballFilePath := path.Join(folder, backupFileName)
	if err := writeTarball(tarballFilePath, snapshot, path.Join(configPath, "podgrab.db")); err != nil {
		_ = os.Remove(tarballFilePath)
		return "", fmt.Errorf("write tarball %q: %w", tarballFilePath, err)
	}

	deleteOldBackup()

	return backupFileName, nil
}

func writeTarball(dest, src, name string) (err error) {
	file, err := os.Create(dest)
	if err != nil {
		return err
	}

	gzipWriter := gzip.NewWriter(file)
	tarWriter  := tar.NewWriter(gzipWriter)
	defer func() {
		err = errors.Join(err, tarWriter.Close(), gzipWriter.Close(), file.Close())
	}()

	return addFileToTarWriter(src, name, tarWriter)
}

func addFileToTarWriter(filePath, name string, tarWriter *tar.Writer) error {
	file, err := os.Open(filePath)
	if err != nil {
		return errors.New(fmt.Sprintf("Could not open file '%s', got error '%s'", filePath, err.Error()))
	}
	defer file.Close()

	stat, err := file.Stat()
	if err != nil {
		return errors.New(fmt.Sprintf("Could not get stat for file '%s', got error '%s'", filePath, err.Error()))
	}

	header := &tar.Header{
		Name:    name,
		Size:    stat.Size(),
		Mode:    int64(stat.Mode()),
		ModTime: stat.ModTime(),
	}

	err = tarWriter.WriteHeader(header)
	if err != nil {
		return errors.New(fmt.Sprintf("Could not write header for file '%s', got error '%s'", filePath, err.Error()))
	}

	_, err = io.Copy(tarWriter, file)
	if err != nil {
		return errors.New(fmt.Sprintf("Could not copy the file '%s' data to the tarball, got error '%s'", filePath, err.Error()))
	}

	return nil
}
func httpClient() *http.Client {
	client := http.Client{
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			return nil
		},
	}

	return &client
}

func getRequest(url string) (*http.Request, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}

	setting := db.GetOrCreateSetting()
	if len(setting.UserAgent) > 0 {
		req.Header.Set("User-Agent", setting.UserAgent)
	}

	req.Header.Set("Accept", "application/rss+xml, application/atom+xml, application/xml, text/xml, */*",)

	return req, nil
}

func createFolder(folder string, parent string) string {
	folder = cleanFileName(folder)
	folderPath := path.Join(parent, folder)
	if _, err := os.Stat(folderPath); os.IsNotExist(err) {
		os.MkdirAll(folderPath, 0777)
		changeOwnership(folderPath)
	}
	return folderPath
}

func createDataFolderIfNotExists(folder string) string {
	dataPath := os.Getenv("DATA")
	return createFolder(folder, dataPath)
}
func createConfigFolderIfNotExists(folder string) string {
	dataPath := os.Getenv("CONFIG")
	return createFolder(folder, dataPath)
}

func deletePodcastFolder(podcast db.Podcast) error {
	root := os.Getenv("DATA")
	name := cleanFileName(podcast.Title)
	dir := filepath.Join(root, name)
	if rel, err := filepath.Rel(root, dir); err != nil || rel == "." || !filepath.IsLocal(rel) {
		Logger.Warn("Not removing podcast folder: the folder cannot be found", "title", podcast.Title)
		return nil
	}

	var podcasts []db.Podcast
	if err := db.GetAllPodcasts(&podcasts, ""); err != nil {
		return err
	}

	for _, other := range podcasts {
		// Use EqualFold because some file systems are case insensitive.
		if other.ID != podcast.ID && strings.EqualFold(cleanFileName(other.Title), name) {
			Logger.Warn("Not removing podcast folder: another podcast uses it", "folder", dir)
			return nil
		}
	}

	return os.RemoveAll(dir)
}

func getFileName(link string, title string, defaultExtension string) (string, error) {
	fileUrl, err := url.Parse(link)
	if err != nil {
		return "", err
	}

	parsed := fileUrl.Path
	ext := filepath.Ext(parsed)

	if len(ext) == 0 {
		ext = defaultExtension
	}
	str := stringy.New(cleanFileName(title))
	return str.KebabCase().Get() + ext, nil

}

func cleanFileName(original string) string {
	return sanitize.Name(original)
}
