package watchdog

import (
	"flag"
	"io"
	"os"
	"path/filepath"
)

// childArgs are the arguments of the child. logPath "" means the child logs to stderr only.
func childArgs(logPath string) []string {
	if logPath == "" {
		return []string{"watchdog"}
	}
	return []string{"watchdog", "-log", logPath}
}

// parseArgs reads the arguments after "watchdog" and gives the log file path, or "".
func parseArgs(args []string) (string, error) {
	fs := flag.NewFlagSet("watchdog", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	p := fs.String("log", "", "log file")
	err := fs.Parse(args)
	return *p, err
}

// OpenLog opens a log file of the app or the watchdog to append: mode 0600, and a file over 1 MB starts again.
func OpenLog(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	// Truncate before the open: on Windows an O_APPEND handle has no write access, so f.Truncate fails there.
	if st, err := os.Stat(path); err == nil && st.Size() > 1<<20 {
		_ = os.Truncate(path, 0)
	}
	return os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
}
