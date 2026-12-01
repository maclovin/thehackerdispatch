VERSION           ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT            ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
IMAGE             ?= ghcr.io/maclovin/thehackerdispatch
CONTAINER_TOOL    ?= docker
TEST_DATABASE_URL ?= postgres://thehacker:dispatch@localhost:5432/thehackerdispatch?sslmode=disable

LDFLAGS := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT)

.PHONY: build test lint db run up down image

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/thehackerdispatch ./cmd/thehackerdispatch

test:
	TEST_DATABASE_URL="$(TEST_DATABASE_URL)" go test ./...

lint:
	@test -z "$$(gofmt -l .)" || { gofmt -l .; exit 1; }
	go vet ./...
	@if command -v golangci-lint >/dev/null; then golangci-lint run; else echo "golangci-lint not installed, skipped"; fi

db:
	$(CONTAINER_TOOL) compose up -d --wait db

run:
	DATABASE_URL='postgres://thehacker:dispatch@localhost:5432/thehackerdispatch?sslmode=disable' \
	BASE_URL=http://localhost:8080 \
	SECRETS_KEY=ZGV2LW9ubHkta2V5LWRvLW5vdC11c2UtaW4tcHJvZCE= \
	LOG_LEVEL=debug \
	go run ./cmd/thehackerdispatch

up:
	$(CONTAINER_TOOL) compose up --build

down:
	$(CONTAINER_TOOL) compose down

image:
	$(CONTAINER_TOOL) build --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) -t $(IMAGE):$(VERSION) .
