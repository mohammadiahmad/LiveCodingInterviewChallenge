re.PHONY: run build test coverage

CONFIG_FILE ?= config.json

run:
	CONFIG_FILE=$(CONFIG_FILE) go run ./cmd/server

build:
	go build -o bin/server ./cmd/server

test:
	go test ./...

coverage:
	go test -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out
