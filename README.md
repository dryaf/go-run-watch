
# go-run-watch

A simple, lightweight, zero-dependency* file watcher and live-reloader for Go projects.

This tool watches your project files for changes and automatically restarts your application. It is designed to be a minimal, trustworthy alternative to larger tools.

_*It has a single, well-trusted dependency: `github.com/fsnotify/fsnotify` for reliable, cross-platform file system notifications._

## Why?

Many live-reloading tools are feature-rich but come with a complex configuration and numerous dependencies. `go-run-watch` is built for developers who want a simple utility that does one thing well: watch files and restart the server.

-   **Minimal Configuration**: Just an optional `_ignore_watch.txt` file.
-   **Lightweight**: A single Go file with one dependency.
-   **Trustworthy**: Simple, readable code that is easy to understand and is backed by a high-coverage test suite.

## Installation

You can install `go-run-watch` globally to use it across all your projects.

```bash
# Clone the repository
git clone <your-repo-url>
cd go-run-watch

# Use the Makefile to install
make install
```
This will place the `go-run-watch` binary in your `$GOPATH/bin` directory.

## Usage

Navigate to the root of your Go project.

**Default Command:**

To watch your project and run it with the default `go run .` command:
```bash
go-run-watch
```

**Custom Command:**

To specify a custom command, provide it as an argument in quotes:
```bash
go-run-watch "go run ./cmd/server"
```
```bash
go-run-watch "go test ./..."
```

### Ignoring Files

To ignore specific files, directories, or patterns, create a file named `_ignore_watch.txt` in your project's root directory. Add one pattern per line.

**Example `_ignore_watch.txt`:**

```
# Comments are ignored

# Ignore directories by ending with a slash
.git/
vendor/
tmp/
dist/

# Ignore files with a glob pattern
*.log
*.tmp

# Ignore a specific file
.env
```
