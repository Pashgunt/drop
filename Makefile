BINARY := ldrop
PKG    := ./...

.PHONY: build run run-repl test test-race cover cover-html vet fmt tidy clean help

help:
	@echo "targets:"
	@echo "  build       build binary (TUI is the default UI)"
	@echo "  run         go run . (TUI)"
	@echo "  run-repl    go run . -repl (classic REPL)"
	@echo "  test        go test $(PKG)"
	@echo "  test-race   go test -race -count=1 $(PKG)"
	@echo "  cover       per-package coverage (text)"
	@echo "  cover-html  HTML coverage report (coverage.html)"
	@echo "  vet         go vet $(PKG)"
	@echo "  fmt         gofmt -w ."
	@echo "  tidy        go mod tidy"
	@echo "  clean       remove binary and coverage artifacts"

build:
	go build -o $(BINARY) .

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

fmt:
	gofmt -w .

tidy:
	go mod tidy

clean:
	rm -f $(BINARY) coverage.out coverage.html
