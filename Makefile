SHELL := /bin/sh

VERSION ?= 0.1.0
BIN := bin/calc
MODULE := github.com/xDarkicex/calc-cli
LDFLAGS := -s -w -X $(MODULE)/internal/cli.Version=$(VERSION)

.PHONY: build test race vet staticcheck cc lint fmt-check bench check clean

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) .

test:
	go test ./...

race:
	go test -race ./...

vet:
	go vet ./...

staticcheck:
	@command -v staticcheck >/dev/null 2>&1 || { \
		echo "staticcheck not found: go install honnef.co/go/tools/cmd/staticcheck@latest" >&2; \
		exit 1; \
	}
	staticcheck ./...

cc:
	@command -v gocyclo >/dev/null 2>&1 || { \
		echo "gocyclo not found: go install github.com/fzipp/gocyclo/cmd/gocyclo@latest" >&2; \
		exit 1; \
	}
	gocyclo -over 9 .

lint:
	golangci-lint run ./...

fmt-check:
	@files="$$(gofmt -l .)"; \
	if [ -n "$$files" ]; then \
		echo "gofmt needed for:" >&2; \
		echo "$$files" >&2; \
		exit 1; \
	fi

bench:
	go test -run '^$$' -bench . -benchmem ./calc

check: fmt-check vet staticcheck cc test race

clean:
	rm -rf bin
