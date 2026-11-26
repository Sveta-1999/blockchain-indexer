.PHONY: run-fetcher build test vet

run-fetcher:
	go run ./cmd/fetcher

build:
	go build -o bin/fetcher ./cmd/fetcher

test:
	go test -race ./...

vet:
	go vet ./...