package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/plugins/memory"
	"github.com/OrdalieTech/orb/plugins/memory/filestore"
)

const memoryUsage = `Usage: orb memory <command> [options]

Commands:
  status [--json]
      Show memory entry count, node count, profile usage, and view size/budget.

  view [--view-bytes N] [--json]
      Render the USER PROFILE and <memory_view> timeline.

  compact [--json]
      Materialize zero-LLM summary tree nodes and report how many were built.

  search <query> [--limit N] [--json]
      Lexical search across summary nodes and verbatim entries.

  zoom <id> [n] [--depth D] [--offset O] [--json]
      Inspect verbatim entry <id> or expand summary node <id>+<n>.`

func runMemoryCommand(ctx context.Context, argv []string, streams cliStreams) int {
	if len(argv) == 0 || argv[0] == "--help" || argv[0] == "-h" || argv[0] == "help" {
		_, _ = fmt.Fprintln(streams.Stdout, memoryUsage)
		return 0
	}
	store, err := openCLIMemoryStore(ctx)
	if err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	switch argv[0] {
	case "status":
		err = runMemoryStatus(ctx, store, argv[1:], streams)
	case "view":
		err = runMemoryView(ctx, store, argv[1:], streams)
	case "compact":
		err = runMemoryCompact(ctx, store, argv[1:], streams)
	case "search":
		err = runMemorySearch(ctx, store, argv[1:], streams)
	case "zoom":
		err = runMemoryZoom(ctx, store, argv[1:], streams)
	default:
		err = fmt.Errorf("unknown memory subcommand %q (run 'orb memory --help')", argv[0])
	}
	if err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	return 0
}

func openCLIMemoryStore(ctx context.Context) (memory.Store, error) {
	if state := stateFromContext(ctx); state != nil {
		return state.Memory(), nil
	}
	agentDir, err := config.GetAgentDir()
	if err != nil {
		return nil, err
	}
	return filestore.NewFileStore(filepath.Join(agentDir, "memory"))
}

type memoryStatusReport struct {
	Entries         int `json:"entries"`
	Nodes           int `json:"nodes"`
	ProfileEntries  int `json:"profile_entries"`
	ProfileChars    int `json:"profile_chars"`
	ProfileMaxChars int `json:"profile_max_chars"`
	ViewBytes       int `json:"view_bytes"`
	ViewBudgetBytes int `json:"view_budget_bytes"`
}

func runMemoryStatus(ctx context.Context, store memory.Store, argv []string, streams cliStreams) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "")
	if help, err := parseCLIFlags(fs, argv, memoryUsage, streams.Stdout); err != nil || help {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unknown flag or argument %q", fs.Arg(0))
	}
	entries, err := store.EntryCount(ctx)
	if err != nil {
		return err
	}
	nodes, err := store.ListNodes(ctx)
	if err != nil {
		return err
	}
	profile, err := store.GetProfile(ctx)
	if err != nil {
		return err
	}
	view, err := memory.BuildView(ctx, store, nil, memory.DefaultViewBytes)
	if err != nil {
		return err
	}
	report := memoryStatusReport{
		Entries:         entries,
		Nodes:           len(nodes),
		ProfileEntries:  len(profile),
		ProfileChars:    utf8.RuneCountInString(memory.RenderProfile(profile)),
		ProfileMaxChars: memory.ProfileMaxChars,
		ViewBytes:       view.Bytes,
		ViewBudgetBytes: view.HighBytes,
	}
	if *asJSON {
		return writeCLIJSON(streams.Stdout, report)
	}
	_, _ = fmt.Fprintf(streams.Stdout, "Entries: %d\nNodes: %d\nProfile: %d entries (%d/%d chars)\nView: %d/%d bytes\n",
		report.Entries, report.Nodes, report.ProfileEntries, report.ProfileChars, report.ProfileMaxChars, report.ViewBytes, report.ViewBudgetBytes)
	return nil
}

type memoryViewReport struct {
	Profile         string `json:"profile"`
	View            string `json:"view"`
	EntryCount      int    `json:"entry_count"`
	ViewBytes       int    `json:"view_bytes"`
	ViewBudgetBytes int    `json:"view_budget_bytes"`
}

func runMemoryView(ctx context.Context, store memory.Store, argv []string, streams cliStreams) error {
	fs := flag.NewFlagSet("view", flag.ContinueOnError)
	viewBytes := fs.Int("view-bytes", -1, "")
	asJSON := fs.Bool("json", false, "")
	if help, err := parseCLIFlags(fs, argv, memoryUsage, streams.Stdout); err != nil || help {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unknown flag or argument %q", fs.Arg(0))
	}
	budget := 0
	if *viewBytes != -1 {
		if *viewBytes <= 0 {
			return fmt.Errorf("invalid --view-bytes %d", *viewBytes)
		}
		budget = *viewBytes
	}
	profile, err := store.GetProfile(ctx)
	if err != nil {
		return err
	}
	view, err := memory.BuildView(ctx, store, nil, budget)
	if err != nil {
		return err
	}
	report := memoryViewReport{
		Profile:         memory.RenderProfile(profile),
		View:            view.Render(),
		EntryCount:      view.EntryCount,
		ViewBytes:       view.Bytes,
		ViewBudgetBytes: view.HighBytes,
	}
	if *asJSON {
		return writeCLIJSON(streams.Stdout, report)
	}
	profileBlock := report.Profile
	if profileBlock == "" {
		profileBlock = "(empty)"
	}
	_, _ = fmt.Fprintf(streams.Stdout, "USER PROFILE\n%s\n\n<memory_view>\n%s\n</memory_view>\n", profileBlock, report.View)
	return nil
}

type memoryCompactReport struct {
	BuiltNodes int `json:"built_nodes"`
}

func runMemoryCompact(ctx context.Context, store memory.Store, argv []string, streams cliStreams) error {
	fs := flag.NewFlagSet("compact", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "")
	if help, err := parseCLIFlags(fs, argv, memoryUsage, streams.Stdout); err != nil || help {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unknown flag or argument %q", fs.Arg(0))
	}
	built, err := memory.MaterializeFreeNodes(ctx, store)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeCLIJSON(streams.Stdout, memoryCompactReport{BuiltNodes: built})
	}
	_, _ = fmt.Fprintf(streams.Stdout, "Compacted %d node(s).\n", built)
	return nil
}

func runMemorySearch(ctx context.Context, store memory.Store, argv []string, streams cliStreams) error {
	fs := flag.NewFlagSet("search", flag.ContinueOnError)
	limit := fs.Int("limit", 0, "")
	asJSON := fs.Bool("json", false, "")
	if help, err := parseCLIFlags(fs, argv, memoryUsage, streams.Stdout); err != nil || help {
		return err
	}
	if *limit < 0 {
		return fmt.Errorf("invalid --limit %d", *limit)
	}
	query := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if query == "" {
		return errors.New("search requires a <query>")
	}
	hits, err := memory.Search(ctx, store, query, *limit)
	if err != nil {
		return err
	}
	if hits == nil {
		hits = []memory.SearchHit{}
	}
	if *asJSON {
		return writeCLIJSON(streams.Stdout, hits)
	}
	if len(hits) == 0 {
		_, _ = fmt.Fprintln(streams.Stdout, "No matches found.")
		return nil
	}
	for _, hit := range hits {
		_, _ = fmt.Fprintf(streams.Stdout, "%s  %s\n", hit.Ref, hit.Snippet)
	}
	return nil
}

type memoryZoomReport struct {
	Ref  string `json:"ref"`
	ID   int    `json:"id"`
	Span int    `json:"span"`
	Text string `json:"text"`
}

func runMemoryZoom(ctx context.Context, store memory.Store, argv []string, streams cliStreams) error {
	fs := flag.NewFlagSet("zoom", flag.ContinueOnError)
	depth := fs.Int("depth", 0, "")
	offset := fs.Int("offset", 0, "")
	asJSON := fs.Bool("json", false, "")
	if help, err := parseCLIFlags(fs, argv, memoryUsage, streams.Stdout); err != nil || help {
		return err
	}
	if *depth < 0 {
		return fmt.Errorf("invalid --depth %d", *depth)
	}
	if *offset < 0 {
		return fmt.Errorf("invalid --offset %d", *offset)
	}
	pos := fs.Args()
	if len(pos) == 0 || len(pos) > 2 {
		return errors.New("zoom requires <id> [n] or <id>+<n>")
	}
	ref := pos[0]
	if len(pos) == 2 {
		ref = pos[0] + "+" + pos[1]
	}
	id, n, ok := memory.ParseRef(ref)
	if !ok && len(pos) == 1 {
		if parsedID, err := strconv.Atoi(pos[0]); err == nil && parsedID >= 0 {
			id, n, ok = parsedID, 1, true
		}
	}
	if !ok {
		return fmt.Errorf("invalid memory reference %q", strings.Join(pos, " "))
	}
	text, err := memory.Zoom(ctx, store, id, n, *depth, *offset)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeCLIJSON(streams.Stdout, memoryZoomReport{
			Ref: fmt.Sprintf("%d+%d", id, n), ID: id, Span: n, Text: text,
		})
	}
	_, _ = fmt.Fprintln(streams.Stdout, text)
	return nil
}

func parseCLIFlags(fs *flag.FlagSet, argv []string, usage string, out io.Writer) (bool, error) {
	fs.SetOutput(io.Discard)
	if err := fs.Parse(reorderFlags(fs, argv)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			_, _ = fmt.Fprintln(out, usage)
			return true, nil
		}
		return false, err
	}
	return false, nil
}

func reorderFlags(fs *flag.FlagSet, argv []string) []string {
	var flags, pos []string
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		if arg == "--" {
			pos = append(pos, argv[i+1:]...)
			break
		}
		if len(arg) > 1 && arg[0] == '-' {
			flags = append(flags, arg)
			if !strings.Contains(arg, "=") && i+1 < len(argv) {
				if f := fs.Lookup(strings.TrimLeft(arg, "-")); f != nil {
					if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); !ok || !bf.IsBoolFlag() {
						i++
						flags = append(flags, argv[i])
					}
				}
			}
			continue
		}
		pos = append(pos, arg)
	}
	return append(flags, pos...)
}

func writeCLIJSON(w io.Writer, value any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(value)
}
