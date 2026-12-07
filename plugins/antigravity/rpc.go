package antigravity

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
)

const maxRPCFrameBytes = 16 << 20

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
	w        io.Writer
	wmu      sync.Mutex
	nextID   atomic.Int64
	mu       sync.Mutex
	pending  map[string]chan rpcResult
	onNotify func(method string, params json.RawMessage)
	onReq    func(ctx context.Context, method string, params json.RawMessage) (any, error)
	closed   chan struct{}
	closeErr error
	once     sync.Once
}

func newRPCClient(
	ctx context.Context,
	r io.Reader,
	w io.Writer,
	onNotify func(method string, params json.RawMessage),
	onReq func(ctx context.Context, method string, params json.RawMessage) (any, error),
) *rpcClient {
	c := &rpcClient{
		w:        w,
		pending:  make(map[string]chan rpcResult),
		onNotify: onNotify,
		onReq:    onReq,
		closed:   make(chan struct{}),
	}
	go c.readLoop(ctx, r)
	return c
}

func (c *rpcClient) readLoop(ctx context.Context, r io.Reader) {
	br := bufio.NewReaderSize(r, 64<<10)
	for {
		line, err := readBoundedLine(br, maxRPCFrameBytes)
		if err != nil {
			c.fail(err)
			return
		}
		if len(line) == 0 {
			continue
		}
		var msg rpcMessage
		if json.Unmarshal(line, &msg) != nil {
			continue
		}
		hasID := len(msg.ID) > 0 && string(msg.ID) != "null"
		switch {
		case msg.Method != "" && hasID:
			// Bidirectional server->client request (e.g. session/request_permission).
			go c.handleServerRequest(ctx, msg.ID, msg.Method, msg.Params)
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

func (c *rpcClient) handleServerRequest(ctx context.Context, id json.RawMessage, method string, params json.RawMessage) {
	var res any
	var err error
	if c.onReq != nil {
		res, err = c.onReq(ctx, method, params)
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

func (c *rpcClient) Call(ctx context.Context, method string, params any, out any) error {
	id := c.nextID.Add(1)
	key := fmt.Sprintf("%d", id)
	ch := make(chan rpcResult, 1)

	c.mu.Lock()
	select {
	case <-c.closed:
		err := c.closeErr
		c.mu.Unlock()
		return err
	default:
		c.pending[key] = ch
	}
	c.mu.Unlock()

	req := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		req["params"] = params
	}
	if err := c.writeJSON(req); err != nil {
		c.mu.Lock()
		delete(c.pending, key)
		c.mu.Unlock()
		return err
	}

	select {
	case res := <-ch:
		if res.err != nil {
			return res.err
		}
		if out != nil && len(res.raw) > 0 {
			return json.Unmarshal(res.raw, out)
		}
		return nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, key)
		c.mu.Unlock()
		return ctx.Err()
	case <-c.closed:
		c.mu.Lock()
		err := c.closeErr
		c.mu.Unlock()
		if err == nil {
			err = io.EOF
		}
		return err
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
	b = append(b, '\n')
	c.wmu.Lock()
	defer c.wmu.Unlock()
	_, err = c.w.Write(b)
	return err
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

func readBoundedLine(br *bufio.Reader, limit int) ([]byte, error) {
	var buf []byte
	for {
		chunk, isPrefix, err := br.ReadLine()
		if err != nil {
			if len(buf) > 0 && errors.Is(err, io.EOF) {
				return buf, nil
			}
			return nil, err
		}
		if len(buf)+len(chunk) > limit {
			return nil, fmt.Errorf("acp frame exceeded %d bytes", limit)
		}
		buf = append(buf, chunk...)
		if !isPrefix {
			return buf, nil
		}
	}
}
