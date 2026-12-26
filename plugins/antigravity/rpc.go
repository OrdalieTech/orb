package antigravity

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"sync"
	"sync/atomic"
)

// maxRPCFrameBytes bounds one message: an edit's update holds its file twice. A longer one is
// skipped, so a huge file loses its diff and never the turn.
const maxRPCFrameBytes = 64 << 20

// RPCError represents a structured JSON-RPC 2.0 error returned by `agy acp`.
type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *RPCError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("acp error %d: %s", e.Code, e.Message)
}

// IsAuthRequired reports ACP's canonical `-32000 Authentication required` error.
func IsAuthRequired(err error) bool {
	var re *RPCError
	return errors.As(err, &re) && re.Code == -32000
}

type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

type rpcResult struct {
	raw json.RawMessage
	err error
}

// rpcClient speaks newline-delimited JSON-RPC 2.0 bidirectionally over stdio.
type rpcClient struct {
	out      chan []byte // a peer that stops reading holds up the writer, never a turn or its cancel
	nextID   atomic.Int64
	mu       sync.Mutex
	pending  map[string]chan rpcResult
	onNotify func(method string, params json.RawMessage)
	onReq    func(method string, params json.RawMessage) (any, error)
	closed   chan struct{}
	closeErr error
	once     sync.Once
}

func newRPCClient(
	r io.Reader,
	w io.Writer,
	onNotify func(method string, params json.RawMessage),
	onReq func(method string, params json.RawMessage) (any, error),
) *rpcClient {
	c := &rpcClient{
		out:      make(chan []byte, 64),
		pending:  make(map[string]chan rpcResult),
		onNotify: onNotify,
		onReq:    onReq,
		closed:   make(chan struct{}),
	}
	go c.readLoop(r)
	go c.writeLoop(w)
	return c
}

func (c *rpcClient) writeLoop(w io.Writer) {
	for {
		select {
		case frame := <-c.out:
			if _, err := w.Write(frame); err != nil {
				c.fail(err)
				return
			}
		case <-c.closed:
			return
		}
	}
}

func (c *rpcClient) readLoop(r io.Reader) {
	br := bufio.NewReaderSize(r, 64<<10)
	for {
		line, err := readFrame(br, maxRPCFrameBytes)
		if err != nil {
			c.fail(err)
			return
		}
		var msg rpcMessage
		if json.Unmarshal(line, &msg) != nil {
			continue
		}
		hasID := len(msg.ID) > 0 && string(msg.ID) != "null"
		switch {
		case msg.Method != "" && hasID:
			// Bidirectional server->client request (e.g. session/request_permission).
			go c.handleServerRequest(msg.ID, msg.Method, msg.Params)
		case msg.Method != "":
			if c.onNotify != nil {
				c.onNotify(msg.Method, msg.Params)
			}
		case hasID:
			key := string(msg.ID)
			c.mu.Lock()
			ch := c.pending[key]
			delete(c.pending, key)
			c.mu.Unlock()
			if ch != nil {
				if msg.Error != nil {
					ch <- rpcResult{err: msg.Error}
				} else {
					ch <- rpcResult{raw: msg.Result}
				}
			}
		}
	}
}

func (c *rpcClient) handleServerRequest(id json.RawMessage, method string, params json.RawMessage) {
	var res any
	var err error
	if c.onReq != nil {
		res, err = c.onReq(method, params)
	} else {
		err = &RPCError{Code: -32601, Message: "method not handled: " + method}
	}
	reply := map[string]any{"jsonrpc": "2.0", "id": id}
	if err != nil {
		var re *RPCError
		if errors.As(err, &re) {
			reply["error"] = re
		} else {
			reply["error"] = &RPCError{Code: -32603, Message: err.Error()}
		}
	} else {
		if res == nil {
			res = map[string]any{}
		}
		reply["result"] = res
	}
	_ = c.writeJSON(reply)
}

// Start sends a request and returns where its answer arrives, once.
func (c *rpcClient) Start(method string, params any) (key string, answer <-chan rpcResult, err error) {
	id := c.nextID.Add(1)
	key = strconv.FormatInt(id, 10)
	ch := make(chan rpcResult, 1)
	c.mu.Lock()
	select {
	case <-c.closed:
		c.mu.Unlock()
		return key, nil, c.closeErr
	default:
		c.pending[key] = ch
	}
	c.mu.Unlock()
	if err := c.writeJSON(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		c.forget(key)
		return key, nil, err
	}
	return key, ch, nil
}

func (c *rpcClient) forget(key string) {
	c.mu.Lock()
	delete(c.pending, key)
	c.mu.Unlock()
}

func (c *rpcClient) Call(ctx context.Context, method string, params any, out any) error {
	key, answer, err := c.Start(method, params)
	if err != nil {
		return err
	}
	select {
	case result := <-answer:
		if result.err != nil || out == nil || len(result.raw) == 0 {
			return result.err
		}
		return json.Unmarshal(result.raw, out)
	case <-ctx.Done():
		c.forget(key)
		return ctx.Err()
	}
}

func (c *rpcClient) Notify(method string, params any) error {
	msg := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		msg["params"] = params
	}
	return c.writeJSON(msg)
}

func (c *rpcClient) writeJSON(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	select {
	case c.out <- append(b, '\n'):
		return nil
	case <-c.closed:
		return c.closeErr
	}
}

func (c *rpcClient) fail(err error) {
	c.once.Do(func() {
		if err == nil {
			err = io.EOF
		}
		c.mu.Lock()
		c.closeErr = err
		for k, ch := range c.pending {
			ch <- rpcResult{err: err}
			delete(c.pending, k)
		}
		close(c.closed)
		c.mu.Unlock()
	})
}

func (c *rpcClient) Done() <-chan struct{} { return c.closed }

// readFrame returns the next line, or nothing for one longer than limit.
func readFrame(br *bufio.Reader, limit int) ([]byte, error) {
	var frame []byte
	for skipped := false; ; {
		chunk, more, err := br.ReadLine()
		if err != nil {
			return nil, err
		}
		if skipped = skipped || len(frame)+len(chunk) > limit; skipped {
			frame = nil
		} else {
			frame = append(frame, chunk...)
		}
		if !more {
			return frame, nil
		}
	}
}
