package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"

	"nodeseek/internal/app"
	"nodeseek/internal/config"
	"nodeseek/internal/db"
	"nodeseek/internal/markdown"
	"nodeseek/web"
)

func main() {
	cfg := config.Load()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("postgres: %v", err)
	}
	defer pool.Close()

	rdb := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr, Password: cfg.RedisPass, DB: cfg.RedisDB})
	if err := rdb.Ping(ctx).Err(); err != nil {
		log.Fatalf("redis: %v", err)
	}
	defer rdb.Close()

	md, err := markdown.New([]string{cfg.SiteHost}, 0, markdown.WithStickerDir(filepath.Join(cfg.PublicDir, "static", "image", "sticker")))
	if err != nil {
		log.Fatalf("markdown: %v", err)
	}

	a, err := app.New(cfg, pool, rdb, md, web.Templates())
	if err != nil {
		log.Fatalf("app: %v", err)
	}
	if cfg.BackgroundJobs {
		a.StartJobs(ctx)
	} else {
		log.Print("BACKGROUND_JOBS=false: background jobs are left to the other container")
	}

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           a.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	go func() {
		log.Printf("listening on %s (%s)", cfg.Listen, cfg.SiteURL)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()
	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	srv.Shutdown(shutdownCtx)
}
