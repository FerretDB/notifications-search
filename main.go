package main

import (
	"context"
	"log"
	"log/slog"
	"os"
	"time"

	"github.com/FerretDB/FerretDB/v2/ferretdb"

	"github.com/FerretDB/notifications-search/api"
	"github.com/FerretDB/notifications-search/github"
	"github.com/FerretDB/notifications-search/models"
	"github.com/FerretDB/notifications-search/ollama"
)

func main() {
	log.SetFlags(log.Lshortfile)
	slog.SetLogLoggerLevel(slog.LevelInfo)
	l := slog.Default()

	ctx := context.TODO()

	ol, err := ollama.NewClient("http://127.0.0.1:11434/", l.With("component", "ollama"))
	if err != nil {
		log.Fatal(err)
	}

	vectors, err := ol.Embed("")
	if err != nil {
		log.Fatal(err)
	}

	f, err := ferretdb.New(&ferretdb.Config{
		PostgreSQLURL: "postgresql://postgres:postgres@localhost:5432/postgres",
		ListenAddr:    "127.0.0.1:27017",
		StateDir:      ".",
		LogLevel:      slog.LevelInfo,
		LogOutput:     os.Stderr,
	})
	if err != nil {
		log.Fatal(err)
	}

	go f.Run(ctx)

	db, err := models.NewDB(f.MongoDBURI(), len(vectors[0]))
	if err != nil {
		log.Fatal(err)
	}

	server := api.NewServer("127.0.0.1:8080", db, ol, l.With("component", "api"))
	go server.Run(ctx)

	gh, err := github.NewClient(os.Getenv("GITHUB_TOKEN"), slog.Default())
	if err != nil {
		log.Fatal(err)
	}

	ghNsCh := make(chan []github.Notification, 10)

	go gh.Run(ctx, time.Now().Add(-60*24*time.Hour), ghNsCh)

	for ghNs := range ghNsCh {
		ns := make([]models.Notification, len(ghNs))
		titles := make([]string, len(ghNs))
		for i, ghN := range ghNs {
			ns[i] = *models.MakeNotification(&ghN)
			titles[i] = ns[i].Title
		}

		if vectors, err = ol.Embed(titles...); err != nil {
			l.Error("Failed to generate vectors", slog.Any("err", err))
		}
		for i, v := range vectors {
			ns[i].TitleVec = v
		}

		if err = db.Save(ctx, ns...); err != nil {
			l.Error("Failed to save notifications", slog.Any("err", err))
		}
	}
}
