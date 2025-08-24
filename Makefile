// ==== File: Makefile ====
.PHONY: build test test-cover install clean

# Default binary name
BINARY_NAME=go-run-watch

# Default Go command
GO=go

## build: builds the binary
build:
	@echo "Building $(BINARY_NAME)..."
	@$(GO) build -o $(BINARY_NAME) .

## test: runs all tests
test:
	@echo "Running tests..."
	@$(GO) test -v ./...

## test-cover: runs all tests and displays coverage
test-cover:
	@echo "Running tests with coverage..."
	@$(GO) test -v -cover ./...

## install: builds and installs the binary to your GOPATH
install: build
	@echo "Installing $(BINARY_NAME)..."
	@$(GO) install .

## clean: removes the built binary
clean:
	@echo "Cleaning up..."
	@rm -f $(BINARY_NAME)

help:
	@echo "Available commands:"
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2}'