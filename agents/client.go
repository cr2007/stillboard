package agents

import (
	"bufio"
	"context"
	"encoding/json"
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
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
	}
	conn, err := dial(ctx, path)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		conn.SetDeadline(dl)
	}
	req := `{"id":1,"verb":"list-agents","params":{"all_sessions":true}}` + "\n"
	if _, err := conn.Write([]byte(req)); err != nil {
		return nil, fmt.Errorf("tuios request: %w", err)
	}
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		return nil, fmt.Errorf("tuios reply: %w", err)
	}
	var rep struct {
		Result struct {
			Agents []Agent `json:"agents"`
		} `json:"result"`
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(line, &rep); err != nil {
		return nil, fmt.Errorf("tuios reply: %w", err)
	}
	if rep.Error != nil {
		return nil, fmt.Errorf("tuios %s: %s", rep.Error.Code, rep.Error.Message)
	}
	return rep.Result.Agents, nil
}

// dial connects to the tuios socket. It gives up after 5 s when ctx has no deadline.
func dial(ctx context.Context, path string) (net.Conn, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", path)
	if err != nil {
		return nil, fmt.Errorf("tuios is not running at %s: %w", path, err)
	}
	return conn, nil
}
