package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/plugins/memory"
	"github.com/OrdalieTech/orb/plugins/memory/filestore"
)

const memoryUsage = `Usage: orb memory <command> [options]

Commands:
  status [--json]
      Show memory turn count, summary count, profile usage, and view size/budget.

  view [--view-bytes N] [--json]
      Render the USER PROFILE and <memory_view> timeline.

  compact [--json]
      Materialize zero-LLM summary tree nodes and report how many were built.

  search <query> [--limit N] [--json]
      Lexical search across profile, summary nodes, and turns.

  zoom <ref> [--depth D] [--offset O] [--json]
      Inspect verbatim turn e/... or expand summary node s/....`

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
	Turns           int `json:"turns"`
	Summaries       int `json:"summaries"`
	Profile         int `json:"profile"`
	ProfileChars    int `json:"profile_chars"`
	ProfileMaxChars int `json:"profile_max_chars"`
	ViewBytes       int `json:"view_bytes"`
	HighBytes       int `json:"high_bytes"`
	LowBytes        int `json:"low_bytes"`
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
	turns, err := memory.CountPrefix(ctx, store, memory.PrefixTurn)
	if err != nil {
		return err
	}
	summaries, err := memory.CountPrefix(ctx, store, memory.PrefixNode)
	if err != nil {
		return err
	}
	profile, err := memory.GetProfile(ctx, store)
	if err != nil {
		return err
	}
	view, err := memory.BuildView(ctx, store, memory.DefaultViewBytes)
	if err != nil {
		return err
	}
	report := memoryStatusReport{
		Turns:           turns,
		Summaries:       summaries,
		Profile:         len(profile),
		ProfileChars:    utf8.RuneCountInString(memory.RenderProfile(profile)),
		ProfileMaxChars: memory.ProfileMaxChars,
		ViewBytes:       view.Bytes,
		HighBytes:       view.HighBytes,
		LowBytes:        view.LowBytes,
	}
	if *asJSON {
		return writeCLIJSON(streams.Stdout, report)
	}
	_, _ = fmt.Fprintf(streams.Stdout, "Turns: %d\nSummaries: %d\nProfile: %d entries (%d/%d chars)\nView: %d/%d bytes (low=%d)\n",
		report.Turns, report.Summaries, report.Profile, report.ProfileChars, report.ProfileMaxChars, report.ViewBytes, report.HighBytes, report.LowBytes)
	return nil
}

type memoryViewReport struct {
	Profile   string `json:"profile"`
	View      string `json:"view"`
	ItemCount int    `json:"item_count"`
	ViewBytes int    `json:"view_bytes"`
	HighBytes int    `json:"high_bytes"`
	LowBytes  int    `json:"low_bytes"`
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
	profile, err := memory.GetProfile(ctx, store)
	if err != nil {
		return err
	}
	view, err := memory.BuildView(ctx, store, budget)
	if err != nil {
		return err
	}
	report := memoryViewReport{
		Profile:   memory.RenderProfile(profile),
		View:      view.Render(),
		ItemCount: len(view.Items),
		ViewBytes: view.Bytes,
		HighBytes: view.HighBytes,
		LowBytes:  view.LowBytes,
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
	built, err := memory.NewCompactor(store, nil, memory.CompactorOptions{}).CompactForce(ctx, memory.DefaultViewBytes, 64)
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
		_, _ = fmt.Fprintf(streams.Stdout, "%s  %s\n", hit.Key, hit.Snippet)
	}
	return nil
}

type memoryZoomReport struct {
	Ref  string `json:"ref"`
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
	if len(pos) != 1 {
		return errors.New("zoom requires a single <ref> (e/... or s/...)")
	}
	ref := strings.TrimSpace(pos[0])
	text, err := memory.Zoom(ctx, store, ref, *depth, *offset)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeCLIJSON(streams.Stdout, memoryZoomReport{
			Ref: ref, Text: text,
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
