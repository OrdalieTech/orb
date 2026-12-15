package mitosis

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/OrdalieTech/orb/mitosis/protocol"
)

func (b *Mitosis) TLSConfig(expected string, server bool) (*tls.Config, error) {
	b.mu.Lock()
	key := append(ed25519.PrivateKey(nil), b.state.Key...)
	b.mu.Unlock()
	return tlsConfig(key, expected, server, func(id string) bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		return !b.closed && !b.failed && !b.state.Blocked[id]
	})
}

func tlsConfig(key ed25519.PrivateKey, expected string, server bool, allowed func(string) bool) (*tls.Config, error) {
	if len(key) != ed25519.PrivateKeySize {
		return nil, Fail("unauthorized")
	}
	if !server {
		if _, err := ParsePeerID(expected); err != nil {
			return nil, err
		}
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, err
	}
	template := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: protocol.Version}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(24 * time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		return nil, err
	}
	config := &tls.Config{MinVersion: tls.VersionTLS13, MaxVersion: tls.VersionTLS13, NextProtos: []string{protocol.Version2, protocol.Version}, Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, SessionTicketsDisabled: true}
	if server {
		config.ClientAuth = tls.RequireAnyClientCert
	} else {
		config.InsecureSkipVerify = true
	} // The mandatory verifier below replaces CA/DNS authentication with identity pinning.
	config.VerifyConnection = func(s tls.ConnectionState) error {
		if (s.NegotiatedProtocol != protocol.Version2 && s.NegotiatedProtocol != protocol.Version) || len(s.PeerCertificates) != 1 {
			return Fail("unauthorized")
		}
		cert := s.PeerCertificates[0]
		pub, ok := cert.PublicKey.(ed25519.PublicKey)
		if !ok || len(pub) != 32 {
			return Fail("unauthorized")
		}
		id := PeerID(pub)
		if expected != "" && id != expected {
			return Fail("unauthorized")
		}
		if cert.Subject.CommonName != protocol.Version || time.Now().Before(cert.NotBefore) || time.Now().After(cert.NotAfter) || cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature) != nil {
			return Fail("unauthorized")
		}
		if allowed != nil && !allowed(id) {
			return Fail("unauthorized")
		}
		return nil
	}
	return config, nil
}

// Connect authenticates a caller-supplied stream. It never creates a listener,
// locates a profile, or starts an agent runtime.
func (b *Mitosis) Connect(ctx context.Context, stream net.Conn, expected string, server bool) (*protocol.Conn, string, error) {
	config, err := b.TLSConfig(expected, server)
	if err != nil {
		_ = stream.Close()
		return nil, "", err
	}
	c, id, err := connectPeer(ctx, stream, config, server, b.Hello(), b.Handle)
	if err != nil {
		return nil, "", err
	}

	b.mu.Lock()
	if b.closed || b.failed || b.state.Blocked[id] || len(b.channels) >= MaxPeers {
		b.mu.Unlock()
		_ = c.Close()
		return nil, "", Fail("resource_exhausted")
	}
	if b.channels[id] == nil {
		b.channels[id] = map[*protocol.Conn]uint64{}
	}
	// A peer that restarts leaves channels whose loss was never observed. The channel it just
	// authenticated proves which one is current, so at the limit the oldest gives way.
	var evicted *protocol.Conn
	if len(b.channels[id]) >= 4 {
		for old, at := range b.channels[id] {
			if evicted == nil || at < b.channels[id][evicted] {
				evicted = old
			}
		}
		delete(b.channels[id], evicted)
	}
	b.arrivals++
	b.channels[id][c] = b.arrivals
	if !server {
		b.dialled[c] = true
	}
	// Both ends dialling at once (each back from a restart, say) leave a channel each way, and
	// each way holds a Tailcat client: both ends drop the ones the higher PeerID dialled.
	ways := map[bool]bool{}
	for o := range b.channels[id] {
		select {
		case <-o.Done():
		default:
			ways[b.dialled[o]] = true
		}
	}
	dropped := []*protocol.Conn{evicted}
	if ways[true] && ways[false] {
		higher := b.PeerID() > id
		for o := range b.channels[id] {
			if b.dialled[o] == higher {
				delete(b.channels[id], o)
				dropped = append(dropped, o)
			}
		}
	}
	b.mu.Unlock()
	for _, o := range dropped {
		if o != nil {
			_ = o.Close()
		}
	}
	go func() {
		<-c.Done()
		b.mu.Lock()
		delete(b.dialled, c)
		delete(b.channels[id], c)
		if len(b.channels[id]) == 0 {
			delete(b.channels, id)
		}
		b.mu.Unlock()
	}()
	return c, id, nil
}

// ConnectClient opens an outbound-only connection. It starts no listener or Mitosis
// service, and rejects remote calls into the client. The caller owns key storage.
func ConnectClient(ctx context.Context, stream net.Conn, key ed25519.PrivateKey, expected string) (*protocol.Conn, error) {
	config, err := tlsConfig(key, expected, false, nil)
	if err != nil {
		_ = stream.Close()
		return nil, err
	}
	hello := Hello{PeerID(key.Public().(ed25519.PublicKey)), protocol.NewID(), protocol.Version, protocol.MaxFrame, protocol.MaxPage}
	c, _, err := connectPeer(ctx, stream, config, false, hello, nil)
	return c, err
}

func connectPeer(ctx context.Context, stream net.Conn, config *tls.Config, server bool, local Hello, handle func(context.Context, string, string, json.RawMessage) (json.RawMessage, error)) (*protocol.Conn, string, error) {
	var secure *tls.Conn
	if server {
		secure = tls.Server(stream, config)
	} else {
		secure = tls.Client(stream, config)
	}
	handshake, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := secure.HandshakeContext(handshake); err != nil {
		_ = stream.Close()
		return nil, "", err
	}
	state := secure.ConnectionState()
	id := PeerID(state.PeerCertificates[0].PublicKey.(ed25519.PublicKey))
	compressed := state.NegotiatedProtocol == protocol.Version2
	var helloMu sync.Mutex
	ready := false
	pageLimit := protocol.MaxPage
	c := protocol.NewConn(secure, func(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
		helloMu.Lock()
		if method == "mitosis.hello" {
			var h Hello
			if err := protocol.Decode(params, &h); err != nil || h.PeerID != id || h.Protocol != protocol.Version || h.MaxFrame < 1024 || h.MaxPage < 1 || !protocol.ValidID(h.BootID) {
				helloMu.Unlock()
				return nil, rpcError(Fail("unsupported_version"))
			}
			ready = true
			pageLimit = min(protocol.MaxPage, h.MaxPage)
			helloMu.Unlock()
			return JSON(local), nil
		}
		ok := ready
		limit := pageLimit
		helloMu.Unlock()
		if !ok {
			return nil, rpcError(Fail("unauthorized"))
		}
		if handle == nil {
			return nil, rpcError(Fail("not_found"))
		}
		result, err := handle(protocol.WithPageLimit(ctx, limit), id, method, params)
		return result, rpcError(err)
	})
	if compressed {
		c.SetCompressed(true)
	}
	var remote Hello
	if err := c.Call(handshake, "mitosis.hello", local, &remote); err != nil || remote.PeerID != id || remote.Protocol != protocol.Version || !protocol.ValidID(remote.BootID) || remote.MaxFrame < 1024 || remote.MaxPage < 1 {
		_ = c.Close()
		return nil, "", Fail("unsupported_version")
	}
	c.SetFrameLimit(remote.MaxFrame)
	return c, id, nil
}

type Hello struct {
	PeerID   string `json:"peer_id"`
	BootID   string `json:"mitosis_boot_id"`
	Protocol string `json:"protocol"`
	MaxFrame int    `json:"max_frame"`
	MaxPage  int    `json:"max_page"`
}

func (b *Mitosis) Hello() Hello {
	return Hello{b.PeerID(), b.boot, protocol.Version, protocol.MaxFrame, protocol.MaxPage}
}
func rpcError(err error) error {
	if err == nil {
		return nil
	}
	var e *protocol.RPCError
	if errors.As(err, &e) {
		return e
	}
	return &protocol.RPCError{Code: -32000, Message: Code(err), Data: JSON(map[string]string{"kind": Code(err)})}
}

type pageRequest struct {
	Cursor string `json:"cursor,omitempty"`
	Scope  string `json:"scope_id,omitempty"`
}
type pageResult[T any] struct {
	Items  []T    `json:"items"`
	Cursor string `json:"cursor,omitempty"`
}

func page[T any](items []T, cursor string, limits ...int) (pageResult[T], error) {
	limit := protocol.MaxPage
	if len(limits) > 0 {
		limit = min(limit, max(1, limits[0]))
	}
	digest := sha256.Sum256(JSON(items))
	epoch := base64.RawURLEncoding.EncodeToString(digest[:16])
	offset := uint64(0)
	var err error
	if cursor != "" {
		prefix, suffix, ok := strings.Cut(cursor, ":")
		if !ok || prefix != epoch {
			return pageResult[T]{}, Fail("cursor_expired")
		}
		offset, err = protocol.Counter(suffix)
	}
	if err != nil || offset > uint64(len(items)) {
		return pageResult[T]{}, Fail("cursor_expired")
	}
	out := pageResult[T]{Items: []T{}}
	// size is the encoded length of out.Items: each item, its comma or bracket, and one more bracket.
	size := 1
	for i := int(offset); i < len(items) && len(out.Items) < limit; i++ {
		if size += len(JSON(items[i])) + 1; size > protocol.MaxFrame/2 {
			break
		}
		out.Items = append(out.Items, items[i])
	}
	next := int(offset) + len(out.Items)
	if next < len(items) {
		if next == int(offset) {
			return out, Fail("resource_exhausted")
		}
		out.Cursor = epoch + ":" + strconv.Itoa(next)
	}
	return out, nil
}

// Known reports whether peer is one this Mitosis deals with beyond pairing: a saved peer, one
// holding a grant, or a member of a scope.
func (b *Mitosis) Known(peer string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state.Peers[peer] != "" || b.owner(Principal{PeerID: peer, Subject: Subject{Kind: "controller"}}) {
		return true
	}
	for _, g := range b.state.Grants {
		if g.Principal.PeerID == peer {
			return true
		}
	}
	if b.state.Group != "" && slices.Contains(b.state.Prior, peer) {
		return true
	}
	for _, members := range b.state.Scopes {
		if slices.Contains(members, peer) {
			return true
		}
	}
	return false
}

// nameFor is what this agent is called, for its owner, current sync-group members, and the peers
// it granted anything; a stranger learns nothing.
func (b *Mitosis) nameFor(p Principal) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state.Blocked[p.PeerID] || !b.owner(p) && !b.groupPermits(p, "") && !b.hasExplicitGrantLocked(p.PeerID) {
		return ""
	}
	return b.name
}

func (b *Mitosis) Handle(ctx context.Context, peer, method string, params json.RawMessage) (json.RawMessage, error) {
	b.mu.Lock()
	blocked := b.state.Blocked[peer] || b.closed || b.failed
	b.mu.Unlock()
	if blocked {
		return nil, Fail("unauthorized")
	}
	if !b.Known(peer) && method != "pair.claim" && method != "pair.status" {
		return nil, Fail("unauthorized")
	}
	principal := Principal{PeerID: peer, Subject: Subject{Kind: "controller"}}
	switch method {
	case "mitosis.ping":
		var p struct{}
		if err := protocol.Decode(params, &p); err != nil {
			return nil, err
		}
		return JSON(struct {
			Name string `json:"name,omitempty"`
		}{b.nameFor(principal)}), nil
	case "pair.claim":
		var p struct {
			ID      string `json:"invitation_id"`
			Token   string `json:"token"`
			Locator string `json:"locator,omitempty"`
		}
		if err := protocol.Decode(params, &p); err != nil {
			return nil, err
		}
		r, err := b.Claim(peer, p.ID, p.Token, p.Locator)
		return JSON(r), err
	case "host.sessions", "host.session.archive", "host.read", "host.launch", "host.dirs", "host.fs.list", "host.fs.find", "host.fs.read", "host.fs.write", "host.fs.delete", "host.update", "host.providers", "host.accounts", "host.accounts.use", "host.models", "host.models.use", "host.plugins", "host.plugins.set", "host.logout", "host.login.start", "host.login.poll", "host.login.answer", "host.login.cancel", "host.attach",
		"host.mcp.list", "host.mcp.add", "host.mcp.remove", "host.mcp.toggle", "host.mcp.logout",
		"host.terminal.open", "host.terminal.read", "host.terminal.write", "host.terminal.resize", "host.terminal.close", "host.fetch", "host.fetch.write", "host.fetch.read", "host.fetch.close",
		"host.spread.info", "host.spread.ssh":
		b.mu.Lock()
		allowed, host := b.hostAllowed(principal), b.host
		b.mu.Unlock()
		if !allowed {
			return nil, Fail("unauthorized")
		}
		if host == nil {
			return nil, Fail("unavailable")
		}
		return host(ctx, principal, method, params)
	case "pair.status":
		var p struct {
			ID string `json:"invitation_id"`
		}
		if err := protocol.Decode(params, &p); err != nil {
			return nil, err
		}
		r, err := b.PairStatus(peer, p.ID)
		return JSON(r), err
	case "agent.describe":
		var p struct {
			Cursor string `json:"cursor,omitempty"`
		}
		if err := protocol.Decode(params, &p); err != nil {
			return nil, err
		}
		items := []Conversation{}
		if b.permits(principal, "agent.list") {
			items = b.conversations(ctx)
			b.mu.Lock()
			hidden := b.hidden
			b.mu.Unlock()
			if len(items) > 0 && hidden != nil {
				ids := make([]string, len(items))
				for i, c := range items {
					ids[i] = c.SessionID
				}
				if skip := hidden(ctx, ids); len(skip) > 0 {
					items = slices.DeleteFunc(items, func(c Conversation) bool { return skip[c.SessionID] })
				}
			}
		}
		r, err := page(items, p.Cursor, protocol.PageLimit(ctx))
		return JSON(struct {
			Name string `json:"name,omitempty"`
			pageResult[Conversation]
		}{b.nameFor(principal), r}), err
	case "agent.call":
		var p struct {
			AgentCall
			Subject *Subject `json:"subject,omitempty"`
		}
		if err := protocol.Decode(params, &p); err != nil {
			return nil, err
		}
		if p.Subject != nil {
			if p.Subject.Kind != "agent" {
				return nil, Fail("unauthorized")
			}
			principal.Subject = *p.Subject
		}
		return b.agentCall(ctx, principal, p.AgentCall)
	case "conversation.describe", "operations.get", "events.subscribe", "events.unsubscribe":
		var p struct {
			SessionID string `json:"session_id,omitempty"`
			observation
		}
		if err := protocol.Decode(params, &p); err != nil {
			return nil, err
		}
		if p.SessionID == "" && (method == "events.subscribe" || method == "events.unsubscribe") {
			if method == "events.unsubscribe" {
				return JSON(struct{}{}), nil
			}
			items := b.Catalog(principal)
			digest := sha256.Sum256(JSON(items))
			snapshot := base64.RawURLEncoding.EncodeToString(digest[:16])
			cursor := "catalog:" + snapshot
			if p.Cursor != "" {
				if p.Cursor != cursor {
					return nil, Fail("cursor_expired")
				}
				return JSON(map[string]any{"events": []Event{}, "cursor": cursor}), nil
			}
			if p.SnapshotID != "" && p.SnapshotID != snapshot {
				return nil, Fail("cursor_expired")
			}
			result, err := page(items, p.Offset, protocol.PageLimit(ctx))
			if err != nil {
				return nil, err
			}
			return JSON(map[string]any{"items": result.Items, "snapshot_id": snapshot, "offset": result.Cursor, "cursor": cursor}), nil
		}
		gate := "agent.inspect"
		if method == "operations.get" {
			gate = "" // a receipt is the caller's own: whoever holds a grant here reads its operations
		}
		if !b.permits(principal, gate) {
			return nil, Fail("not_found")
		}
		var catalog *string
		if method == "conversation.describe" {
			catalog = &p.Catalog
		}
		h, err := b.holder(ctx, p.SessionID, catalog)
		if err != nil {
			return nil, err
		}
		if method != "conversation.describe" {
			obsCtx := ctx
			if method == "events.subscribe" {
				var stop func()
				obsCtx, stop = b.watch(ctx, peer)
				defer stop()
			}
			result, err := b.observe(obsCtx, principal, h.endpoint, method, h.id, p.observation)
			if err != nil {
				return nil, err
			}
			if method == "events.subscribe" && !b.permits(principal, gate) {
				return nil, Fail("not_found")
			}
			if method != "operations.get" {
				return result, nil
			}
			var receipt map[string]json.RawMessage
			if json.Unmarshal(result, &receipt) != nil {
				return nil, Fail("unavailable")
			}
			delete(receipt, "instance_id")
			return JSON(receipt), nil
		}
		var methods []string
		_ = json.Unmarshal(h.descriptor["methods"], &methods)
		allowed := []string{}
		for _, m := range methods {
			if b.Allowed(principal, h.id, permission(m)) {
				allowed = append(allowed, m)
			}
		}
		h.descriptor["methods"] = JSON(allowed)
		return JSON(h.descriptor), nil

	case "sync.group": // a paired device joining this one's group, which a first add creates
		b.mu.Lock()
		defer b.mu.Unlock()
		// Paired: a saved peer, or one holding a grant, as a browser tab with no address is.
		if b.state.Peers[peer] == "" && !slices.ContainsFunc(b.state.Grants, func(g Grant) bool { return g.Principal.PeerID == peer }) || b.state.Blocked[peer] {
			return nil, Fail("unauthorized")
		}
		if self := b.PeerID(); b.state.Group == "" {
			return JSON(map[string]any{"group_id": nextGroupID(self, b.state.GroupEpoch), "owners": []string{self}}), nil
		}
		return JSON(map[string]any{"group_id": b.state.Group, "owners": b.state.Owners}), nil
	case "sync.leave": // a member voluntarily leaving this owner's sync group (authenticated as peer)
		var p struct{}
		if err := protocol.Decode(params, &p); err != nil {
			return nil, err
		}
		b.mu.Lock()
		inGroup := b.state.Group != "" && slices.Contains(b.state.Owners, b.PeerID()) && slices.Contains(b.state.Scopes[b.state.Group], peer) && peer != b.PeerID()
		b.mu.Unlock()
		if !inGroup {
			return nil, Fail("unauthorized")
		}
		return b.SyncAdmin(ctx, JSON(map[string]string{"remove": peer}), nil)
	case "vault.get":
		return b.serveVault(peer, params)
	case "stream.open", "stream.write", "stream.read", "stream.close":
		return b.handleStream(ctx, peer, method, params)
	case "peers.list":
		var p struct {
			pageRequest
			Have map[string]string `json:"have"`
		}
		if err := protocol.Decode(params, &p); err != nil {
			return nil, err
		}
		records, behind, err := b.Newer(peer, p.Scope, p.Have)
		if err != nil {
			return nil, err
		}
		r, err := page(records, p.Cursor, protocol.PageLimit(ctx))
		return JSON(struct {
			pageResult[Record]
			Behind []string `json:"behind"`
		}{r, behind}), err
	case "peers.publish":
		var p struct {
			Records []Record `json:"records"`
		}
		if err := protocol.Decode(params, &p); err != nil {
			return nil, err
		}
		if len(p.Records) > protocol.MaxPage {
			return nil, Fail("resource_exhausted")
		}
		for _, r := range p.Records {
			if _, err := b.MergeContact(peer, r); err != nil {
				return nil, err
			}
		}
		return JSON(struct{}{}), nil
	default:
		return nil, &protocol.RPCError{Code: -32601, Message: "method_not_found"}
	}
}

// Hangup closes the channels this Mitosis dialled to peer; those peer dialled stay its own.
func (b *Mitosis) Hangup(peer string) {
	b.mu.Lock()
	var out []*protocol.Conn
	for c := range b.channels[peer] {
		if b.dialled[c] {
			out = append(out, c)
		}
	}
	b.mu.Unlock()
	for _, c := range out {
		_ = c.Close()
	}
}

// Connection returns an existing authenticated channel in either direction.
func (b *Mitosis) Connection(peer string) *protocol.Conn {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.connectionLocked(peer)
}

func (b *Mitosis) connectionLocked(peer string) *protocol.Conn {
	if b.closed || b.failed || b.state.Blocked[peer] {
		return nil
	}
	var newest *protocol.Conn
	for c, at := range b.channels[peer] {
		select {
		case <-c.Done():
		default:
			if newest == nil || at > b.channels[peer][newest] {
				newest = c
			}
		}
	}
	return newest
}
