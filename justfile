# Voyage Backend justfile

default:
    @just --list

# Run locally with live SQLite DB
dev:
    go run ./cmd/api

# Run locally seeded with sample travel emails & trips
dev-seed:
    go run ./cmd/api --seed

# Run one-shot IMAP sync and exit
sync-once:
    go run ./cmd/api --sync-once

# Run unit tests with race detector
test:
    go test -race ./...

# Build pure-Go binary
build:
    CGO_ENABLED=0 go build -o voyage-api ./cmd/api

# Generate Swagger documentation
swagger:
    swag init -g cmd/api/main.go -o docs/

# Docker Compose commands
up:
    docker compose up -d --build

down:
    docker compose down

logs:
    docker compose logs -f voyage-api

# Run Hurl integration tests against deployed backend configured in tests/hurl/.env
hurl:
    ./scripts/run-hurl.sh
