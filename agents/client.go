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
	"strconv"
	"time"
)

// SocketPath gives the path of the tuios control socket.
func SocketPath() string {
	if p := os.Getenv("TUIOS_SOCKET"); p != "" {
		return p
	}
	if d := os.Getenv("XDG_RUNTIME_DIR"); d != "" {
		return filepath.Join(d, "tuios", "tuios.sock")
	}
	uid := strconv.Itoa(os.Getuid())
	if _, err := os.Stat("/run/user/" + uid); err == nil {
		return "/run/user/" + uid + "/tuios/tuios.sock"
	}
	return "/tmp/tuios-" + uid + "/tuios.sock"
}

// List asks the tuios daemon at path for the agents of all sessions.
func List(ctx context.Context, path string) ([]Agent, error) {
	var res struct {
		Agents []Agent `json:"agents"`
	}
	err := call(ctx, path, "list-agents", map[string]bool{"all_sessions": true}, &res)
	return res.Agents, err
}

// Focus asks the tuios daemon at path to move the focus to the pane of a. tuios switches to its workspace.
func Focus(ctx context.Context, path string, a Agent) error {
	return call(ctx, path, "focus-window", struct {
		Session string `json:"session,omitempty"` // "": the session that tuios used last
		Window  string `json:"window"`
	}{a.Session, a.Window}, nil)
}

// call sends one request to the tuios daemon at path and reads its result into res (nil: no result).
// It gives up after 5 s when ctx has no deadline.
func call(ctx context.Context, path, verb string, params, res any) error {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
	}
	conn, err := dial(ctx, path)
	if err != nil {
		return err
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		conn.SetDeadline(dl)
	}
	req, err := json.Marshal(map[string]any{"id": 1, "verb": verb, "params": params})
	if err != nil {
		return err
	}
	if _, err := conn.Write(append(req, '\n')); err != nil {
		return fmt.Errorf("tuios request: %w", err)
	}
	line, err := readLine(bufio.NewReader(conn))
	if err != nil {
		return fmt.Errorf("tuios reply: %w", err)
	}
	var rep struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(line, &rep); err != nil {
		return fmt.Errorf("tuios reply: %w", err)
	}
	if rep.Error != nil {
		return fmt.Errorf("tuios %s: %s", rep.Error.Code, rep.Error.Message)
	}
	if res == nil {
		return nil
	}
	if err := json.Unmarshal(rep.Result, res); err != nil {
		return fmt.Errorf("tuios reply: %w", err)
	}
	return nil
}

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
		ctx, cancel = context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
	}
	if err := privateDir(filepath.Dir(path)); err != nil {
		return nil, fmt.Errorf("tuios socket folder %s: %w", filepath.Dir(path), err)
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", path)
	if err != nil {
		return nil, fmt.Errorf("tuios is not running at %s: %w", path, err)
	}
	return conn, nil
}
