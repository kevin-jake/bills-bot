// Command bot serves the household's bills app, and runs its Telegram bot while one is
// configured.
package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/kevin-jake/bills-bot/internal/config"
	"github.com/kevin-jake/bills-bot/internal/scheduler"
	"github.com/kevin-jake/bills-bot/internal/storage"
	"github.com/kevin-jake/bills-bot/internal/telegram"
	"github.com/kevin-jake/bills-bot/internal/tracker"
	"github.com/kevin-jake/bills-bot/internal/web"
	"gorm.io/gorm"
)

func main() {
	var err error
	if len(os.Args) > 1 {
		err = runCommand(os.Args[1:], os.Stdin, os.Stdout)
	} else {
		err = serve()
	}
	if err != nil {
		log.Fatal(err)
	}
}

// openDatabase opens the database at path and brings its schema up to date.
func openDatabase(path string) (*gorm.DB, error) {
	db, err := storage.Open(path)
	if err != nil {
		return nil, err
	}
	migrations, err := storage.FindMigrationsDir()
	if err != nil {
		return nil, err
	}
	return db, storage.Migrate(db, migrations)
}

// serve runs the web server until it fails or the process is told to stop.
func serve() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	db, err := openDatabase(cfg.DBPath)
	if err != nil {
		return err
	}
	tr := tracker.New(db)

	// Left nil without Telegram, and the scheduler then only opens the month.
	var poster scheduler.Poster
	if cfg.TelegramToken != "" {
		bot, err := telegram.New(cfg, tr)
		if err != nil {
			return err
		}
		go bot.Start()
		poster = bot
	}

	// The scheduler runs beside the web server and the bot, all going through the same
	// Tracker, whose mutex is what keeps a month opening at eight in the morning from crossing
	// a tap on the Board. Local work turns it off, so a dev database is not opened months ahead.
	if cfg.SchedulerEnabled {
		jobs := scheduler.New(tr, poster)
		jobs.Start()
		defer jobs.Stop()
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	server := web.New(cfg, tr)
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	log.Printf("serving the app on %s", cfg.ListenAddr)

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	finish, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return server.Shutdown(finish)
}
