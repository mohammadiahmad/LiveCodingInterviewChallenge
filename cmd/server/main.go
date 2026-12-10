package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"LiveCodingInterviewChallenge/internal/config"
	"LiveCodingInterviewChallenge/internal/task"
	"LiveCodingInterviewChallenge/internal/worker"
	"github.com/gofiber/fiber/v2"
)

func main() {
	cfg, err := config.Load(env("CONFIG_FILE", "config.json"))
	if err != nil {
		log.Fatal(err)
	}
	dbPath := cfg.Database.Path
	uploadDir := cfg.Uploads.Directory
	if err := os.MkdirAll(filepath.Dir(dbPath), 0750); err != nil {
		log.Fatal(err)
	}
	ctx := context.Background()
	repo, err := task.OpenRepository(ctx, dbPath)
	if err != nil {
		log.Fatal(err)
	}
	defer repo.Close()
	pool := worker.NewPool(ctx, repo, cfg.Worker.Count, cfg.Worker.QueueCapacity, func(context.Context, task.Task) error { return nil })
	service := task.NewService(repo, pool, uploadDir)
	app := fiber.New()
	app.Get("/", func(c *fiber.Ctx) error {
		return c.SendFile("./web/index.html")
	})
	task.RegisterRoutes(app, task.NewHandler(service))
	go func() {
		if err := app.Listen(cfg.Server.Address); err != nil {
			log.Printf("server stopped: %v", err)
		}
	}()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := app.ShutdownWithContext(shutdownCtx); err != nil {
		log.Printf("http shutdown: %v", err)
	}
	pool.Shutdown()
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
