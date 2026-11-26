.PHONY: run-fetcher build test vet

run-fetcher:
	go run ./cmd/fetcher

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