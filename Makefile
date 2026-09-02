BINARY         := ldrop
PKG            := ./...
DIST           := dist
LDFLAGS        := -s -w
GOVULNCHECK    ?= go run golang.org/x/vuln/cmd/govulncheck@latest
GOLANGCI_LINT  ?= go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest

.PHONY: build run run-repl release test test-race cover cover-html vet lint lint-fix vuln fmt tidy clean help

help:
	@echo "targets:"
	@echo "  build       build binary for the host OS (TUI is the default UI)"
	@echo "  release     cross-compile binaries for macOS/Linux/Windows into $(DIST)/"
	@echo "  run         go run . (TUI)"
	@echo "  run-repl    go run . -repl (classic REPL)"
	@echo "  test        go test $(PKG)"
	@echo "  test-race   go test -race -count=1 $(PKG)"
	@echo "  cover       per-package coverage (text)"
	@echo "  cover-html  HTML coverage report (coverage.html)"
	@echo "  vet         go vet $(PKG)"
	@echo "  lint        run golangci-lint"
	@echo "  lint-fix    run golangci-lint with --fix"
	@echo "  vuln        run govulncheck against $(PKG)"
	@echo "  fmt         gofmt -w ."
	@echo "  tidy        go mod tidy"
	@echo "  clean       remove binary, dist/ and coverage artifacts"

build:
	go build -ldflags "$(LDFLAGS)" -o $(BINARY) .

release:
	@mkdir -p $(DIST)
	GOOS=darwin  GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o $(DIST)/$(BINARY)-macos-arm64        .
	GOOS=darwin  GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o $(DIST)/$(BINARY)-macos-amd64        .
	GOOS=linux   GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o $(DIST)/$(BINARY)-linux-amd64        .
	GOOS=linux   GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o $(DIST)/$(BINARY)-linux-arm64        .
	GOOS=windows GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o $(DIST)/$(BINARY)-windows-amd64.exe  .
	GOOS=windows GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o $(DIST)/$(BINARY)-windows-arm64.exe  .
	@ls -lh $(DIST)

run:
	go run .

run-repl:
	go run . -repl

test:
	go test $(PKG)

test-race:
	go test -race -count=1 $(PKG)

cover:
	go test -count=1 -cover $(PKG)

cover-html:
	go test -count=1 -coverprofile=coverage.out -coverpkg=$(PKG) $(PKG)
	go tool cover -html=coverage.out -o coverage.html
	@echo "open coverage.html"

vet:
	go vet $(PKG)

lint:
	$(GOLANGCI_LINT) run

lint-fix:
	$(GOLANGCI_LINT) run --fix

vuln:
	$(GOVULNCHECK) $(PKG)

fmt:
	gofmt -w .

tidy:
	go mod tidy

clean:
	rm -rf $(BINARY) $(DIST) coverage.out coverage.html
