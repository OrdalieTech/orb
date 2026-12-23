package view

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/OrdalieTech/orb/mitosis"
)

// Claim is a device that claimed this machine's invitation and waits for its owner's yes.
type Claim struct {
	Invitation string `json:"invitation"`
	Claimant   string `json:"claimant"`
}

// BrowserJoinPage is the hosted browser entry point that accepts #join=<code>.
const BrowserJoinPage = "https://orb.ordalie.com/"

// Invitation is the code another device joins this machine with; it works once, until Expires.
type Invitation struct {
	id            string
	Code          string `json:"code"`
	Expires       int64  `json:"expires"` // seconds
	BrowserCode   string `json:"browser_code,omitempty"`
	BrowserURL    string `json:"browser_url,omitempty"`
	BrowserRemote bool   `json:"browser_remote,omitempty"`
}

// Provider is one way to models on a machine, as `orb login --json` lists it: the TUI's /login.
type Provider struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Methods []Method `json:"methods"`
	Models  int      `json:"models"`
	Ready   bool     `json:"ready,omitempty"`
	Holds   string   `json:"holds,omitempty"`  // where its credential lives, in words
	Status  string   `json:"status,omitempty"` // the credential's type
	Source  string   `json:"source,omitempty"`
}

type Method struct {
	Auth    string `json:"auth"` // oauth · api_key
	Label   string `json:"label"`
	About   string `json:"about,omitempty"`
	Account bool   `json:"account,omitempty"`
}

// Account is a connected account and its plan limits, as `orb accounts --json` lists it.
type Account struct {
	Provider     string   `json:"provider"`
	ProviderName string   `json:"provider_name"`
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Active       bool     `json:"active,omitempty"`
	Plan         string   `json:"plan,omitempty"`
	Windows      []Window `json:"windows,omitempty"`
	// Paused is why the provider's last refusal keeps the account out of use: "refused", its
	// sign-in or access, or "limit". Due is when it gets another try, Refusal what the provider said.
	Paused  string `json:"paused,omitempty"`
	Due     int64  `json:"due,omitempty"`
	Refusal string `json:"refusal,omitempty"`
}

// Login is a sign-in a machine runs for this app, as the TUI's /login runs it.
type Login struct {
	Machine      string  `json:"machine"`
	Provider     string  `json:"provider"`
	State        string  `json:"state"` // starting · browser · code · asking · done · failed
	URL          string  `json:"url,omitempty"`
	Instructions string  `json:"instructions,omitempty"`
	Code         string  `json:"code,omitempty"`
	Detail       string  `json:"detail,omitempty"`
	Prompt       *Prompt `json:"prompt,omitempty"`
}

// Prompt is what a sign-in asks: a menu, a line of text, a secret, or a pasted code or URL.
type Prompt struct {
	Kind        string   `json:"kind"`
	Message     string   `json:"message"`
	Placeholder string   `json:"placeholder,omitempty"`
	Options     []Option `json:"options,omitempty"`
	AllowEmpty  bool     `json:"allow_empty,omitempty"`
}

// Option is a choice in a sign-in prompt.
type Option struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// MCPServer is an MCP server configured on a machine, as host.mcp.list returns it.
type MCPServer struct {
	Name        string   `json:"name"`
	Transport   string   `json:"transport"` // "http" | "stdio"
	Target      string   `json:"target"`
	URL         string   `json:"url,omitempty"`
	Command     string   `json:"command,omitempty"`
	Args        []string `json:"args,omitempty"`
	Enabled     bool     `json:"enabled"`
	OAuth       bool     `json:"oauth,omitempty"`
	SignedIn    bool     `json:"signed_in,omitempty"`
	Synced      bool     `json:"synced,omitempty"`
	Description string   `json:"description,omitempty"`
	Exposure    string   `json:"exposure,omitempty"`
	Headers     []string `json:"headers,omitempty"`
}

// Completion is what an `@` token completes to: the text that replaces it, and how to show it.
type Completion struct {
	Text   string `json:"text"`
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
}

var upper = regexp.MustCompile(`^[A-Z0-9_, ]+$`)

// attachPiece is how much of a file one host.attach carries: base64, it stays within a frame.
const attachPiece = 512 << 10

// slow returns the work of an intent that waits on a machine, nil for one that does not.
func (a *App) slow(in intent) func() (any, error) {
	limit := time.Minute
	if in.Do == "update" {
		limit = 7 * time.Minute // the machine downloads its release for up to 5 min, then restarts
	}
	ctx, cancel := context.WithTimeout(a.ctx, limit)
	call := func(f func() (any, error)) func() (any, error) {
		return func() (any, error) { defer cancel(); return f() }
	}
	a.mu.Lock()
	t, self := a.tab(in.Tab), a.self
	a.mu.Unlock()
	machine := cmp.Or(in.Machine, self)
	// A machine's own calls; a refusal says why: it does not let this app, or its Orb is too old.
	host := func(method, what string, params, result any) error {
		return a.refused(machine, what, a.remote(ctx, machine, method, params, result))
	}
	switch in.Do {
	case "open":
		return call(func() (any, error) { return a.open(in.Key) })
	case "start":
		cwd := in.CWD
		if cwd == "" && machine == self {
			cwd = a.o.CWD
		}
		return call(func() (any, error) { return a.start(machine, cwd, in.Text) })
	case "send", "rename":
		if in.Tab != "" || in.Machine != "" && in.Do == "rename" {
			break
		}
		if in.Do == "send" {
			return call(func() (any, error) { return a.sendHome(in.Text) })
		}
		return call(func() (any, error) { return a.renameThread(in.Key, in.Name) })
	case "delete":
		return call(func() (any, error) { return a.delete(in.Key) })
	case "archive":
		return call(func() (any, error) {
			peer, sessionID := machine, cmp.Or(in.SessionID, in.Target)
			if strings.HasPrefix(in.Key, "t:") {
				if p, s, ok := strings.Cut(strings.TrimPrefix(in.Key, "t:"), "|"); ok {
					peer, sessionID = p, s
				}
			}
			// A running thread not stored yet is keyed by its session, on the machine that runs it.
			if s, ok := strings.CutPrefix(in.Key, "i:"); ok && s != "" {
				sessionID = s
				a.mu.Lock()
				for _, m := range a.machines {
					if slices.ContainsFunc(m.instances, func(i instance) bool { return i.session == s }) {
						peer = m.id
						break
					}
				}
				a.mu.Unlock()
			}
			if sessionID == "" {
				return nil, errors.New("missing session id")
			}
			archived := true
			if in.Archived != nil {
				archived = *in.Archived
			}
			var r json.RawMessage
			if err := a.refused(peer, "archive a session", a.remote(ctx, peer, "host.session.archive", map[string]any{"id": sessionID, "archived": archived}, &r)); err != nil {
				return nil, err
			}
			a.mu.Lock()
			if m := a.machine(peer); m != nil {
				if archived {
					m.threads = slices.DeleteFunc(m.threads, func(th thread) bool { return th.id == sessionID })
					a.markArchived(m, sessionID)
				} else {
					delete(a.archived, peer+"|"+sessionID)
				}
				m.threadsDigest = ""
				if !archived || m.loading {
					a.readCatalog(m)
				}
				a.flush()
			}
			a.mu.Unlock()
			return map[string]any{"machine": peer, "session_id": sessionID, "archived": archived}, nil
		})
	case "threads.archived":
		return call(func() (any, error) {
			var peers []string
			if in.Machine != "" {
				peers = []string{in.Machine}
			} else {
				a.mu.Lock()
				for _, m := range a.machines {
					if m.state == "connected" && (m.launch || m.id == a.self) {
						peers = append(peers, m.id)
					}
				}
				a.mu.Unlock()
			}
			entries := []Entry{}
			for _, peer := range peers {
				cursor := ""
				count := 0
				for range 32 {
					var page struct {
						Cursor string
						Items  []struct {
							ID       string `json:"session_id"`
							Name     string
							CWD      string
							First    string
							Modified int64
						}
					}
					if err := a.remote(ctx, peer, "host.sessions", map[string]any{"archived": true, "cursor": cursor}, &page); err != nil {
						if in.Machine != "" {
							return nil, a.refused(peer, "list archived sessions", err)
						}
						break
					}
					for _, it := range page.Items {
						title := it.Name
						if title == "" || title == "null" {
							title = untitled(it.First, it.CWD)
						}
						entries = append(entries, Entry{
							From:     origin(it.First),
							Key:      "t:" + peer + "|" + it.ID,
							Title:    title,
							Machine:  peer,
							CWD:      it.CWD,
							Modified: it.Modified,
						})
						count++
						if count >= 256 {
							break
						}
					}
					if count >= 256 || page.Cursor == "" {
						break
					}
					cursor = page.Cursor
				}
			}
			slices.SortStableFunc(entries, func(x, y Entry) int { return cmp.Compare(y.Modified, x.Modified) })
			return map[string]any{"entries": entries}, nil
		})
	case "attach":
		// A file of this device a message cites: another machine gets a copy, in pieces a frame
		// holds, and the message cites the copy. Hosts without disk paths (browser tabs) pass
		// inline bytes in Data with Name instead of Path.
		return call(func() (any, error) {
			if machine == self {
				if in.Path != "" {
					return map[string]string{"path": in.Path}, nil
				}
				if a.o.WriteFile == nil {
					return nil, errors.New("this host cannot store attached files")
				}
				p, err := a.o.WriteFile(filepath.Base(cmp.Or(in.Name, "attachment")), in.Data)
				return map[string]string{"path": p}, err
			}
			var data []byte
			name := filepath.Base(in.Path)
			if in.Path == "" {
				data = in.Data
				name = filepath.Base(cmp.Or(in.Name, "attachment"))
			} else {
				var err error
				data, err = a.o.ReadFile(in.Path)
				if err != nil {
					return nil, err
				}
			}
			var r struct {
				Path string `json:"path"`
			}
			for at := 0; at == 0 || at < len(data); at += attachPiece {
				piece := data[at:min(at+attachPiece, len(data))]
				if err := host("host.attach", "take a file", map[string]any{"name": name, "path": r.Path, "data": piece}, &r); err != nil {
					return nil, err
				}
			}
			return r, nil
		})
	case "complete", "image":
		return call(func() (any, error) {
			if t == nil {
				return nil, errNoTab
			}
			if in.Do == "image" {
				var r struct {
					Data string `json:"data"`
				}
				return r, t.read("image", map[string]any{"ref": in.Ref, "size": in.Px}, &r)
			}
			var r struct {
				Items []Completion `json:"items"`
			}
			return r.Items, t.read("complete", map[string]string{"query": in.Text}, &r)
		})
	case "dirs":
		// The folders in cwd on the machine (its home when none), to pick where to start.
		return call(func() (any, error) {
			var r json.RawMessage
			return r, host("host.dirs", "list its folders", map[string]string{"path": in.CWD}, &r)
		})
	case "providers":
		return call(func() (any, error) {
			var r struct{ Providers []json.RawMessage }
			if err := host("host.providers", "list its providers", struct{}{}, &r); err != nil {
				return nil, err
			}
			return providers(r.Providers), nil
		})
	case "accounts":
		return call(func() (any, error) {
			var r struct{ Accounts []json.RawMessage }
			if err := host("host.accounts", "list its accounts", struct{}{}, &r); err != nil {
				return nil, err
			}
			return accounts(r.Accounts), nil
		})
	case "account":
		return call(func() (any, error) {
			var r struct {
				Accounts []struct{ Type, Message string }
			}
			err := host("host.accounts.use", "switch its accounts", map[string]string{"provider": in.Provider, "id": in.Account}, &r)
			for _, row := range r.Accounts {
				if row.Type == "error" {
					return nil, errors.New(row.Message)
				}
			}
			return nil, err
		})
	case "models":
		// What a new conversation there can run on, before one does: its models, the default and
		// the default's reasoning (the level it starts at, those it takes).
		return call(func() (any, error) {
			var r struct {
				Models []struct {
					Model, Name, Thinking string
					Score                 float64
					Default, Older        bool
					Levels                []string
				}
			}
			if err := host("host.models", "list its models", struct{}{}, &r); err != nil {
				return nil, err
			}
			out := struct {
				Models   []Model  `json:"models"`
				Default  string   `json:"default"`
				Thinking string   `json:"thinking,omitempty"`
				Levels   []string `json:"levels,omitempty"`
			}{Models: []Model{}}
			for _, m := range r.Models {
				if m.Model != "" {
					_, id, _ := strings.Cut(m.Model, "/")
					out.Models = append(out.Models, Model{ID: m.Model, Name: cmp.Or(m.Name, id), Score: m.Score, Older: m.Older})
				}
				if m.Default {
					out.Default, out.Thinking, out.Levels = m.Model, m.Thinking, m.Levels
				}
			}
			return out, nil
		})
	case "default":
		// A level, when given, goes with the model: the default reasoning new conversations start at.
		return call(func() (any, error) {
			provider, id, _ := strings.Cut(in.Name, "/")
			var r struct {
				Models []struct{ Type, Message string }
			}
			err := host("host.models.use", "change its default model", map[string]string{"provider": provider, "id": id, "level": in.Level}, &r)
			for _, row := range r.Models {
				if row.Type == "error" {
					return nil, errors.New(row.Message)
				}
			}
			return nil, err
		})
	case "login":
		return func() (any, error) { cancel(); a.signIn(machine, in.Provider, in.Auth); return nil, nil }
	case "version.check":
		return call(func() (any, error) {
			var latest string
			if a.o.Latest != nil {
				latest = a.o.Latest(ctx)
			}
			a.mu.Lock()
			if latest != "" {
				a.latest = latest
				a.flush()
			} else {
				latest = a.latest
			}
			a.mu.Unlock()
			return map[string]string{"latest": latest}, nil
		})
	case "update":
		return call(func() (any, error) {
			var prevVersion string
			a.mu.Lock()
			if m := a.machine(in.Machine); m != nil {
				prevVersion = m.version
			}
			a.mu.Unlock()
			var r struct{ Status, To string }
			err := host("host.update", "update itself", struct{}{}, &r)
			if err != nil || r.To == "" {
				return strings.Trim(r.Status+" · "+r.To, " ·"), err
			}
			// Mark the peer for fresh version/thread reload on reconnect, then wait for its
			// restarted Mitosis to answer on the new version so the UI resolves cleanly.
			a.mu.Lock()
			if m := a.machine(in.Machine); m != nil {
				m.loadDone = false
			}
			a.mu.Unlock()
			deadline := time.Now().Add(25 * time.Second)
			for delay := 600 * time.Millisecond; time.Now().Before(deadline); delay = time.Second {
				select {
				case <-ctx.Done():
					return "updated to " + r.To, nil
				case <-time.After(delay):
				}
				var page struct{ Host, Version string }
				probeCtx, probeCancel := context.WithTimeout(ctx, 4*time.Second)
				probeErr := a.remote(probeCtx, in.Machine, "host.sessions", struct{}{}, &page)
				probeCancel()
				if probeErr == nil && page.Version != "" && (page.Version == r.To || page.Version != prevVersion) {
					a.mu.Lock()
					if m := a.machine(in.Machine); m != nil {
						m.version = page.Version
						if page.Host != "" {
							m.host = page.Host
						}
						m.state, m.retryAt = "connected", time.Time{}
						a.readCatalog(m)
					}
					a.flush()
					a.mu.Unlock()
					return "updated to " + page.Version, nil
				}
			}
			a.wakeMachines()
			return "updated to " + r.To + " · reconnecting", nil
		})
	case "invite":
		return call(func() (any, error) {
			var inv mitosis.Invitation
			if err := a.o.Call(ctx, "invite", map[string]any{"grants": []mitosis.Grant{mitosis.FullGrant("")}}, &inv); err != nil {
				return nil, err
			}
			entry := &Invitation{id: inv.ID, Code: mitosis.InvitationCode(inv), Expires: inv.Expires}
			if in.Browser {
				var web struct {
					Locator string `json:"locator"`
				}
				if err := a.o.Call(ctx, "browser", struct{}{}, &web); err == nil && web.Locator != "" {
					webInv := inv
					webInv.Locator = web.Locator
					entry.BrowserCode = mitosis.InvitationCode(webInv)
					entry.BrowserURL = BrowserJoinPage + "#join=" + entry.BrowserCode
					entry.BrowserRemote = strings.HasPrefix(web.Locator, "wss://") ||
						(strings.HasPrefix(web.Locator, "ws://") && !strings.Contains(web.Locator, "127.0.0.1") && !strings.Contains(web.Locator, "localhost"))
				}
			}
			a.mu.Lock()
			a.invitation = entry
			a.flush()
			a.mu.Unlock()
			return nil, nil
		})
	case "join":
		return func() (any, error) { cancel(); return nil, a.join(in.Text) }
	case "invitation":
		// What a pasted or scanned code is: an invitation from which device, until when.
		return call(func() (any, error) {
			inv, err := a.readInvitation(ctx, in.Text)
			return map[string]any{"peer": inv.PeerID, "expires": inv.Expires}, err
		})
	case "approve", "deny":
		return call(func() (any, error) {
			a.mu.Lock()
			claim := a.claim
			a.mu.Unlock()
			if claim == nil {
				return nil, nil
			}
			var err error
			if in.Do == "deny" {
				err = a.o.Call(ctx, "block", map[string]string{"peer_id": claim.Claimant}, nil)
			} else if err = a.o.Call(ctx, "approve", map[string]string{"invitation_id": claim.Invitation, "claimant": claim.Claimant}, nil); mitosis.Code(err) == "identity_conflict" {
				err = errors.New("two devices used this code, so someone else saw it: not paired · invite again where only you see the code")
			} else if err == nil {
				// As orb mitosis does: admit the paired device to this owner's sync group (if any, or create one).
				if addErr := a.o.Call(ctx, "sync", map[string]string{"add": claim.Claimant}, nil); addErr != nil && mitosis.Code(addErr) != "unauthorized" && mitosis.Code(addErr) != "unavailable" {
					err = addErr
				}
			}
			a.wakeMachines()
			return nil, err
		})
	case "forget":
		return call(func() (any, error) {
			err := a.o.Call(ctx, "block", map[string]string{"peer_id": in.Machine}, nil)
			a.wakeMachines()
			return nil, err
		})
	case "restart":
		// Mitosis starts again on the next call, with what changed in its environment (the phone's
		// Linux); the Orbs it started end, to reopen at their next message.
		return call(func() (any, error) { err := a.o.Call(ctx, "stop", struct{}{}, nil); a.wakeMachines(); return nil, err })
	case "plugins":
		// The machine's plugins as `orb plugins list --json` lists them: name, on, about, and
		// choices with the value each has.
		return call(func() (any, error) {
			var r struct{ Plugins []json.RawMessage }
			err := host("host.plugins", "list its plugins", struct{}{}, &r)
			return r.Plugins, err
		})
	case "plugin", "logout":
		// A plugin turned on or off, one of its choices, a provider signed out: the machine's Orbs
		// read it when they start, and those its Mitosis started for this app reopen with it.
		method, what, params := "host.plugins.set", "change its plugins", map[string]any{"name": in.Name}
		switch {
		case in.Do == "logout":
			method, what, params = "host.logout", "sign it out", map[string]any{"provider": in.Provider}
		case in.Key != "" && in.Value != nil:
			params["key"], params["value"] = in.Key, *in.Value
		default:
			params["on"] = in.On // none is no change: the machine refuses it
		}
		return call(func() (any, error) {
			var r struct{ Error string }
			if err := host(method, what, params, &r); err != nil || r.Error == "" {
				return nil, err
			}
			return nil, errors.New(r.Error)
		})
	case "mcp":
		return call(func() (any, error) {
			var r struct {
				Servers []MCPServer `json:"servers"`
				Errors  []string    `json:"errors,omitempty"`
			}
			if err := host("host.mcp.list", "list its MCP servers", struct{}{}, &r); err != nil {
				return nil, err
			}
			if r.Servers == nil {
				r.Servers = []MCPServer{}
			}
			return r, nil
		})
	case "mcp.add", "mcp.remove", "mcp.toggle", "mcp.logout":
		mcpMutate := func(method, action string, params map[string]any) func() (any, error) {
			return call(func() (any, error) {
				if strings.TrimSpace(in.Name) == "" {
					return nil, errors.New("missing server name")
				}
				var r json.RawMessage
				return r, host(method, action, params, &r)
			})
		}
		switch in.Do {
		case "mcp.add":
			return mcpMutate("host.mcp.add", "add an MCP server", map[string]any{
				"name": in.Name, "url": in.URL, "command": in.Command, "args": in.Args,
				"headers": in.Headers, "token": in.Token, "description": in.Description, "exposure": in.Exposure,
			})
		case "mcp.remove":
			return mcpMutate("host.mcp.remove", "remove an MCP server", map[string]any{"name": in.Name})
		case "mcp.toggle":
			if strings.TrimSpace(in.Name) == "" || in.On == nil {
				return call(func() (any, error) { return nil, errors.New("missing server name or enabled state") })
			}
			return mcpMutate("host.mcp.toggle", "toggle an MCP server", map[string]any{"name": in.Name, "enabled": *in.On})
		default:
			return mcpMutate("host.mcp.logout", "sign out of an MCP server", map[string]any{"name": in.Name})
		}
	case "edit", "branch":
		sessionEntryCall := func(method string, params map[string]any) func() (any, error) {
			return call(func() (any, error) {
				if t == nil {
					return nil, errNoTab
				}
				if strings.TrimSpace(in.EntryID) == "" {
					return nil, errors.New("missing entry_id")
				}
				t.call(method, params)
				t.wakeUp()
				return nil, nil
			})
		}
		if in.Do == "edit" {
			return sessionEntryCall("session.edit", map[string]any{"entry_id": in.EntryID, "text": in.Text})
		}
		return sessionEntryCall("session.branch", map[string]any{"entry_id": in.EntryID})
	case "fs.list", "fs.find", "fs.read", "fs.write", "fs.delete":
		fsCall := func(method, action string, params map[string]any) func() (any, error) {
			return call(func() (any, error) {
				target := machine
				if in.Machine == "mitosis" {
					target = self
					params["scope"] = "shared"
				}
				var r json.RawMessage
				return r, a.refused(target, action, a.remote(ctx, target, method, params, &r))
			})
		}
		switch in.Do {
		case "fs.list":
			return fsCall("host.fs.list", "list files", map[string]any{"path": in.Path})
		case "fs.find":
			return fsCall("host.fs.find", "find files", map[string]any{"root": in.Path, "query": in.Query, "limit": in.Limit})
		case "fs.read":
			return fsCall("host.fs.read", "read a file", map[string]any{"path": in.Path})
		case "fs.write":
			return fsCall("host.fs.write", "write a file", map[string]any{"path": in.Path, "content": in.Content, "binary": in.Binary, "expected_mod_time": in.ModTime})
		default:
			if in.Machine != "mitosis" {
				return call(func() (any, error) { return nil, errors.New("delete is only supported for mitosis shared files") })
			}
			return fsCall("host.fs.delete", "delete a shared file", map[string]any{"path": in.Path})
		}
	case "terminal.open", "terminal.read", "terminal.write", "terminal.resize", "terminal.close":
		termCall := func(method, action string, params map[string]any) func() (any, error) {
			return call(func() (any, error) {
				var r json.RawMessage
				return r, host(method, action, params, &r)
			})
		}
		switch in.Do {
		case "terminal.open":
			cwd := in.CWD
			if cwd == "" && machine == self {
				cwd = a.o.CWD
			}
			return termCall("host.terminal.open", "open a terminal", map[string]any{"cwd": cwd, "cols": in.Cols, "rows": in.Rows})
		case "terminal.read":
			return termCall("host.terminal.read", "read terminal output", map[string]any{"terminal_id": in.TerminalID, "offset": in.Offset})
		case "terminal.write":
			return termCall("host.terminal.write", "write to a terminal", map[string]any{"terminal_id": in.TerminalID, "data": in.Data})
		case "terminal.resize":
			return termCall("host.terminal.resize", "resize a terminal", map[string]any{"terminal_id": in.TerminalID, "cols": in.Cols, "rows": in.Rows})
		default:
			return termCall("host.terminal.close", "close a terminal", map[string]any{"terminal_id": in.TerminalID})
		}
	case "spread.info":
		return call(func() (any, error) {
			var r struct {
				SSHHosts json.RawMessage `json:"ssh_hosts"`
				Clients  json.RawMessage `json:"clients"`
			}
			peer, err := a.spreadCall(ctx, in.Machine, "host.spread.info", "discover SSH hosts", struct{}{}, &r)
			if err != nil {
				return nil, err
			}
			return map[string]any{
				"machine":      peer,
				"machine_name": a.machineName(peer),
				"ssh_hosts":    r.SSHHosts,
				"clients":      r.Clients,
			}, nil
		})
	case "spread.ssh":
		return func() (any, error) {
			cancel()
			sshCtx, sshCancel := context.WithTimeout(a.ctx, 100*time.Second)
			defer sshCancel()
			code := strings.TrimSpace(in.Code)
			if code == "" {
				a.mu.Lock()
				inv := a.invitation
				a.mu.Unlock()
				if inv == nil || inv.Expires <= time.Now().Unix() {
					var minted mitosis.Invitation
					if err := a.o.Call(sshCtx, "invite", map[string]any{"grants": []mitosis.Grant{mitosis.FullGrant("")}}, &minted); err != nil {
						return nil, err
					}
					inv = &Invitation{id: minted.ID, Code: mitosis.InvitationCode(minted), Expires: minted.Expires}
					a.mu.Lock()
					a.invitation = inv
					a.flush()
					a.mu.Unlock()
				}
				code = inv.Code
			}
			var r json.RawMessage
			if _, err := a.spreadCall(sshCtx, in.Machine, "host.spread.ssh", "spread over SSH", map[string]string{
				"target": in.Target,
				"code":   code,
			}, &r); err != nil {
				return nil, err
			}
			a.wakeMachines()
			return r, nil
		}
	}
	cancel()
	return nil
}

func (a *App) machineName(id string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if m := a.machine(id); m != nil {
		return a.name(m)
	}
	if id == a.self {
		return a.o.Name
	}
	return id
}

func (a *App) spreadFallbackPeer() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, m := range a.machines {
		if m.id != a.self && m.state == "connected" && m.launch {
			return m.id
		}
	}
	return ""
}

func (a *App) spreadCall(ctx context.Context, explicit, method, what string, params, result any) (string, error) {
	if explicit != "" {
		return explicit, a.refused(explicit, what, a.remote(ctx, explicit, method, params, result))
	}
	a.mu.Lock()
	self := a.self
	a.mu.Unlock()
	if self != "" {
		err := a.remote(ctx, self, method, params, result)
		if err == nil {
			return self, nil
		}
		if mitosis.Code(err) != "method_not_found" {
			return self, a.refused(self, what, err)
		}
	}
	if fallback := a.spreadFallbackPeer(); fallback != "" {
		return fallback, a.refused(fallback, what, a.remote(ctx, fallback, method, params, result))
	}
	return self, a.refused(self, what, mitosis.Fail("method_not_found"))
}

// refused says why a machine did not do [what]: it does not let this app, or its Orb predates the
// call; other errors stand.
func (a *App) refused(machine, what string, err error) error {
	a.mu.Lock()
	name := "that device"
	if m := a.machine(machine); m != nil {
		name = a.name(m)
	}
	a.mu.Unlock()
	switch mitosis.Code(err) {
	case "unauthorized":
		return fmt.Errorf("%s does not let %s %s", name, a.o.Name, what)
	case "method_not_found":
		return fmt.Errorf("%s runs an Orb too old to %s from here: update it", name, what)
	}
	return err
}

// providers groups `orb login --json` rows by provider, the way /login lists them.
func providers(rows []json.RawMessage) []Provider {
	var out []Provider
	for _, raw := range rows {
		var r struct {
			ID, Name, Auth, Method, Label string
			Models                        int
			Status                        *struct{ Type, Source string }
		}
		if json.Unmarshal(raw, &r) != nil || r.ID == "" {
			continue
		}
		if len(out) == 0 || out[len(out)-1].ID != r.ID {
			p := Provider{ID: r.ID, Name: cmp.Or(r.Name, r.ID), Models: r.Models}
			if s := r.Status; s != nil {
				p.Ready, p.Status, p.Source = true, s.Type, s.Source
				switch {
				case s.Type == "oauth":
					p.Holds = "account"
				case s.Source == "stored":
					p.Holds = "api key"
				case upper.MatchString(s.Source):
					p.Holds = "key in this app"
				default:
					p.Holds = strings.ReplaceAll(s.Source, "_", " ")
				}
			}
			out = append(out, p)
		}
		p := &out[len(out)-1]
		p.Methods = append(p.Methods, Method{Auth: r.Auth, Label: r.Label, About: r.Method, Account: r.Auth == "oauth"})
	}
	return out
}

func accounts(rows []json.RawMessage) []Account {
	var out []Account
	for _, raw := range rows {
		var r struct {
			Account
			Pause *struct {
				Reason, Message string
				Until           time.Time
			}
			Usage *struct {
				Plan    string
				Windows []struct {
					Name      string
					Remaining float64
					ResetsAt  time.Time `json:"resets_at"`
				}
			}
		}
		if json.Unmarshal(raw, &r) != nil || r.Provider == "" {
			continue
		}
		if u := r.Usage; u != nil {
			r.Plan = u.Plan
			for _, w := range u.Windows {
				r.Windows = append(r.Windows, Window{w.Name, w.Remaining, max(0, w.ResetsAt.UnixMilli()), span(w.Name)})
			}
		}
		if r.Pause != nil {
			r.Paused, r.Due, r.Refusal = r.Pause.Reason, r.Pause.Until.UnixMilli(), r.Pause.Message
		}
		out = append(out, r.Account)
	}
	return out
}

// readInvitation reads a pasted or scanned code: a full invitation, or a short code its host
// fetches the invitation of. A short code offers its invitation once, so the join after a preview
// reads it from here.
func (a *App) readInvitation(ctx context.Context, text string) (mitosis.Invitation, error) {
	text = strings.TrimSpace(text)
	a.mu.Lock()
	fetched := a.fetched
	a.mu.Unlock()
	switch {
	case text != "" && text == fetched[0]:
		text = fetched[1]
	case a.o.FetchCode != nil:
		full, short, err := a.o.FetchCode(ctx, text)
		if short && err != nil {
			return mitosis.Invitation{}, err
		}
		if short {
			a.mu.Lock()
			a.fetched = [2]string{text, full}
			a.mu.Unlock()
			text = full
		}
	}
	return mitosis.ParseInvitation(text)
}

// join claims an invitation, waits until the inviter approves this machine's fingerprint, then
// gives the inviter its conversations back: pairing is mutual, and nothing is trusted before the yes.
func (a *App) join(code string) error {
	// Taken before a short code's fetch (up to a minute), so a join.cancel meanwhile stops it.
	a.mu.Lock()
	a.joins++
	join := a.joins
	a.mu.Unlock()
	fetch, stop := context.WithTimeout(a.ctx, time.Minute)
	inv, err := a.readInvitation(fetch, code)
	stop()
	if err != nil {
		return err
	}
	// The state is this join's until join.cancel or another join: from then on it touches nothing.
	set := func(state string) bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.joins != join {
			return false
		}
		a.joining = state
		a.flush()
		return true
	}
	ctx, cancel := context.WithDeadline(a.ctx, time.Unix(inv.Expires, 0))
	defer cancel()
	if !set("claiming") {
		return errors.New("cancelled") // while it read the code
	}
	if err := a.o.Call(ctx, "join", inv, nil); err != nil {
		set("")
		if mitosis.Code(err) == "identity_conflict" {
			return errors.New("another device already used this code: ask for a new one")
		}
		return err
	}
	current := func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.joins == join
	}
	if !set("waiting") {
		return errors.New("cancelled") // while it claimed
	}
	for current() {
		var i mitosis.Invitation
		err := a.remote(ctx, inv.PeerID, "pair.status", map[string]string{"invitation_id": inv.ID}, &i)
		switch {
		case !current(): // cancelled while it asked
		case mitosis.Code(err) == "not_found":
			set("")
			return errors.New("the computer declined, or the code expired")
		case i.Status == "approved":
			if err := a.o.Call(ctx, "grant", mitosis.ConversationGrant(inv.PeerID), nil); err != nil && mitosis.Code(err) != "identity_conflict" {
				set("")
				return err
			}
			// As orb mitosis join does: a device in no sync group follows the inviter's.
			if err := a.o.Call(ctx, "sync", struct{}{}, nil); mitosis.Code(err) == "not_found" {
				if err := a.o.Call(ctx, "sync", map[string]string{"join": inv.PeerID}, nil); err != nil && mitosis.Code(err) != "unavailable" {
					set("")
					return err
				}
			}
			set("paired")
			a.wakeMachines()
			return nil
		default:
			select {
			case <-ctx.Done():
				set("")
				return errors.New("not approved in time · run orb mitosis again")
			case <-time.After(time.Second):
			}
		}
	}
	return errors.New("cancelled")
}

// signIn is a sign-in a machine runs for this app (host.login.*), this machine's own included:
// its link, device code and questions come to the app's state, the answers go back.
type signIn struct {
	a     *App
	state Login
	id    string
	stop  context.CancelFunc
}

func (a *App) signIn(machine, provider, auth string) {
	ctx, cancel := context.WithTimeout(a.ctx, 15*time.Minute)
	defer cancel()
	s := &signIn{a: a, state: Login{Machine: machine, Provider: provider, State: "starting"}, stop: cancel}
	a.mu.Lock()
	if a.login != nil {
		a.login.cancel()
	}
	a.login = s
	a.flush()
	a.mu.Unlock()
	update := func(f func(l *Login)) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.login == s {
			f(&s.state)
			a.flush()
		}
	}
	defer update(func(l *Login) {
		if l.State != "done" && l.State != "failed" {
			l.State, l.Detail = "failed", cmp.Or(l.Detail, "sign-in stopped")
		}
	})
	var started struct {
		ID string `json:"login_id"`
	}
	// The machine starts the sign-in once asked, whether this side still waits or not: the start
	// outlives a cancel, and a sign-in cancelled or superseded meanwhile ends there once its id is
	// known, so it does not hold one of the machine's few sign-ins for a quarter of an hour.
	start, stopStart := context.WithTimeout(a.ctx, time.Minute)
	err := a.remote(start, machine, "host.login.start", map[string]string{"provider": provider, "method": auth}, &started)
	stopStart()
	if err != nil {
		err = a.refused(machine, "sign it in", err)
		update(func(l *Login) { l.State, l.Detail = "failed", err.Error() })
		return
	}
	a.mu.Lock()
	s.id = started.ID
	cancelled := ctx.Err() != nil // cancel runs with the lock held: before this, it had no id to end
	a.mu.Unlock()
	if cancelled {
		s.end(machine, started.ID)
		return
	}
	for cursor := 0; ctx.Err() == nil; {
		var page struct {
			Events []json.RawMessage
			Cursor int
			Done   bool
		}
		if err := a.remote(ctx, machine, "host.login.poll", map[string]any{"login_id": s.id, "cursor": cursor}, &page); err != nil {
			update(func(l *Login) { l.State, l.Detail = "failed", cmp.Or(l.Detail, err.Error()) })
			return
		}
		for _, raw := range page.Events {
			var e struct {
				Type, URL, URI, Instructions, Code, Message, Kind, Placeholder string
				Options                                                        []Option
				AllowEmpty                                                     bool `json:"allow_empty"`
			}
			_ = json.Unmarshal(raw, &e)
			update(func(l *Login) {
				switch e.Type {
				case "auth_url":
					l.URL, l.Instructions, l.State = web(e.URL), e.Instructions, "browser"
				case "device_code":
					l.Code, l.URL, l.State = e.Code, web(e.URI), "code"
				case "progress", "info":
					l.Detail = e.Message
				case "prompt":
					l.Prompt = &Prompt{e.Kind, e.Message, e.Placeholder, e.Options, e.AllowEmpty}
					// A pasted code is the fallback while the browser is out; anything else is the question now.
					if e.Kind != "manual_code" {
						l.State = "asking"
					}
				case "done":
					l.State, l.Prompt = "done", nil
				case "error":
					l.State, l.Prompt, l.Detail = "failed", nil, e.Message
				}
			})
		}
		if cursor = page.Cursor; page.Done {
			return
		}
	}
}

// answer replies to the sign-in's open prompt; called with the lock held.
func (s *signIn) answer(value string) {
	if s == nil {
		return
	}
	s.state.Prompt = nil
	if s.state.State == "asking" {
		s.state.State = "starting"
	}
	machine, id := s.state.Machine, s.id
	go func() {
		ctx, cancel := context.WithTimeout(s.a.ctx, time.Minute)
		defer cancel()
		_ = s.a.remote(ctx, machine, "host.login.answer", map[string]string{"login_id": id, "value": value}, nil)
	}()
}

// cancel ends the sign-in on its machine; called with the lock held.
func (s *signIn) cancel() {
	if s == nil {
		return
	}
	s.stop()
	s.end(s.state.Machine, s.id)
}

// end ends sign-in id on machine; one still starting has no id yet, and signIn ends it once it does.
func (s *signIn) end(machine, id string) {
	if id == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(s.a.ctx, time.Minute)
		defer cancel()
		_ = s.a.remote(ctx, machine, "host.login.cancel", map[string]string{"login_id": id}, nil)
	}()
}
