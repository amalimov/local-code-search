GOPATH   := $(shell go env GOPATH)
BINDIR   := $(GOPATH)/bin
BINARIES := local-code-index local-code-search local-code-mcp

.PHONY: build test fmt vet check install clean

build:
	go build ./cmd/...

test:
	go test ./...

fmt:
	gofmt -w -s .

vet:
	go vet ./...

check: fmt vet test

install:
	go install ./cmd/local-code-index
	go install ./cmd/local-code-search
	go install ./cmd/local-code-mcp
	@echo "Installed to $(BINDIR)"

clean:
	go clean ./cmd/...
