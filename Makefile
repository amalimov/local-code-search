GOPATH  := $(shell go env GOPATH)
BINDIR  := $(GOPATH)/bin
BINARY  := lcs

.PHONY: build test fmt vet check install clean

build:
	go build -o bin/lcs ./cmd/lcs

test:
	go test ./...

fmt:
	gofmt -w -s .

vet:
	go vet ./...

check: fmt vet test

install:
	go install ./cmd/lcs
	@echo "Installed $(BINARY) to $(BINDIR)"

clean:
	go clean ./cmd/...
	rm -f bin/lcs
