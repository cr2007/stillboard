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

const subscribeTypes = `["agent-state","window-closed","agent-seen","window-focused"]`

// Watch subscribes at path to the event types agent-state, window-closed, agent-seen and
// window-focused, which can change the board. It calls fn once
// when the stream is live, once for each event and once for each gap marker. It returns
// when the stream ends (error) or ctx ends (nil error). The Cursor it returns resumes the
// next call; a refused resume returns Cursor{}.
func Watch(ctx context.Context, path string, from Cursor, fn func()) (Cursor, error) {
	// end maps a read or write error to nil when ctx ended.
	end := func(cur Cursor, err error) (Cursor, error) {
		if ctx.Err() != nil {
			return cur, nil
		}
		return cur, err
	}
	conn, err := dial(ctx, path)
	if err != nil {
		return end(from, err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	req := `{"id":1,"verb":"subscribe","params":{"types":` + subscribeTypes
	if from != (Cursor{}) {
		b, _ := json.Marshal(from.BootID)
		req += fmt.Sprintf(`,"after_seq":%d,"boot_id":%s`, from.Seq, b)
	}
	req += "}}\n"
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write([]byte(req)); err != nil {
		return end(from, fmt.Errorf("tuios request: %w", err))
	}
	r := bufio.NewReader(conn)
	line, err := r.ReadBytes('\n')
	if err != nil {
		return end(from, fmt.Errorf("tuios reply: %w", err))
	}
	var rep struct {
		Result struct {
			Seq    uint64 `json:"seq"`
			BootID string `json:"boot_id"`
		} `json:"result"`
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(line, &rep); err != nil {
		return from, fmt.Errorf("tuios reply: %w", err)
	}
	if rep.Error != nil {
		return Cursor{}, fmt.Errorf("tuios %s: %s", rep.Error.Code, rep.Error.Message)
	}
	cur := Cursor{rep.Result.Seq, rep.Result.BootID}
	conn.SetDeadline(time.Time{})
	fn()
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return end(cur, fmt.Errorf("tuios stream: %w", err))
		}
		var ev struct {
			Seq uint64 `json:"seq"`
		}
		if json.Unmarshal(line, &ev) == nil && ev.Seq > cur.Seq {
			cur.Seq = ev.Seq
		}
		fn()
	}
}

// Triggers runs Watch until ctx ends and tries again every retry after it returns.
// It sends on the channel for each fn call and for each failed try. The channel has room
// for one value; a send never blocks, so triggers join.
func Triggers(ctx context.Context, path string) <-chan struct{} {
	ch := make(chan struct{}, 1)
	send := func() {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	go func() {
		var cur Cursor
		for {
			cur, _ = Watch(ctx, path, cur, send)
			if ctx.Err() != nil {
				return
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
