BINARY := ldrop
PKG    := ./...

.PHONY: build run run-repl test test-race cover cover-html vet fmt tidy clean help

help:
	@echo "targets:"
	@echo "  build       — go build -o $(BINARY) (TUI по умолчанию)"
	@echo "  run         — go run . (TUI по умолчанию)"
	@echo "  run-repl    — go run . -repl (классический REPL)"
	@echo "  test        — go test $(PKG)"
	@echo "  test-race   — go test -race -count=1 $(PKG)"
	@echo "  cover       — покрытие по пакетам (текст)"
	@echo "  cover-html  — HTML-отчёт coverage.html"
	@echo "  vet         — go vet $(PKG)"
	@echo "  fmt         — gofmt -w ."
	@echo "  tidy        — go mod tidy"
	@echo "  clean       — удалить бинарь и coverage-артефакты"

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
	@echo "открой coverage.html"

vet:
	go vet $(PKG)

fmt:
	gofmt -w .

tidy:
	go mod tidy

clean:
	rm -f $(BINARY) coverage.out coverage.html
