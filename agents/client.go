package agents

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"
)

// runUserRoot holds the systemd runtime folders; a test moves it.
var runUserRoot = "/run/user"

// SocketPath gives the path of the tuios control socket with the rule of tuios v0.13.3, or "" when there is none.
func SocketPath() string {
	if p := os.Getenv("TUIOS_SOCKET"); p != "" {
		return p
	}
	return socketPath(runtime.GOOS, os.Getenv)
}

// socketPath is [SocketPath] without TUIOS_SOCKET, for the OS goos and the environment getenv.
func socketPath(goos string, getenv func(string) string) string {
	// Step 1: the tuios folder of the OS.
	var dir string
	switch {
	case goos == "windows":
		dir = getenv("LOCALAPPDATA")
		if dir == "" {
			if p := getenv("USERPROFILE"); p != "" {
				dir = filepath.Join(p, "AppData", "Local")
			}
		}
		if dir == "" {
			return ""
		}
		dir = filepath.Join(dir, "tuios")
	case getenv("XDG_RUNTIME_DIR") != "":
		dir = filepath.Join(getenv("XDG_RUNTIME_DIR"), "tuios")
	default:
		uid := strconv.Itoa(os.Getuid())
		dir = filepath.Join("/tmp", "tuios-"+uid)
		run := filepath.Join(runUserRoot, uid)
		// tuios uses /run/user only when it is this user's private folder, so another account cannot plant it.
		if _, err := os.Lstat(run); goos != "darwin" && err == nil && privateDir(run) == nil {
			dir = filepath.Join(run, "tuios")
		}
	}
	// Step 2: the folder of a named server.
	if name := getenv("TUIOS_SERVER"); name != "" {
		if !validServer(name) {
			return ""
		}
		dir = filepath.Join(dir, "servers", name)
	}
	return filepath.Join(dir, "tuios.sock")
}

// validServer is the name rule of tuios: 1 to 14 letters, digits, '-' or '_', so the name cannot leave its folder.
func validServer(s string) bool {
	if len(s) > 14 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// List asks the tuios daemon at path for the agents of all sessions.
func List(ctx context.Context, path string) ([]Agent, error) {
	var res struct {
		Agents json.RawMessage `json:"agents"`
	}
	if err := call(ctx, path, "list-agents", map[string]bool{"all_sessions": true}, &res); err != nil {
		return nil, err
	}
	if res.Agents == nil { // a wrong or newer peer: not "no agents"
		return nil, errors.New("agents: the list reply has no agents field")
	}
	var l []Agent
	err := json.Unmarshal(res.Agents, &l)
	return l, err
}

// Focus asks the tuios daemon at path to move the focus to the pane of a. tuios switches to its workspace.
func Focus(ctx context.Context, path string, a Agent) error {
	return call(ctx, path, "focus-window", struct {
		Session string `json:"session,omitempty"` // "": the session that tuios used last
		Window  string `json:"window"`
	}{a.Session, a.Window}, nil)
}

// call sends one request to the tuios daemon at path and reads its result into res (nil: no result).
// It gives up after [callWait] when ctx has no deadline.
func call(ctx context.Context, path, verb string, params, res any) error {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, callWait)
		defer cancel()
	}
	// Step 1: connect and send the request.
	conn, err := dial(ctx, path)
	if err != nil {
		return err
	}
	defer conn.Close()
	dl, _ := ctx.Deadline()
	conn.SetDeadline(dl)
	if err := writeRequest(conn, verb, params); err != nil {
		return err
	}
	// Step 2: read the reply and decode its result or error.
	return readReply(bufio.NewReader(conn), res)
}

// writeRequest sends one request line with verb and params.
func writeRequest(conn net.Conn, verb string, params any) error {
	req, err := json.Marshal(map[string]any{"id": 1, "verb": verb, "params": params})
	if err != nil {
		return err
	}
	if _, err := conn.Write(append(req, '\n')); err != nil {
		return fmt.Errorf("tuios request: %w", err)
	}
	return nil
}

// readReply reads one reply line and decodes its result into res (nil: no result). A tuios error is an [*rpcError].
func readReply(r *bufio.Reader, res any) error {
	line, err := readLine(r)
	if err != nil {
		return fmt.Errorf("tuios reply: %w", err)
	}
	var rep struct {
		Result json.RawMessage `json:"result"`
		Error  *rpcError       `json:"error"`
	}
	if err := json.Unmarshal(line, &rep); err != nil {
		return fmt.Errorf("tuios reply: %w", err)
	}
	if rep.Error != nil {
		return rep.Error
	}
	if res == nil {
		return nil
	}
	if err := json.Unmarshal(rep.Result, res); err != nil {
		return fmt.Errorf("tuios reply: %w", err)
	}
	return nil
}

// rpcError is the error of a tuios reply.
type rpcError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Error gives the code and the message of e.
func (e *rpcError) Error() string { return "tuios " + e.Code + ": " + e.Message }

// callWait is how long a call or a subscribe waits for its reply. A test shortens it.
var callWait = 5 * time.Second

// maxLine caps one reply or event line of tuios. A list of a few hundred agents is far below it.
const maxLine = 4 << 20

// readLine reads one line of at most maxLine bytes, so a wrong peer cannot fill the memory.
func readLine(r *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		chunk, err := r.ReadSlice('\n')
		line = append(line, chunk...)
		if len(line) > maxLine {
			return nil, errors.New("line over 4 MiB")
		}
		if err != bufio.ErrBufferFull {
			return line, err
		}
	}
}

// dial connects to the tuios socket. It gives up after 5 s when ctx has no deadline.
func dial(ctx context.Context, path string) (net.Conn, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, callWait)
		defer cancel()
	}
	if path == "" {
		return nil, errors.New("no tuios socket path: set TUIOS_SOCKET, LOCALAPPDATA or USERPROFILE, or fix TUIOS_SERVER")
	}
	// notRunning is the error for a socket or a socket folder that is not there.
	notRunning := func(err error) error { return fmt.Errorf("tuios is not running at %s: %w", path, err) }
	if err := privateDir(filepath.Dir(path)); errors.Is(err, os.ErrNotExist) {
		return nil, notRunning(err)
	} else if err != nil {
		return nil, fmt.Errorf("tuios socket folder %s: %w", filepath.Dir(path), err)
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", path)
	if err != nil {
		return nil, notRunning(err)
	}
	return conn, nil
}
