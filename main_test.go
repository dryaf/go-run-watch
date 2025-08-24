// ==== File: main_test.go ====
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// setupTestProject creates a temporary directory with a realistic, nested Go project structure.
func setupTestProject(t *testing.T) string {
	t.Helper()
	tempDir := t.TempDir()
	projectRoot := filepath.Join(tempDir, "test_files")
	handlersDir := filepath.Join(projectRoot, "handlers")
	require.NoError(t, os.MkdirAll(handlersDir, 0755))

	handlerContent := `package handlers; func Hello() {}`
	require.NoError(t, os.WriteFile(filepath.Join(handlersDir, "test_handler.go"), []byte(handlerContent), 0644))

	mainGoContent := `package main
import ("os"; "strconv"; "time"; _ "test_app/handlers")
func main() {
	pidFile := "pid.txt"
	if len(os.Args) > 1 { // Allow pid file to be specified for testing custom commands
		pidFile = os.Args[1]
	}
	pid := os.Getpid()
	_ = os.WriteFile(pidFile, []byte(strconv.Itoa(pid)), 0644)
	for { time.Sleep(1 * time.Second) }
}`
	require.NoError(t, os.WriteFile(filepath.Join(projectRoot, "main.go"), []byte(mainGoContent), 0644))

	modContent := "module test_app\ngo 1.18\n"
	require.NoError(t, os.WriteFile(filepath.Join(projectRoot, "go.mod"), []byte(modContent), 0644))

	ignoreFileContent := `*.log; ignored_dir/; pid.txt; custom_pid.txt`
	require.NoError(t, os.WriteFile(filepath.Join(projectRoot, ignoreFileName), []byte(strings.ReplaceAll(ignoreFileContent, ";", "\n")), 0644))

	require.NoError(t, os.Mkdir(filepath.Join(projectRoot, "ignored_dir"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(projectRoot, "ignored_dir", "test.txt"), []byte("ignore me"), 0644))

	return projectRoot
}

// withTempDir is a test helper to safely run a test in a temporary directory.
func withTempDir(t *testing.T, testFunc func()) {
	t.Helper()
	originalWd, err := os.Getwd()
	require.NoError(t, err)
	tempDir := t.TempDir()
	require.NoError(t, os.Chdir(tempDir))
	t.Cleanup(func() {
		require.NoError(t, os.Chdir(originalWd))
	})
	testFunc()
}

func resetGlobals() {
	cmdMutex.Lock()
	currentCmd = nil
	cmdMutex.Unlock()
	ignorePatterns = nil
	selfExeName = "go-run-watch"
	commandToRun = defaultCommand
}

func TestParseCommand(t *testing.T) {
	assert.Equal(t, defaultCommand, parseCommand([]string{"go-run-watch"}))
	customCommand := "go test ./..."
	assert.Equal(t, customCommand, parseCommand([]string{"go-run-watch", customCommand}))
}

func TestLoadIgnorePatterns_ReadError(t *testing.T) {
	withTempDir(t, func() {
		resetGlobals()
		require.NoError(t, os.Mkdir(ignoreFileName, 0755)) // Create a dir to cause read error
		assert.NotPanics(t, func() { loadIgnorePatterns() })
	})
}

func TestStartProcess_Failure(t *testing.T) {
	withTempDir(t, func() {
		resetGlobals()
		startProcess("this-command-does-not-exist-12345")
		assert.Eventually(t, func() bool {
			cmdMutex.Lock()
			defer cmdMutex.Unlock()
			return currentCmd == nil
		}, 2*time.Second, 50*time.Millisecond, "currentCmd should be nil after a failed start")
	})
}

func TestStopProcess_Idempotency(t *testing.T) {
	resetGlobals()
	cmd := exec.Command("go", "version")
	require.NoError(t, cmd.Start())
	currentCmd = cmd
	stopProcess()
	assert.NotPanics(t, func() { stopProcess() })
}

func TestSetupWatcher_WalkDirError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Skipping permission-based test on Windows")
	}
	withTempDir(t, func() {
		resetGlobals()
		unreadableDir := "unreadable"
		require.NoError(t, os.Mkdir(unreadableDir, 0000)) // No permissions
		defer os.Chmod(unreadableDir, 0755)

		watcher, _ := fsnotify.NewWatcher()
		defer watcher.Close()
		assert.Error(t, setupWatcher(watcher))
	})
}

func TestProcessExitsUnexpectedly(t *testing.T) {
	withTempDir(t, func() {
		resetGlobals()
		quickExitGo := `package main; func main() {}`
		require.NoError(t, os.WriteFile("main.go", []byte(quickExitGo), 0644))
		require.NoError(t, os.WriteFile("go.mod", []byte("module quick_exit\ngo 1.18"), 0644))

		startProcess("go run .")

		assert.Eventually(t, func() bool {
			cmdMutex.Lock()
			defer cmdMutex.Unlock()
			return currentCmd == nil
		}, 2*time.Second, 50*time.Millisecond)
	})
}

func checkProcessExists(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	if runtime.GOOS != "windows" {
		return p.Signal(syscall.Signal(0)) == nil
	}
	ps, err := exec.Command("tasklist", "/FI", fmt.Sprintf("PID eq %d", pid)).Output()
	return err == nil && strings.Contains(string(ps), strconv.Itoa(pid))
}

func readPID(pidFile string) int {
	content, err := os.ReadFile(pidFile)
	if err != nil {
		return 0
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(content)))
	return pid
}

func TestIntegration_FullLifecycle(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	resetGlobals()
	projectDir := setupTestProject(t)
	originalWd, _ := os.Getwd()
	require.NoError(t, os.Chdir(projectDir))
	t.Cleanup(func() { stopProcess(); os.Chdir(originalWd) })

	// --- 1. Test with Custom Command ---
	customPidFile := "custom_pid.txt"
	customCommand := fmt.Sprintf("go run . %s", customPidFile)
	var finalErr error
	runDone := make(chan struct{})
	go func() {
		finalErr = run([]string{"go-run-watch", customCommand})
		close(runDone)
	}()

	var customPID int
	require.Eventually(t, func() bool {
		customPID = readPID(customPidFile)
		return customPID > 0 && checkProcessExists(customPID)
	}, 10*time.Second, 100*time.Millisecond, "Custom command process did not start")

	// --- 2. Trigger Restart ---
	require.NoError(t, os.Chtimes(filepath.Join("handlers", "test_handler.go"), time.Now(), time.Now()))

	var restartedPID int
	require.Eventually(t, func() bool {
		restartedPID = readPID(customPidFile)
		return restartedPID > 0 && restartedPID != customPID && checkProcessExists(restartedPID)
	}, 10*time.Second, 100*time.Millisecond, "Process did not restart")
	require.False(t, checkProcessExists(customPID), "Old process should be stopped")

	// --- 3. Trigger Ignored File ---
	require.NoError(t, os.WriteFile("ignored_dir/another.log", []byte("log data"), 0644))
	time.Sleep(debounceDuration + 500*time.Millisecond) // Wait for debounce period to pass
	assert.Equal(t, restartedPID, readPID(customPidFile), "PID should not change after modifying an ignored file")

	// --- 4. Graceful Shutdown ---
	p, _ := os.FindProcess(os.Getpid())
	require.NoError(t, p.Signal(syscall.SIGINT))
	select {
	case <-runDone:
		// all good
	case <-time.After(5 * time.Second):
		t.Fatal("run() did not exit gracefully after SIGINT")
	}
	assert.NoError(t, finalErr, "run() should exit gracefully on SIGINT")
	assert.Eventually(t, func() bool {
		return !checkProcessExists(restartedPID)
	}, 2*time.Second, 50*time.Millisecond, "Child process should be stopped on SIGINT")
}
