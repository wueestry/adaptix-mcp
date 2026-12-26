BINARY  := adaptix-mcp
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X main.version=$(VERSION)

.PHONY: build test vet run

build:
	go build -ldflags "$(LDFLAGS)" -o bin/$(BINARY) ./cmd/adaptix-mcp

test:
	go test ./... -race

vet:
	go vet ./...

run:
	go run -ldflags "$(LDFLAGS)" ./cmd/adaptix-mcp
