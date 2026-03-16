.PHONY: build test test-integration lint clean docker-build docker-up docker-down

BINARY := docbridge

build:
	go build -o $(BINARY) ./cmd/server

test:
	go test ./...

test-integration:
	go test -tags integration ./...

lint:
	go vet ./...

clean:
	rm -f $(BINARY)

docker-build:
	docker compose build

docker-up:
	docker compose up --build

docker-down:
	docker compose down
