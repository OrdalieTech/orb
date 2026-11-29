package mcp

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadMergesProjectOverGlobalOnlyWhenTrusted(t *testing.T) {
	agentDir, cwd := t.TempDir(), t.TempDir()
	writeConfig(t, GlobalPath(agentDir), "\ufeff"+`{"mcpServers":{
		"docs":{"url":"https://example.com/mcp","description":"Docs"},
		"files":{"command":"files","enabled":false},
		"bad name":{"command":"x"},
		"broken":{"url":"ftp://example.com"}
	}}`)
	writeConfig(t, ProjectPath(cwd), `{"mcpServers":{"docs":{"command":"local-docs"},"keyed":{"url":"https://example.com","auth":{"provider":"anthropic"}}}}`)

	entries, problems := Load(agentDir, cwd, false)
	if len(entries) != 2 || entries[0].Name != "docs" || entries[0].Config.URL == "" || entries[1].Config.IsEnabled() {
		t.Fatalf("untrusted entries = %#v", entries)
	}
	if len(problems) != 2 || !strings.Contains(problems[0], `invalid server name "bad name"`) || !strings.Contains(problems[1], "http or https") {
		t.Fatalf("problems = %q", problems)
	}

	entries, problems = Load(agentDir, cwd, true)
	if entries[0].Name != "docs" || entries[0].Config.Command != "local-docs" || entries[0].Scope != "project" {
		t.Fatalf("project entry did not replace the global one: %#v", entries[0])
	}
	if len(problems) != 3 || !strings.Contains(problems[2], "auth is only allowed in the global mcp.json") {
		t.Fatalf("problems = %q", problems)
	}
}

func TestLoadRejectsServersSharingANamespace(t *testing.T) {
	agentDir := t.TempDir()
	writeConfig(t, GlobalPath(agentDir), `{"mcpServers":{"my-server":{"command":"a"},"my_server":{"command":"b"}}}`)
	entries, problems := Load(agentDir, t.TempDir(), false)
	if len(entries) != 1 || len(problems) != 1 || !strings.Contains(problems[0], `"my_server" conflicts with "my-server"`) {
		t.Fatalf("entries = %#v, problems = %q", entries, problems)
	}
}

func TestAddAndRemoveServerKeepOtherContent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	writeConfig(t, path, "{\n    \"other\": true,\n    \"mcpServers\": {\"a\": {\"command\": \"a\", \"custom\": 1}}\n}\n")
	if replaced, err := AddServer(path, "b", ServerConfig{URL: "https://example.com"}); err != nil || replaced {
		t.Fatalf("add: %v, replaced %v", err, replaced)
	}
	if replaced, err := AddServer(path, "b", ServerConfig{URL: "https://example.org"}); err != nil || !replaced {
		t.Fatalf("replace: %v, replaced %v", err, replaced)
	}
	if removed, err := RemoveServer(path, "missing"); err != nil || removed {
		t.Fatalf("remove missing: %v, %v", err, removed)
	}
	data, _ := os.ReadFile(path)
	want := "{\n    \"other\": true,\n    \"mcpServers\": {\n        \"a\": {\n            \"command\": \"a\",\n            \"custom\": 1\n        },\n        \"b\": {\n            \"url\": \"https://example.org\"\n        }\n    }\n}\n"
	if string(data) != want {
		t.Fatalf("file =\n%s", data)
	}
	if removed, err := RemoveServer(path, "b"); err != nil || !removed {
		t.Fatalf("remove: %v, %v", err, removed)
	}
}

func TestProjectConfigDoesNotReadOrWritePi(t *testing.T) {
	agentDir, cwd := t.TempDir(), t.TempDir()
	piPath := filepath.Join(cwd, ".pi", "mcp.json")
	sentinel := `{"mcpServers":{"pi-only":{"command":"pi-only"}}}`
	writeConfig(t, piPath, sentinel)
	entries, problems := Load(agentDir, cwd, true)
	if len(entries) != 0 || len(problems) != 0 {
		t.Fatalf("Pi MCP config discovered: %v, %v", entries, problems)
	}
	if _, err := AddServer(ProjectPath(cwd), "orb-only", ServerConfig{Command: "orb-only"}); err != nil {
		t.Fatal(err)
	}
	if got, want := ProjectPath(cwd), filepath.Join(cwd, ".orb", "mcp.json"); got != want {
		t.Fatalf("MCP path = %q, want %q", got, want)
	}
	if got, err := os.ReadFile(piPath); err != nil || string(got) != sentinel {
		t.Fatalf("Pi MCP config changed: %q, %v", got, err)
	}
	entries, problems = Load(agentDir, cwd, true)
	if len(entries) != 1 || entries[0].Name != "orb-only" || len(problems) != 0 {
		t.Fatalf("Orb MCP config = %v, %v", entries, problems)
	}
}

func TestSetServerEnabledAndHelpers(t *testing.T) {
	agentDir := t.TempDir()
	path := GlobalPath(agentDir)
	if found, err := SetServerEnabled(path, "missing", false); err != nil || found {
		t.Fatalf("missing file: found=%v err=%v", found, err)
	}
	if _, err := AddServer(path, "sentry", ServerConfig{URL: "https://mcp.sentry.dev/mcp"}); err != nil {
		t.Fatal(err)
	}
	// Disable sets "enabled": false.
	if found, err := SetServerEnabled(path, "sentry", false); err != nil || !found {
		t.Fatalf("disable: found=%v err=%v", found, err)
	}
	entries, problems := Load(agentDir, "", false)
	if len(problems) != 0 || len(entries) != 1 || entries[0].Config.IsEnabled() {
		t.Fatalf("after disable: entries=%+v problems=%v", entries, problems)
	}
	// Re-enable removes "enabled" to keep config clean.
	if found, err := SetServerEnabled(path, "sentry", true); err != nil || !found {
		t.Fatalf("enable: found=%v err=%v", found, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"enabled"`) || strings.Contains(string(data), `"disabled"`) {
		t.Fatalf("expected clean config after re-enable, got:\n%s", data)
	}
	entries, problems = Load(agentDir, "", false)
	if len(problems) != 0 || len(entries) != 1 || !entries[0].Config.IsEnabled() {
		t.Fatalf("after enable: entries=%+v problems=%v", entries, problems)
	}

	// IsShareableServer checks.
	if !IsShareableServer(ServerConfig{URL: "https://mcp.sentry.dev/mcp"}) {
		t.Fatal("public HTTPS server should be shareable")
	}
	if IsShareableServer(ServerConfig{Command: "npx", Args: []string{"-y", "server"}}) {
		t.Fatal("stdio server should not be shareable")
	}
	if IsShareableServer(ServerConfig{URL: "https://127.0.0.1/mcp"}) {
		t.Fatal("loopback server should not be shareable")
	}
	if IsShareableServer(ServerConfig{URL: "https://mcp.sentry.dev/mcp", Headers: map[string]string{"Authorization": "Bearer ${TOKEN}"}}) {
		t.Fatal("env-var header server should not be shareable")
	}

	// HasStoredCredentials checks.
	if HasStoredCredentials(agentDir, "sentry", "https://mcp.sentry.dev/mcp") {
		t.Fatal("expected no stored credentials initially")
	}
	if err := newCredentialStore(agentDir).update("sentry", "https://mcp.sentry.dev/mcp", func(s *oauthState) {
		s.Tokens = &oauthTokens{AccessToken: "tok_123"}
	}); err != nil {
		t.Fatal(err)
	}
	if !HasStoredCredentials(agentDir, "sentry", "https://mcp.sentry.dev/mcp") {
		t.Fatal("expected stored credentials after update")
	}
	if _, err := RemoveCredentials(agentDir, "sentry", "https://mcp.sentry.dev/mcp"); err != nil {
		t.Fatal(err)
	}
	if HasStoredCredentials(agentDir, "sentry", "https://mcp.sentry.dev/mcp") {
		t.Fatal("expected no stored credentials after remove")
	}
}

// Toggling a server rewrites only its enabled member: fields Orb does not know, the order of
// members and servers, the file's other content and its indentation stay as written.
func TestSetServerEnabledKeepsUnknownFieldsAndOrder(t *testing.T) {
	path := GlobalPath(t.TempDir())
	original := "{\n\t\"$schema\": \"https://example.com/mcp.schema.json\",\n\t\"mcpServers\": {\n" +
		"\t\t\"zeta\": {\"url\": \"https://zeta.example.com/mcp\", \"x-team\": {\"owner\": \"ops\", \"tags\": [2, 1]}, \"disabled\": true, \"description\": \"Z\"},\n" +
		"\t\t\"alpha\": {\"command\": \"alpha-server\", \"args\": [\"--b\", \"--a\"], \"x-note\": null}\n" +
		"\t},\n\t\"x-after\": 1\n}\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		enabled bool
		zeta    string
	}{
		{false, `{"url":"https://zeta.example.com/mcp","x-team":{"owner":"ops","tags":[2,1]},"description":"Z","enabled":false}`},
		{false, `{"url":"https://zeta.example.com/mcp","x-team":{"owner":"ops","tags":[2,1]},"description":"Z","enabled":false}`},
		{true, `{"url":"https://zeta.example.com/mcp","x-team":{"owner":"ops","tags":[2,1]},"description":"Z"}`},
	} {
		if found, err := SetServerEnabled(path, "zeta", step.enabled); err != nil || !found {
			t.Fatalf("SetServerEnabled(%v) = %v, %v", step.enabled, found, err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, data); err != nil {
			t.Fatal(err)
		}
		want := `{"$schema":"https://example.com/mcp.schema.json","mcpServers":{"zeta":` + step.zeta + `,"alpha":{"command":"alpha-server","args":["--b","--a"],"x-note":null}},"x-after":1}`
		if compact.String() != want {
			t.Fatalf("enabled=%v:\n got %s\nwant %s", step.enabled, compact.String(), want)
		}
		if !strings.Contains(string(data), "\n\t\"mcpServers\"") {
			t.Fatalf("indentation not kept:\n%s", data)
		}
	}
	if found, err := SetServerEnabled(path, "ghost", false); err != nil || found {
		t.Fatalf("unknown server: %v, %v", found, err)
	}
}

// HasStoredCredentials only reads mcp-auth.json: no lock, no migration of a legacy entry, no file
// created, whatever it finds.
func TestHasStoredCredentialsNeverWrites(t *testing.T) {
	agentDir := t.TempDir()
	if HasStoredCredentials(agentDir, "docs", "https://docs.example.com/mcp") {
		t.Fatal("credentials without mcp-auth.json")
	}
	if entries, _ := os.ReadDir(agentDir); len(entries) != 0 {
		t.Fatalf("a read created %v", entries)
	}
	legacy := `{"https://docs.example.com/mcp":{"serverUrl":"https://docs.example.com/mcp","tokens":{"access_token":"a","token_type":"Bearer"}},` +
		`"mcp__pending|https://pending.example.com/mcp":{"serverUrl":"https://pending.example.com/mcp","codeVerifier":"v","oauthState":"s"},` +
		`"mcp__moved|https://moved.example.com/mcp":{"serverUrl":"https://other.example.com/mcp","tokens":{"access_token":"b","token_type":"Bearer"}}}`
	if err := os.WriteFile(AuthPath(agentDir), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(AuthPath(agentDir))
	for _, test := range []struct {
		name, url string
		want      bool
	}{
		{"docs", "https://DOCS.example.com/mcp", true},
		{"pending", "https://pending.example.com/mcp", false},
		{"moved", "https://moved.example.com/mcp", false},
		{"docs", "", false},
	} {
		if got := HasStoredCredentials(agentDir, test.name, test.url); got != test.want {
			t.Errorf("HasStoredCredentials(%s, %s) = %v", test.name, test.url, got)
		}
	}
	if data, _ := os.ReadFile(AuthPath(agentDir)); string(data) != legacy {
		t.Fatalf("mcp-auth.json changed:\n%s", data)
	}
	after, _ := os.Stat(AuthPath(agentDir))
	if entries, _ := os.ReadDir(agentDir); len(entries) != 1 || !after.ModTime().Equal(before.ModTime()) {
		t.Fatalf("a read touched the agent directory: %v", entries)
	}
}
