.PHONY: run-fetcher build test vet db-up db-down db-shell

run-fetcher:
	go run ./cmd/fetcher

run-api:
	go run ./cmd/api

build:
	go build -o bin/fetcher ./cmd/fetcher

test:
	go test -race ./...

vet:
	go vet ./...

db-up:
	docker compose -f deploy/docker-compose.yml up -d

db-down:
	docker compose -f deploy/docker-compose.yml down

db-shell:
	docker exec -it indexer-postgres psql -U indexer -d indexer

DB_URL=postgres://indexer:indexer@localhost:5432/indexer?sslmode=disable

migrate-up:
	migrate -path migrations -database "$(DB_URL)" up

migrate-down:
	migrate -path migrations -database "$(DB_URL)" down 1