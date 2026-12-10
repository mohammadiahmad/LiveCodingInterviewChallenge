package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadValidConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	contents := `{"server":{"address":":3000"},"database":{"path":"./data/tasks.db"},"uploads":{"directory":"./uploads"},"worker":{"count":3,"queue_capacity":12}}`
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Server.Address != ":3000" || cfg.Database.Path != "./data/tasks.db" || cfg.Uploads.Directory != "./uploads" {
		t.Fatalf("unexpected config values: %+v", cfg)
	}
	if cfg.Worker.Count != 3 || cfg.Worker.QueueCapacity != 12 {
		t.Fatalf("unexpected worker settings: %+v", cfg.Worker)
	}
}

func TestLoadRejectsUnknownField(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	contents := `{"server":{"address":":3000","addres":"typo"},"database":{"path":"db"},"uploads":{"directory":"uploads"},"worker":{"count":1,"queue_capacity":1}}`
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("Load() error = %v, want unknown field error", err)
	}
}

func TestValidateRejectsNonPositiveWorkerLimits(t *testing.T) {
	cfg := Config{
		Server:   ServerConfig{Address: ":3000"},
		Database: DatabaseConfig{Path: "db"},
		Uploads:  UploadConfig{Directory: "uploads"},
		Worker:   WorkerConfig{Count: 0, QueueCapacity: 1},
	}
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "worker.count") {
		t.Fatalf("Validate() error = %v, want worker.count error", err)
	}
}
