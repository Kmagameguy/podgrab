package main

import (
	"cmp"
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	_ "github.com/joho/godotenv/autoload"
	"github.com/kmagameguy/podgrab/internal/db"
	"github.com/kmagameguy/podgrab/internal/scheduler"
	"github.com/kmagameguy/podgrab/internal/service"
	"github.com/kmagameguy/podgrab/internal/web"
)

func main() {
	var err error
	db.DB, err = db.Init()
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	db.Migrate()

	db.UnlockAllJobs()
	service.RemovePartialDownloads()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go web.HandleWebsocketMessages()
	go assetEnv()
	go initCron(ctx)

	// listen and serve on 0.0.0.0:8080
	port := cmp.Or(os.Getenv("PORT"), "8080")
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           web.NewRouter(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	go func() {
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()
	log.Printf("podgrab %s listening on :%s", web.Version, port)

	<-ctx.Done()
	timeout, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := srv.Shutdown(timeout); err != nil {
		log.Printf("shutdown: %v", err)
	}
}

func initCron(ctx context.Context) {
	checkFrequency, err := strconv.Atoi(os.Getenv("CHECK_FREQUENCY"))
	if err != nil {
		checkFrequency = 30
		log.Print(err)
	} else if checkFrequency < 1 {
		log.Printf("CHECK_FREQUENCY must be at least 1 minute, using the default of 30")
		checkFrequency = 30
	}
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
	s.Run(ctx)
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
