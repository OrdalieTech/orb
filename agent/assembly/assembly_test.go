package assembly_test

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent/assembly"
	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	"github.com/OrdalieTech/orb/internal/document"
	"github.com/OrdalieTech/orb/plugins/wake"
)

func newTestSettings(t *testing.T, settingsJSON string) (*config.SettingsManager, string, string) {
	t.Helper()
	root := t.TempDir()
	agentDir := filepath.Join(root, "agent")
	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if settingsJSON != "" {
		if err := os.WriteFile(filepath.Join(agentDir, "settings.json"), []byte(settingsJSON), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	settings, err := config.NewSettingsManager(root, config.WithAgentDir(agentDir))
	if err != nil {
		t.Fatal(err)
	}
	return settings, root, agentDir
}

func noopFactory(extensions.API) error { return nil }

func compiled(names ...string) []extensions.CompiledExtension {
	entries := make([]extensions.CompiledExtension, 0, len(names))
	for _, name := range names {
		entries = append(entries, extensions.CompiledExtension{Name: name, Factory: noopFactory, DefaultEnabled: true})
	}
	return entries
}

func rowIDs(rows []assembly.Row) []string {
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids
}

func TestRowsEnumerateInBootOrder(t *testing.T) {
	settings, root, agentDir := newTestSettings(t, "")
	rows := assembly.Rows(assembly.Options{
		CWD: root, AgentDir: agentDir, Settings: settings,
		Compiled: compiled("alpha", "beta"), MCP: true,
	})
	want := []string{"alpha", "beta", "plugin-control", "tasks", "titles", "questions", "websearch", "subagents", "jobs", "activity", "permissions", "memory", "claude-sessions", "antigravity", "provider-usage", "mitosis", "wake", "persistent", "tool-search", "mcp"}
	got := rowIDs(rows)
	if len(got) != len(want) {
		t.Fatalf("row ids = %v, want %v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("row ids = %v, want %v", got, want)
		}
	}
}

func TestRowsIncludeMCP(t *testing.T) {
	settings, root, agentDir := newTestSettings(t, "")
	rows := assembly.Rows(assembly.Options{
		CWD: root, AgentDir: agentDir, Settings: settings, MCP: true,
	})
	last := rows[len(rows)-1]
	if last.ID != "mcp" || last.Source != assembly.SourceMCP || !last.Hidden || !last.DefaultEnabled {
		t.Fatalf("mcp row = %+v", last)
	}
	// Metadata-only assemblies must not touch MCP configuration.
	rows = assembly.Rows(assembly.Options{CWD: root, AgentDir: agentDir, Settings: settings, MCP: false})
	if got := rowIDs(rows); got[len(got)-1] == "mcp" {
		t.Fatalf("MCP row present with MCP disabled: %v", got)
	}
}

func TestResolvePrecedence(t *testing.T) {
	settings, _, _ := newTestSettings(t, `{
		"goExtensions": {"alpha": false, "plugin-control": false},
		"plugins": {"tasks": true}
	}`)
	rows := []assembly.Row{
		{ID: "alpha", Source: assembly.SourceCompiled, DefaultEnabled: true, Factory: noopFactory},
		{ID: "plugin-control", Source: assembly.SourcePlugin, Hidden: true, DefaultEnabled: true, Factory: noopFactory},
		{ID: "tasks", Source: assembly.SourcePlugin, Factory: noopFactory},
		{ID: "websearch", Source: assembly.SourcePlugin, Factory: noopFactory},
		{ID: "mcp", Source: assembly.SourceMCP, Hidden: true, DefaultEnabled: true, Factory: noopFactory},
	}
	resolved := assembly.Resolve(rows, settings, false)
	expect := map[string]struct {
		enabled   bool
		decidedBy string
	}{
		"alpha":          {false, "goExtensions"},
		"plugin-control": {true, "always"},
		"tasks":          {true, "plugins"},
		"websearch":      {false, "default"},
		"mcp":            {true, "default"},
	}
	for _, entry := range resolved {
		want := expect[entry.ID]
		if entry.Enabled != want.enabled || entry.DecidedBy != want.decidedBy {
			t.Errorf("%s = enabled:%v decidedBy:%s, want enabled:%v decidedBy:%s",
				entry.ID, entry.Enabled, entry.DecidedBy, want.enabled, want.decidedBy)
		}
	}
	for _, entry := range assembly.Resolve(rows, settings, true) {
		if entry.Enabled || entry.DecidedBy != "--no-extensions" {
			t.Errorf("disableAll left %s enabled:%v decidedBy:%s", entry.ID, entry.Enabled, entry.DecidedBy)
		}
	}
}

func TestLoadPreservesLoadCompiledSemantics(t *testing.T) {
	settings, root, agentDir := newTestSettings(t, `{"plugins":{"tasks":true}}`)
	rows := assembly.Rows(assembly.Options{
		CWD: root, AgentDir: agentDir, Settings: settings, Compiled: compiled("alpha"),
	})
	registry, loadErrors := assembly.Load(root, assembly.Resolve(rows, settings, false))
	if len(loadErrors) != 0 {
		t.Fatalf("load errors = %v", loadErrors)
	}
	if registry == nil || !registry.HasPath("builtin:alpha") || !registry.HasPath("builtin:tasks") ||
		!registry.HasPath("builtin:plugin-control") || registry.HasPath("builtin:websearch") {
		t.Fatalf("registry state unexpected (nil=%v)", registry == nil)
	}
	if registry, _ := assembly.Load(root, assembly.Resolve(rows, settings, true)); registry != nil {
		t.Fatalf("--no-extensions produced a non-nil registry")
	}
}

func TestConcurrentAssembliesAreIndependent(t *testing.T) {
	settingsOn, rootOn, agentDirOn := newTestSettings(t, `{"plugins":{"tasks":true}}`)
	settingsOff, rootOff, agentDirOff := newTestSettings(t, `{}`)
	var wg sync.WaitGroup
	run := func(settings *config.SettingsManager, root, agentDir string, wantTasks bool) {
		defer wg.Done()
		for range 25 {
			rows := assembly.Rows(assembly.Options{
				CWD: root, AgentDir: agentDir, Settings: settings, Compiled: compiled("alpha"),
			})
			registry, loadErrors := assembly.Load(root, assembly.Resolve(rows, settings, false))
			if len(loadErrors) != 0 || registry == nil {
				t.Errorf("load = registry nil:%v errors:%v", registry == nil, loadErrors)
				return
			}
			if registry.HasPath("builtin:tasks") != wantTasks {
				t.Errorf("tasks enabled = %v, want %v", !wantTasks, wantTasks)
				return
			}
		}
	}
	wg.Add(2)
	go run(settingsOn, rootOn, agentDirOn, true)
	go run(settingsOff, rootOff, agentDirOff, false)
	wg.Wait()
}

func TestMitosisManagementIsAvailableWithoutEnablingNetworking(t *testing.T) {
	settings, root, dir := newTestSettings(t, `{"plugins":{"mitosis":false}}`)
	rows := assembly.Rows(assembly.Options{CWD: root, AgentDir: dir, Settings: settings, Mitosis: noopFactory, MitosisManagement: true})
	for _, row := range assembly.Resolve(rows, settings, false) {
		if row.ID == "mitosis" && (!row.Enabled || !row.Hidden) {
			t.Fatalf("Mitosis management must be built in: %+v", row)
		}
	}
	if settings.GetPlugins()["mitosis"] {
		t.Fatal("opening management enabled networking")
	}
}

func TestMitosisFactoryRemainsOptInForExistingAssemblies(t *testing.T) {
	settings, root, dir := newTestSettings(t, "")
	rows := assembly.Rows(assembly.Options{CWD: root, AgentDir: dir, Settings: settings, Mitosis: noopFactory})
	for _, row := range assembly.Resolve(rows, settings, false) {
		if row.ID == "mitosis" && row.Enabled {
			t.Fatal("host factory enabled without explicit management opt-in")
		}
	}
}

func TestWakeDefaultsOnOnlyWhenHostSuppliesScheduler(t *testing.T) {
	find := func(resolved []assembly.Resolved, id string) assembly.Resolved {
		for _, row := range resolved {
			if row.ID == id {
				return row
			}
		}
		t.Fatalf("missing row %q", id)
		return assembly.Resolved{}
	}
	scheduler := wake.New(wake.InDocument(&document.Memory{}), time.Now, nil)

	// SDK embedder with no Wake scheduler: stays off by default.
	settings, root, dir := newTestSettings(t, `{}`)
	rows := assembly.Rows(assembly.Options{CWD: root, AgentDir: dir, Settings: settings})
	if row := find(assembly.Resolve(rows, settings, false), "wake"); row.Enabled || row.DecidedBy != "default" {
		t.Fatalf("without scheduler: %+v", row)
	}

	// Host with a Wake scheduler: on by default, disableable via settings and --no-extensions.
	rows = assembly.Rows(assembly.Options{CWD: root, AgentDir: dir, Settings: settings, Wake: scheduler})
	if row := find(assembly.Resolve(rows, settings, false), "wake"); !row.Enabled || row.DecidedBy != "default" {
		t.Fatalf("with scheduler: %+v", row)
	}
	if row := find(assembly.Resolve(rows, settings, true), "wake"); row.Enabled || row.DecidedBy != "--no-extensions" {
		t.Fatalf("with --no-extensions: %+v", row)
	}
	if !assembly.Enabled(settings, "wake") {
		t.Fatal("assembly.Enabled(default, wake) = false")
	}

	settingsOff, rootOff, dirOff := newTestSettings(t, `{"plugins":{"wake":false}}`)
	rows = assembly.Rows(assembly.Options{CWD: rootOff, AgentDir: dirOff, Settings: settingsOff, Wake: scheduler})
	if row := find(assembly.Resolve(rows, settingsOff, false), "wake"); row.Enabled || row.DecidedBy != "plugins" {
		t.Fatalf("explicitly disabled: %+v", row)
	}
	if assembly.Enabled(settingsOff, "wake") {
		t.Fatal("assembly.Enabled(off, wake) = true")
	}
}
