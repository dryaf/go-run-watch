// ==== File: main.go ====
// go-run-watch: A simple, lightweight file watcher and live-reloader for Go.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/fsnotify/fsnotify"
)

// Global variables to manage the running command and its state.
var (
	// The currently running child process.
	currentCmd *exec.Cmd
	// A mutex to prevent race conditions when accessing currentCmd.
	cmdMutex sync.Mutex
	// The list of glob patterns to ignore.
	ignorePatterns []string
	// The name of the binary this tool might be compiled to.
	selfExeName string
	// The command that will be executed upon a file change.
	commandToRun string
)

// restartProcess is a function variable to allow for mocking in tests.
var restartProcess = func() {
	log.Println("--> Restarting application...")
	stopProcess()
	startProcess(commandToRun)
}

const (
	// The name of the file containing ignore patterns.
	ignoreFileName = "_ignore_watch.txt"
	// The duration to wait for more file changes before restarting.
	debounceDuration = 750 * time.Millisecond
	// The name of this tool, used as a fallback and for logging.
	toolName = "go-run-watch"
	// The default command to execute if none is provided.
	defaultCommand = "go run ."
)

// main is the entry point. It wraps the testable run() function.
func main() {
	if err := run(os.Args); err != nil {
		log.Fatalf("Error: %v", err)
	}
}

// parseCommand determines which command to run based on os.Args.
func parseCommand(args []string) string {
	if len(args) > 1 {
		return args[1]
	}
	return defaultCommand
}

// run contains the core application logic and is designed to be testable.
func run(args []string) error {
	log.Printf("Starting %s...", toolName)

	commandToRun = parseCommand(args)
	log.Printf("Will run command: `%s`", commandToRun)

	exe, err := os.Executable()
	if err != nil {
		log.Printf("Warning: could not determine executable name: %v", err)
		exe = toolName
	}
	selfExeName = filepath.Base(exe)

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)

	loadIgnorePatterns()

	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("failed to create file watcher: %w", err)
	}
	defer watcher.Close()

	if err := setupWatcher(watcher); err != nil {
		return fmt.Errorf("error setting up watcher: %w", err)
	}

	restartTrigger := make(chan bool, 1)
	go debouncer(restartTrigger)

	go func() {
		for {
			select {
			case event, ok := <-watcher.Events:
				if !ok {
					return
				}
				if !isIgnored(event.Name) {
					log.Printf("Change detected: %s", event.Name)
					restartTrigger <- true
				}
			case err, ok := <-watcher.Errors:
				if !ok {
					return
				}
				log.Printf("Watcher error: %v", err)
			}
		}
	}()

	restartProcess()

	<-sig
	log.Println("Shutdown signal received, stopping process...")
	stopProcess()
	log.Printf("%s stopped.", toolName)
	return nil
}

// debouncer waits for a signal and then, after a period of inactivity,
// triggers a process restart.
func debouncer(restartTrigger <-chan bool) {
	var timer *time.Timer
	for {
		<-restartTrigger
		if timer != nil {
			timer.Stop()
		}
		timer = time.AfterFunc(debounceDuration, restartProcess)
	}
}

// startProcess executes a command string via the system's shell.
func startProcess(commandString string) {
	cmdMutex.Lock()
	defer cmdMutex.Unlock()

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("powershell", "-Command", commandString)
	} else {
		cmd = exec.Command("/bin/sh", "-c", commandString)
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if runtime.GOOS != "windows" {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	}

	if err := cmd.Start(); err != nil {
		log.Printf("Failed to start process: %v", err)
		return
	}

	currentCmd = cmd
	pid := cmd.Process.Pid
	log.Printf("Application started with PID: %d", pid)

	go func() {
		err := cmd.Wait()
		cmdMutex.Lock()
		defer cmdMutex.Unlock()
		if currentCmd != nil && currentCmd.Process.Pid == pid {
			log.Printf("Process %d finished unexpectedly. Error: %v", pid, err)
			currentCmd = nil
		}
	}()
}

// stopProcess terminates the currently running child process.
func stopProcess() {
	cmdMutex.Lock()
	defer cmdMutex.Unlock()

	if currentCmd == nil || currentCmd.Process == nil {
		return
	}

	pid := currentCmd.Process.Pid
	log.Printf("Stopping process with PID: %d", pid)

	if runtime.GOOS == "windows" {
		killCmd := exec.Command("TASKKILL", "/T", "/F", "/PID", strconv.Itoa(pid))
		if err := killCmd.Run(); err != nil {
			log.Printf("Failed to kill process on Windows: %v", err)
		}
	} else {
		if err := syscall.Kill(-pid, syscall.SIGKILL); err != nil {
			if !errors.Is(err, syscall.ESRCH) { // ESRCH: No such process
				log.Printf("Failed to kill process group: %v", err)
			}
		}
	}

	currentCmd = nil
	log.Printf("Process %d stopped.", pid)
}

// setupWatcher walks the current directory and adds all non-ignored
// subdirectories to the fsnotify watcher.
func setupWatcher(watcher *fsnotify.Watcher) error {
	log.Println("Scanning project to watch files...")
	err := filepath.WalkDir(".", func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() {
			if isIgnored(path) {
				return filepath.SkipDir
			}
			if err := watcher.Add(path); err != nil {
				log.Printf("Failed to watch directory %s: %v", path, err)
			}
		}
		return nil
	})

	if err != nil {
		return fmt.Errorf("error walking directory tree: %w", err)
	}

	log.Println("File watching initialized.")
	return nil
}

// loadIgnorePatterns reads patterns from `_ignore_watch.txt`.
func loadIgnorePatterns() {
	ignorePatterns = []string{
		".git/", "tmp/", "bin/", "vendor/",
		ignoreFileName, selfExeName, toolName,
	}

	file, err := os.Open(ignoreFileName)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("Could not open '%s': %v", ignoreFileName, err)
		}
		return
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" && !strings.HasPrefix(line, "#") {
			ignorePatterns = append(ignorePatterns, line)
		}
	}

	if err := scanner.Err(); err != nil {
		log.Printf("Error reading '%s': %v", ignoreFileName, err)
	}
}

// isIgnored checks if a given file path matches any of the ignore patterns.
func isIgnored(path string) bool {
	path = filepath.ToSlash(path)
	baseName := filepath.Base(path)

	for _, pattern := range ignorePatterns {
		if strings.HasSuffix(pattern, "/") {
			dirPattern := pattern[:len(pattern)-1]
			if path == dirPattern || strings.HasPrefix(path, dirPattern+"/") {
				return true
			}
			continue
		}
		if matched, _ := filepath.Match(pattern, path); matched {
			return true
		}
		if matched, _ := filepath.Match(pattern, baseName); matched {
			return true
		}
	}
	return false
}
