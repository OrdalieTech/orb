package daemon

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/OrdalieTech/orb/mitosis"
)

func TestLocalRunnerCLIAndTerminal(t *testing.T) {
	var gotArgs []string
	var resizedCols, resizedRows uint16

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	go func() {
		buf := make([]byte, 256)
		for {
			n, err := inR.Read(buf)
			if n > 0 {
				_, _ = outW.Write([]byte("echo:" + string(buf[:n])))
			}
			if err != nil {
				_ = outW.Close()
				return
			}
		}
	}()

	s := &Service{
		ctx:       t.Context(),
		launched:  map[string]*launched{},
		logins:    map[string]*hostLogin{},
		terminals: map[string]*hostTerminal{},
		local: &LocalRunner{
			RunCLI: func(_ context.Context, _ string, _ bool, argv []string, _ io.Reader, stdout, _ io.Writer) int {
				gotArgs = append([]string(nil), argv...)
				_, _ = io.WriteString(stdout, `{"provider":"openai","id":"default","name":"Default","active":true}`+"\n")
				return 0
			},
			OpenTerminal: func(_ string, cols, rows uint16) (io.ReadWriteCloser, func(cols, rows uint16) error, error) {
				resizedCols, resizedRows = cols, rows
				return &pipeRWC{r: outR, w: inW}, func(c, r uint16) error {
					resizedCols, resizedRows = c, r
					return nil
				}, nil
			},
		},
	}

	raw, err := s.cli(t.Context(), "host.accounts", mitosis.JSON(struct{}{}))
	if err != nil {
		t.Fatalf("cli host.accounts: %v", err)
	}
	if strings.Join(gotArgs, " ") != "accounts --json" {
		t.Fatalf("RunCLI args = %v, want [accounts --json]", gotArgs)
	}
	if !strings.Contains(string(raw), `"provider":"openai"`) {
		t.Fatalf("cli output = %s", string(raw))
	}

	dir := t.TempDir()
	openRaw, err := s.terminal(t.Context(), "host.terminal.open", mitosis.JSON(map[string]any{"cwd": dir, "cols": 90, "rows": 30}))
	if err != nil {
		t.Fatalf("terminal open: %v", err)
	}
	var opened struct {
		ID string `json:"terminal_id"`
	}
	if err := json.Unmarshal(openRaw, &opened); err != nil || opened.ID == "" {
		t.Fatalf("open result = %s, err = %v", string(openRaw), err)
	}
	if resizedCols != 90 || resizedRows != 30 {
		t.Fatalf("initial size = %dx%d, want 90x30", resizedCols, resizedRows)
	}

	if _, err := s.terminal(t.Context(), "host.terminal.resize", mitosis.JSON(map[string]any{"terminal_id": opened.ID, "cols": 120, "rows": 40})); err != nil {
		t.Fatalf("terminal resize: %v", err)
	}
	if resizedCols != 120 || resizedRows != 40 {
		t.Fatalf("resized = %dx%d, want 120x40", resizedCols, resizedRows)
	}

	if _, err := s.terminal(t.Context(), "host.terminal.write", mitosis.JSON(map[string]any{"terminal_id": opened.ID, "data": []byte("hi")})); err != nil {
		t.Fatalf("terminal write: %v", err)
	}
	readRaw, err := s.terminal(t.Context(), "host.terminal.read", mitosis.JSON(map[string]any{"terminal_id": opened.ID, "offset": 0}))
	if err != nil {
		t.Fatalf("terminal read: %v", err)
	}
	var chunk struct {
		Data   []byte `json:"data"`
		Offset int64  `json:"offset"`
	}
	if err := json.Unmarshal(readRaw, &chunk); err != nil {
		t.Fatalf("decode read: %v", err)
	}
	if string(chunk.Data) != "echo:hi" {
		t.Fatalf("terminal data = %q, want echo:hi", string(chunk.Data))
	}
	if _, err := s.terminal(t.Context(), "host.terminal.close", mitosis.JSON(map[string]any{"terminal_id": opened.ID})); err != nil {
		t.Fatalf("terminal close: %v", err)
	}
}

type pipeRWC struct {
	r io.ReadCloser
	w io.WriteCloser
}

func (p *pipeRWC) Read(b []byte) (int, error)  { return p.r.Read(b) }
func (p *pipeRWC) Write(b []byte) (int, error) { return p.w.Write(b) }
func (p *pipeRWC) Close() error {
	_ = p.w.Close()
	return p.r.Close()
}
