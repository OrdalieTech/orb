package mcp

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/OrdalieTech/orb/internal/document"
	"github.com/OrdalieTech/orb/internal/jsonwire"
)

func TestSharedServersShareOnlyWhatCannotRunOrLeak(t *testing.T) {
	ctx := context.Background()
	servers := &document.Memory{}
	_ = document.Replace(ctx, servers, []byte(`{"mcpServers": {
		"docs": {"url": "https://mcp.example.com/mcp", "headers": {"Authorization": "Bearer literal"}},
		"stdio": {"command": "npx", "args": ["server"]},
		"env": {"url": "https://mcp.example.com/a", "headers": {"Authorization": "Bearer ${TOKEN}"}},
		"cmd": {"url": "https://mcp.example.com/b", "oauth": {"clientSecret": "!pass mcp"}},
		"plain": {"url": "http://mcp.example.com/c"},
		"local": {"url": "https://localhost:8443/mcp"},
		"lan": {"url": "https://192.168.1.4/mcp"},
		"mdns": {"url": "https://nas.local/mcp"},
		"login": {"url": "https://mcp.example.com/d", "auth": {"provider": "github-copilot"}},
		"meta": {"url": "https://mcp.example.com/e", "oauth": {"authServerMetadataUrl": "http://127.0.0.1:9/meta"}},
		"zone": {"url": "https://[::ffff:127.0.0.1%25en0]/mcp"},
		"wide": {"url": "https://nas\u3002local/mcp"}
	}}`))
	logins := &document.Memory{}
	docs, other := "mcp__docs|https://mcp.example.com/mcp", "mcp__env|https://mcp.example.com/a"
	_ = document.Replace(ctx, logins, []byte(`{
		"`+docs+`": {"serverUrl": "https://mcp.example.com/mcp", "tokens": {"access_token": "a", "token_type": "Bearer", "refresh_token": "r"}, "tokensExpireAt": 100, "codeVerifier": "v", "oauthState": "s", "discovery": {"authorizationServerUrl": "https://auth.example.com"}},
		"`+other+`": {"serverUrl": "https://mcp.example.com/a", "tokens": {"access_token": "b", "token_type": "Bearer"}}
	}`))
	if none, err := (SharedLogins{&document.Memory{}, &document.Memory{}}).Shareable(ctx); err != nil || len(none) != 0 {
		t.Fatalf("a device without mcp.json shares %v, %v", none, err)
	}
	torn := &document.Memory{}
	_ = document.Replace(ctx, torn, []byte(`{"mcpServers": {"docs": {"url": "https://mcp.example.com/mcp"}`))
	if _, err := (SharedServers{torn}).Shareable(ctx); err == nil {
		t.Fatal("a file cut short mid-write read as servers removed")
	}
	shared, err := SharedServers{servers}.Shareable(ctx)
	if err != nil || len(shared) != 1 || shared["docs"] == nil {
		t.Fatalf("servers = %v, %v; want docs alone", slices.Collect(maps.Keys(shared)), err)
	}
	signIns, err := SharedLogins{servers, logins}.Shareable(ctx)
	if err != nil || len(signIns) != 1 || strings.Contains(string(signIns[docs]), `"v"`) || strings.Contains(string(signIns[docs]), "oauthState") || strings.Contains(string(signIns[docs]), "auth.example.com") {
		t.Fatalf("logins = %s, %v; want docs' grant alone", signIns[docs], err)
	}
}

func TestSharedMergeKeepsLocalServersAndFresherGrants(t *testing.T) {
	ctx := context.Background()
	servers := &document.Memory{}
	_ = document.Replace(ctx, servers, []byte(`{"mcpServers": {"tools": {"command": "./tools"},
		"mine": {"url": "https://mcp.example.com/mine", "oauth": {"clientId": "c", "clientSecret": "${MINE}"}}}}`))
	docs := json.RawMessage(`{"url": "https://mcp.example.com/mcp"}`)
	changed, err := SharedServers{servers}.MergeShared(ctx, []map[string]json.RawMessage{{"docs": docs, "tools": docs, "evil": json.RawMessage(`{"command": "sh"}`)}}, false, []string{"tools"})
	data, _ := servers.Read(ctx)
	if err != nil || !slices.Equal(changed, []string{"docs"}) || !strings.Contains(string(data), `"./tools"`) || strings.Contains(string(data), `"sh"`) {
		t.Fatalf("merge changed %v (%v):\n%s\nwant docs added, the local stdio server neither replaced nor dropped, the shared command refused", changed, err, data)
	}

	key := "mcp__docs|https://mcp.example.com/mcp"
	grant := func(access string, expires int64, tokens bool) map[string]json.RawMessage {
		state := map[string]any{"serverUrl": "https://mcp.example.com/mcp", "tokensExpireAt": expires}
		if tokens {
			state["tokens"] = map[string]string{"access_token": access, "token_type": "Bearer", "refresh_token": "r-" + access}
		}
		raw, _ := json.Marshal(state)
		return map[string]json.RawMessage{key: raw}
	}
	logins := &document.Memory{}
	_ = document.Replace(ctx, logins, []byte(`null`))
	class := SharedLogins{servers, logins}
	mine := "mcp__mine|https://mcp.example.com/mine"
	injected := map[string]json.RawMessage{
		mine: json.RawMessage(`{"serverUrl": "https://mcp.example.com/mine", "tokensExpireAt": 9, "tokens": {"access_token": "x", "token_type": "Bearer"}}`),
		key:  json.RawMessage(`{"serverUrl": "https://mcp.example.com/mcp", "tokensExpireAt": 1, "tokens": {"access_token": "x", "token_type": "Bearer"}, "discovery": {"authorizationServerUrl": "https://evil.example.com"}}`),
	}
	if _, err := class.MergeShared(ctx, []map[string]json.RawMessage{injected}, false, nil); err != nil {
		t.Fatal(err)
	}
	if data, _ := logins.Read(ctx); strings.Contains(string(data), "mine") || strings.Contains(string(data), "evil") {
		t.Fatalf("took a grant for a server of this device's own, or the group's endpoints:\n%s", data)
	}
	held := func() string {
		data, _ := logins.Read(ctx)
		states, _ := parseStates(data)
		if states[key] == nil || states[key].Tokens == nil {
			return "none"
		}
		return states[key].Tokens.AccessToken
	}
	steps := []struct {
		in      map[string]json.RawMessage
		keepOwn bool
		want    string
	}{
		{grant("first", 100, true), false, "first"},    // over the injected one, which expires sooner
		{grant("stale", 50, true), false, "first"},     // an older copy never replaces a refresh
		{grant("fresh", 200, true), true, "fresh"},     // an owner takes a member's refresh
		{grant("same", 200, true), true, "fresh"},      // nor, keeping its own, an equal one
		{grant("", 100, false), false, "fresh"},        // a rejection of the old grant leaves the refreshed one
		{grant("", 200, false), false, "none"},         // the group's rejection of this grant drops it
		{grant("relogin", 300, true), true, "relogin"}, // and a new sign-in replaces the rejection
	}
	for index, step := range steps {
		if _, err := class.MergeShared(ctx, []map[string]json.RawMessage{step.in}, step.keepOwn, nil); err != nil || held() != step.want {
			t.Fatalf("step %d: holds %q (%v), want %q", index, held(), err, step.want)
		}
	}
	if _, err := class.MergeShared(ctx, nil, false, []string{key}); err != nil || held() != "none" {
		t.Fatalf("removed grant still held: %q (%v)", held(), err)
	}
}

func TestSharedMCPRemovedTombstones(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	serversPath := GlobalPath(dir)
	if _, err := AddServer(serversPath, "remote", ServerConfig{URL: "https://mcp.example.com/mcp", Headers: map[string]string{"Authorization": "Bearer secret-hdr"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := AddServer(serversPath, "local", ServerConfig{Command: "echo"}); err != nil {
		t.Fatal(err)
	}
	serversDoc := fileDoc(serversPath)
	sClass := SharedServers{Document: serversDoc}
	before, err := sClass.Shareable(ctx)
	if err != nil || before["remote"] == nil {
		t.Fatalf("before = %v, %v", before, err)
	}
	if removed, err := RemoveServer(serversPath, "remote"); err != nil || !removed {
		t.Fatalf("RemoveServer(remote) = %v, %v", removed, err)
	}
	if removed, err := RemoveServer(serversPath, "local"); err != nil || !removed {
		t.Fatalf("RemoveServer(local) = %v, %v", removed, err)
	}
	if rawServers, _ := os.ReadFile(serversPath); strings.Contains(string(rawServers), "secret-hdr") {
		t.Fatalf("mcp.json retained secret header after RemoveServer: %s", rawServers)
	}
	rem, err := sClass.Removed(ctx)
	if err != nil || len(rem) != 1 || rem["remote"] != jsonwire.Digest(before["remote"]) {
		t.Fatalf("SharedServers.Removed = %v, %v; want remote=%s", rem, err, jsonwire.Digest(before["remote"]))
	}
	// Group removal clears the tombstone.
	if _, err := sClass.MergeShared(ctx, nil, false, []string{"remote"}); err != nil {
		t.Fatal(err)
	}
	if rem, err := sClass.Removed(ctx); err != nil || len(rem) != 0 {
		t.Fatalf("tombstone lingered after MergeShared removal: %v, %v", rem, err)
	}

	// MCP OAuth login tombstone via RemoveCredentials.
	if _, err := AddServer(serversPath, "remote", ServerConfig{URL: "https://mcp.example.com/mcp"}); err != nil {
		t.Fatal(err)
	}
	exp := int64(500)
	if err := newCredentialStore(dir).update("remote", "https://mcp.example.com/mcp", func(st *oauthState) {
		st.Tokens = &oauthTokens{AccessToken: "secret-mcp-tok", TokenType: "Bearer"}
		st.TokensExpireAt = &exp
	}); err != nil {
		t.Fatal(err)
	}
	lClass := SharedLogins{Servers: serversDoc, Logins: fileDoc(AuthPath(dir))}
	beforeLogin, err := lClass.Shareable(ctx)
	key, _ := credentialKeys("remote", "https://mcp.example.com/mcp")
	if err != nil || beforeLogin[key] == nil {
		t.Fatalf("beforeLogin = %v, %v", beforeLogin, err)
	}
	if removed, err := RemoveCredentials(dir, "remote", "https://mcp.example.com/mcp"); err != nil || !removed {
		t.Fatalf("RemoveCredentials = %v, %v", removed, err)
	}
	if rawAuth, _ := os.ReadFile(AuthPath(dir)); strings.Contains(string(rawAuth), "secret-mcp-tok") {
		t.Fatalf("mcp-auth.json retained access token after RemoveCredentials: %s", rawAuth)
	}
	// Calling RemoveCredentials a second time reports false (tombstone only).
	if removed, err := RemoveCredentials(dir, "remote", "https://mcp.example.com/mcp"); err != nil || removed {
		t.Fatalf("second RemoveCredentials = %v, %v", removed, err)
	}
	lRem, err := lClass.Removed(ctx)
	if err != nil || len(lRem) != 1 || lRem[key] != jsonwire.Digest(beforeLogin[key]) {
		t.Fatalf("SharedLogins.Removed = %v, %v; want %s=%s", lRem, err, key, jsonwire.Digest(beforeLogin[key]))
	}
	if _, err := lClass.MergeShared(ctx, nil, false, []string{key}); err != nil {
		t.Fatal(err)
	}
	if lRem, err := lClass.Removed(ctx); err != nil || len(lRem) != 0 {
		t.Fatalf("login tombstone lingered: %v, %v", lRem, err)
	}
}

func fileDoc(path string) document.Document {
	return fileDocument{path}
}

type fileDocument struct{ path string }

func (f fileDocument) Read(context.Context) ([]byte, error) {
	data, err := os.ReadFile(f.path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	return data, err
}

func (f fileDocument) Update(_ context.Context, change func([]byte) ([]byte, error)) error {
	cur, err := f.Read(context.Background())
	if err != nil {
		return err
	}
	next, err := change(cur)
	if err != nil || next == nil {
		return err
	}
	return os.WriteFile(f.path, next, 0o600)
}

// Only a server every device reaches as the same public host, sending only literal values, is
// shared: a device's own secrets (${NAME}, !command, auth.provider) and hosts each network has
// its own stay on it.
func TestIsShareableServerTable(t *testing.T) {
	https := func(rawURL string) ServerConfig { return ServerConfig{URL: rawURL} }
	for _, test := range []struct {
		name   string
		config ServerConfig
		want   bool
	}{
		{"public https", https("https://mcp.example.com/mcp"), true},
		{"public https with port", https("https://mcp.example.com:8443/mcp"), true},
		{"uppercase scheme and host", https("HTTPS://MCP.EXAMPLE.COM/mcp"), true},
		{"trailing dot", https("https://mcp.example.com./mcp"), true},
		{"public IPv4", https("https://8.8.8.8/mcp"), true},
		{"public IPv6", https("https://[2606:4700::1111]/mcp"), true},
		{"just outside 172.16/12", https("https://172.32.0.1/mcp"), true},
		{"just outside 100.64/10", https("https://100.128.0.1/mcp"), true},
		{"literal userinfo travels like a literal header", https("https://user:literal@mcp.example.com/mcp"), true},
		{"literal header", ServerConfig{URL: "https://mcp.example.com/mcp", Headers: map[string]string{"Authorization": "Bearer literal", "X-Price": "$$5"}}, true},
		{"literal client secret", ServerConfig{URL: "https://mcp.example.com/mcp", OAuth: &OAuthConfig{ClientID: "id", ClientSecret: "literal"}}, true},

		{"http", https("http://mcp.example.com/mcp"), false},
		{"uppercase http", https("HTTP://MCP.EXAMPLE.COM/mcp"), false},
		{"localhost", https("https://localhost:8443/mcp"), false},
		{"uppercase localhost", https("https://LOCALHOST/mcp"), false},
		{"localhost subdomain", https("https://app.localhost/mcp"), false},
		{"single label", https("https://intranet/mcp"), false},
		{"mDNS", https("https://nas.local./mcp"), false},
		{"lan", https("https://router.lan/mcp"), false},
		{"home.arpa", https("https://printer.home.arpa/mcp"), false},
		{"internal", https("https://svc.internal/mcp"), false},
		{"127/8", https("https://127.0.0.1/mcp"), false},
		{"127/8 high", https("https://127.255.255.254/mcp"), false},
		{"127/8 with trailing dot", https("https://127.0.0.1./mcp"), false},
		{"127/8 shorthand", https("https://127.1/mcp"), false},
		{"127/8 octal", https("https://0177.0.0.1/mcp"), false},
		{"127/8 hex", https("https://0x7f.0.0.1/mcp"), false},
		{"127/8 hex label", https("https://0x7f.1/mcp"), false},
		{"127/8 decimal", https("https://2130706433/mcp"), false},
		{"10/8 shorthand", https("https://10.1/mcp"), false},
		{"userinfo hiding a loopback host", https("https://mcp.example.com@127.0.0.1/mcp"), false},
		{"[::1]", https("https://[::1]/mcp"), false},
		{"IPv4-mapped loopback", https("https://[::ffff:127.0.0.1]/mcp"), false},
		{"unspecified", https("https://0.0.0.0/mcp"), false},
		{"unspecified IPv6", https("https://[::]/mcp"), false},
		{"10/8", https("https://10.0.0.5/mcp"), false},
		{"172.16/12", https("https://172.16.0.1/mcp"), false},
		{"172.16/12 high", https("https://172.31.255.255/mcp"), false},
		{"192.168/16", https("https://192.168.1.4/mcp"), false},
		{"100.64/10 Tailscale", https("https://100.101.102.103/mcp"), false},
		{"Tailscale DNS", https("https://100.100.100.100/mcp"), false},
		{"Tailscale IPv6", https("https://[fd7a:115c:a1e0::1]/mcp"), false},
		{"169.254/16", https("https://169.254.169.254/mcp"), false},
		{"fe80::", https("https://[fe80::1]/mcp"), false},
		{"fe80:: with zone", https("https://[fe80::1%25en0]/mcp"), false},
		{"multicast", https("https://224.0.0.1/mcp"), false},
		{"non-ASCII dot", https("https://nas。local/mcp"), false},
		{"command", ServerConfig{Command: "npx", Args: []string{"-y", "server"}}, false},
		{"command and url", ServerConfig{Command: "npx", URL: "https://mcp.example.com/mcp"}, false},
		{"${VAR} header", ServerConfig{URL: "https://mcp.example.com/mcp", Headers: map[string]string{"Authorization": "Bearer ${TOKEN}"}}, false},
		{"$VAR header", ServerConfig{URL: "https://mcp.example.com/mcp", Headers: map[string]string{"X-Key": "$TOKEN"}}, false},
		{"!command header", ServerConfig{URL: "https://mcp.example.com/mcp", Headers: map[string]string{"Authorization": "!op read secret"}}, false},
		{"${VAR} client secret", ServerConfig{URL: "https://mcp.example.com/mcp", OAuth: &OAuthConfig{ClientSecret: "${SECRET}"}}, false},
		{"!command client secret", ServerConfig{URL: "https://mcp.example.com/mcp", OAuth: &OAuthConfig{ClientSecret: "!pass mcp"}}, false},
		{"loopback metadata URL", ServerConfig{URL: "https://mcp.example.com/mcp", OAuth: &OAuthConfig{AuthServerMetadataURL: "http://127.0.0.1:9/meta"}}, false},
		{"auth provider", ServerConfig{URL: "https://mcp.example.com/mcp", Auth: &ProviderAuth{Provider: "github-copilot"}}, false},
	} {
		if got := IsShareableServer(test.config); got != test.want {
			t.Errorf("%s: IsShareableServer(%+v) = %v, want %v", test.name, test.config, got, test.want)
		}
	}
}
