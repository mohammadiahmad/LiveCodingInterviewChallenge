package config

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

type Config struct {
	Server   ServerConfig   `json:"server"`
	Database DatabaseConfig `json:"database"`
	Uploads  UploadConfig   `json:"uploads"`
	Worker   WorkerConfig   `json:"worker"`
}

type ServerConfig struct {
	Address string `json:"address"`
}

type DatabaseConfig struct {
	Path string `json:"path"`
}

type UploadConfig struct {
	Directory string `json:"directory"`
}

type WorkerConfig struct {
	Count         int `json:"count"`
	QueueCapacity int `json:"queue_capacity"`
}

func Load(path string) (Config, error) {
	file, err := os.Open(path)
	if err != nil {
		return Config{}, fmt.Errorf("open config %q: %w", path, err)
	}
	defer file.Close()

	var cfg Config
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("decode config %q: %w", path, err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		if err == nil {
			return Config{}, fmt.Errorf("decode config %q: multiple JSON values", path)
		}
		return Config{}, fmt.Errorf("decode config %q: %w", path, err)
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, fmt.Errorf("invalid config %q: %w", path, err)
	}
	return cfg, nil
}

func (c Config) Validate() error {
	var missing []string
	if strings.TrimSpace(c.Server.Address) == "" {
		missing = append(missing, "server.address")
	}
	if strings.TrimSpace(c.Database.Path) == "" {
		missing = append(missing, "database.path")
	}
	if strings.TrimSpace(c.Uploads.Directory) == "" {
		missing = append(missing, "uploads.directory")
	}
	if len(missing) > 0 {
		return fmt.Errorf("required values are empty: %s", strings.Join(missing, ", "))
	}
	if c.Worker.Count < 1 {
		return fmt.Errorf("worker.count must be greater than zero")
	}
	if c.Worker.QueueCapacity < 1 {
		return fmt.Errorf("worker.queue_capacity must be greater than zero")
	}
	return nil
}
