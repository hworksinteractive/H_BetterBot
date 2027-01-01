package main

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
)

// keptLogs is how many starts' logs stay: hbetterbot.log is this start, hbetterbot.1.log the one before, and so on.
const keptLogs = 5

// openLog logs to a fresh hbetterbot.log in dir. Without a dir, or when the file can't be made, to stderr. Never both:
// on the robot the boot hook keeps stderr for what the log can't hold (a crash).
func openLog(dir string) *slog.Logger {
	out := os.Stderr
	var problem error
	if dir != "" {
		var file *os.File
		if file, problem = nextLog(dir); problem == nil {
			out = file
		}
	}
	log := slog.New(slog.NewTextHandler(out, nil))
	if problem != nil {
		log.Warn("no log file, so this start logs to stderr", "error", problem)
	}
	return log
}

// nextLog moves the earlier starts' logs up one, dropping the oldest, and makes the log of this start.
func nextLog(dir string) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	_ = os.Remove(logFile(dir, keptLogs-1))
	for i := keptLogs - 2; i >= 0; i-- {
		_ = os.Rename(logFile(dir, i), logFile(dir, i+1))
	}
	return os.Create(logFile(dir, 0))
}

// logFile is the log of the start age starts ago.
func logFile(dir string, age int) string {
	if age == 0 {
		return filepath.Join(dir, "hbetterbot.log")
	}
	return filepath.Join(dir, fmt.Sprintf("hbetterbot.%d.log", age))
}
