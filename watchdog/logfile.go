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

// logLimit is the largest size of a log file.
const logLimit = 1 << 20

// OpenLog opens a log file of the app or the watchdog to append: mode 0600. A file over logLimit starts again, at
// the open and at each later write.
func OpenLog(path string) (io.WriteCloser, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	// Truncate before the open: on Windows an O_APPEND handle has no write access, so f.Truncate fails there.
	if st, err := os.Stat(path); err == nil && st.Size() > logLimit {
		_ = os.Truncate(path, 0)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	return logWriter{f}, nil
}

// logWriter is the open log file. It does not embed the file: WriteString would pass by the size check.
type logWriter struct{ f *os.File }

// Write appends p. It asks the file for its size, because the app and the watchdog write to the same log.
func (w logWriter) Write(p []byte) (int, error) {
	if st, err := w.f.Stat(); err == nil && st.Size()+int64(len(p)) > logLimit {
		_ = os.Truncate(w.f.Name(), 0) // not w.f.Truncate: see OpenLog
	}
	return w.f.Write(p)
}

// Close closes the file.
func (w logWriter) Close() error { return w.f.Close() }
