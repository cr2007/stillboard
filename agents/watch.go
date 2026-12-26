package agents

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// Cursor is where a subscribe resumes: the last seq and the boot id it came with.
type Cursor struct {
	Seq    uint64
	BootID string
}

// retry is the wait before Triggers tries again.
var retry = 10 * time.Second

// subscribeTypes are the event types that can change the board.
const subscribeTypes = `["agent-state","window-closed","agent-seen","window-focused","window-retitled","agent-activity"]`

// Watch subscribes at path to the tuios events that can change the board and calls fn when the stream is live and
// for each such event or gap marker. It returns at the end of the stream (an error) or of ctx (nil), with the
// [Cursor] that resumes the next call; a refused resume gives Cursor{}.
func Watch(ctx context.Context, path string, from Cursor, fn func()) (Cursor, error) {
	// end maps a read or write error to nil when ctx ended.
	end := func(cur Cursor, err error) (Cursor, error) {
		if ctx.Err() != nil {
			return cur, nil
		}
		return cur, err
	}
	// Step 1: connect. A ctx end closes the connection, so a blocked read returns.
	conn, err := dial(ctx, path)
	if err != nil {
		return end(from, err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	// Step 2: subscribe, from the cursor when there is one.
	req := `{"id":1,"verb":"subscribe","params":{"types":` + subscribeTypes
	if from != (Cursor{}) {
		b, _ := json.Marshal(from.BootID)
		req += fmt.Sprintf(`,"after_seq":%d,"boot_id":%s`, from.Seq, b)
	}
	req += "}}\n"
	conn.SetDeadline(time.Now().Add(callWait))
	if _, err := conn.Write([]byte(req)); err != nil {
		return end(from, fmt.Errorf("tuios request: %w", err))
	}
	// Step 3: read the reply. A refused resume starts again from no cursor.
	r := bufio.NewReader(conn)
	line, err := readLine(r)
	if err != nil {
		return end(from, fmt.Errorf("tuios reply: %w", err))
	}
	var rep struct {
		Result struct {
			Seq    uint64 `json:"seq"`
			BootID string `json:"boot_id"`
		} `json:"result"`
		Error *rpcError `json:"error"`
	}
	if err := json.Unmarshal(line, &rep); err != nil {
		return from, fmt.Errorf("tuios reply: %w", err)
	}
	if rep.Error != nil {
		return Cursor{}, rep.Error
	}
	// Step 4: read the events until the stream ends. Each event moves the cursor.
	cur := Cursor{rep.Result.Seq, rep.Result.BootID}
	conn.SetDeadline(time.Time{})
	fn()
	for {
		line, err := readLine(r)
		if err != nil {
			return end(cur, fmt.Errorf("tuios stream: %w", err))
		}
		var ev struct {
			Seq   uint64 `json:"seq"`
			Type  string `json:"type"`
			Entry struct {
				Kind string `json:"kind"`
			} `json:"entry"`
		}
		if json.Unmarshal(line, &ev) == nil && ev.Seq > cur.Seq {
			cur.Seq = ev.Seq
		}
		if ev.Type == "agent-activity" && ev.Entry.Kind != "subagent_start" && ev.Entry.Kind != "subagent_stop" {
			continue // only a subagent start or stop changes the board; prompts, tool calls and turn ends do not
		}
		fn()
	}
}

// Triggers runs Watch until ctx ends and tries again every retry after it returns.
// It sends on the channel for each fn call and for each failed try. The channel has room
// for one value; a send never blocks, so triggers join. logf gets each new error of Watch, masked.
func Triggers(ctx context.Context, path string, logf func(string, ...any)) <-chan struct{} {
	ch := make(chan struct{}, 1)
	send := func() {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	go func() {
		var cur Cursor
		var last string // the text of the last logged error
		for {
			var err error
			cur, err = Watch(ctx, path, cur, send)
			if ctx.Err() != nil {
				return
			}
			if err != nil && err.Error() != last {
				last = err.Error()
				logf("tuios subscribe: %s", Mask(last))
			}
			send()
			select {
			case <-ctx.Done():
				return
			case <-time.After(retry):
			}
		}
	}()
	return ch
}
