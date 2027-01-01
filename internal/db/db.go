package db

import (
	"fmt"
	"log"
	"os"
	"path"

	"github.com/libtnb/sqlite"

	"gorm.io/gorm"
)

var DB *gorm.DB

func Init() (*gorm.DB, error) {
	configPath := os.Getenv("CONFIG")
	dbPath := path.Join(configPath, "podgrab.db")
	log.Println(dbPath)
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		fmt.Println("db err: ", err)
		return nil, err
	}

	if err := db.Exec("PRAGMA journal_mode=WAL").Error; err != nil {
		return nil, fmt.Errorf("failed to enable SQLite WAL mode: %w", err)
	}

	localDB, _ := db.DB()
	localDB.SetMaxIdleConns(10)
	DB = db

	return DB, nil
}

func Migrate() {
	DB.AutoMigrate(&Podcast{}, &PodcastItem{}, &Setting{}, &Migration{}, &JobLock{}, &Tag{})
	RunMigrations()
}

func GetDB() *gorm.DB {
	return DB
}
