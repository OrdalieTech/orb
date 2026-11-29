package memory

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// View is the rendered, budget-capped memory view built from persisted state + recent turns/summaries.
type View struct {
	Items        []ViewItem
	LastTurnKey  string
	HighBytes    int
	LowBytes     int
	Bytes        int
	OmittedCount int
}

// Render formats the view into a prompt-cache-stable, tag-escaped string.
func (v *View) Render() string {
	var b strings.Builder
	if v.OmittedCount > 0 {
		fmt.Fprintf(&b, "[+%d earlier items — use memory(search/zoom)]\n", v.OmittedCount)
	}
	for i, it := range v.Items {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(renderViewLine(it))
	}
	return b.String()
}

func renderViewLine(it ViewItem) string {
	text := strings.Join(strings.Fields(EscapeTags(it.Text)), " ")
	return it.Ref + ": " + text
}

func formatTurnViewText(t Turn) string {
	var parts []string
	if t.User != "" {
		parts = append(parts, "U: "+t.User)
	}
	if t.Work != "" {
		parts = append(parts, "W: "+t.Work)
	}
	if t.Talk != "" {
		parts = append(parts, "A: "+t.Talk)
	}
	return strings.Join(parts, " | ")
}

func turnToViewItem(t Turn) ViewItem {
	return ViewItem{
		Ref:     t.ID,
		Kind:    "turn",
		Session: t.Session,
		Text:    formatTurnViewText(t),
		FirstTS: t.TS,
		LastTS:  t.TS,
	}
}

func nodeToViewItem(n SummaryNode) ViewItem {
	return ViewItem{
		Ref:     n.ID,
		Kind:    "summary",
		Level:   n.Level,
		Session: n.Session,
		Text:    n.Text,
		FirstTS: n.FirstTS,
		LastTS:  n.LastTS,
	}
}

const maxFrontierItems = 256

// loadViewFrontier loads the persisted logical view frontier plus recent unmerged turns,
// applies existing covering summary nodes and zero-LLM free nodes, and persists the
// logical frontier (capped at maxFrontierItems) WITHOUT truncating uncompacted turns
// prematurely for display.
func loadViewFrontier(ctx context.Context, store Store, highBytes int) (*View, error) {
	high, low := NormalizeConfig(Config{ViewBytes: highBytes})

	var persisted ViewState
	var persistedRaw []byte
	if raw, err := store.Get(ctx, KeyView); err != nil {
		return nil, err
	} else if raw != nil {
		persistedRaw = raw
		_ = json.Unmarshal(raw, &persisted)
	}

	items := slices.Clone(persisted.Items)
	lastTurnKey := persisted.LastTurnKey
	seenRefs := make(map[string]bool, len(items))
	for _, it := range items {
		seenRefs[it.Ref] = true
	}

	// Bounded read: only turns newer than lastTurnKey (or last 64 on cold start).
	var newTurns []Turn
	var err error
	if lastTurnKey != "" {
		newTurns, err = TurnsSince(ctx, store, lastTurnKey, 64)
	} else {
		newTurns, err = RecentTurns(ctx, store, 64)
	}
	if err != nil {
		return nil, err
	}
	for _, t := range newTurns {
		if !seenRefs[t.ID] {
			items = append(items, turnToViewItem(t))
			seenRefs[t.ID] = true
		}
		if t.ID > lastTurnKey {
			lastTurnKey = t.ID
		}
	}

	v := &View{
		Items:       items,
		LastTurnKey: lastTurnKey,
		HighBytes:   high,
		LowBytes:    low,
	}
	v.Bytes = len(v.Render())

	// Hysteresis: only merge when over HighBytes, then reduce down to LowBytes.
	if v.Bytes > high {
		nodeRecs, err := store.Scan(ctx, ScanOptions{Prefix: PrefixNode, Limit: 256, Reverse: true})
		if err != nil {
			return nil, err
		}
		nodes := make([]SummaryNode, 0, len(nodeRecs))
		for _, r := range nodeRecs {
			var n SummaryNode
			if json.Unmarshal(r.Value, &n) == nil && len(n.Children) > 0 {
				if n.ID == "" {
					n.ID = r.Key
				}
				nodes = append(nodes, n)
			}
		}
		slices.SortFunc(nodes, func(a, b SummaryNode) int {
			if c := a.FirstTS.Compare(b.FirstTS); c != 0 {
				return c
			}
			if c := cmp.Compare(a.Level, b.Level); c != 0 {
				return c
			}
			return cmp.Compare(a.ID, b.ID)
		})

		for v.Bytes > low {
			merged := false
			for _, n := range nodes {
				if idxs, ok := findChildrenIndices(v.Items, n.Children); ok {
					v.Items = replaceIndices(v.Items, idxs, nodeToViewItem(n))
					v.Bytes = len(v.Render())
					merged = true
					if v.Bytes <= low {
						break
					}
				}
			}
			if !merged {
				break
			}
		}

		// Free-node promotion (0 LLM calls): merge b=4 groups that fit in <= NodeBytes.
		if v.Bytes > low {
			promoted, err := promoteFreeNodes(ctx, store, &v.Items, low)
			if err != nil {
				return nil, err
			}
			if promoted > 0 {
				v.Bytes = len(v.Render())
			}
		}
	}

	// Keep persisted logical frontier bounded even if compactor is offline for months.
	if len(v.Items) > maxFrontierItems {
		v.Items = v.Items[len(v.Items)-maxFrontierItems:]
		v.Bytes = len(v.Render())
	}

	// Persist m/view ONLY when items or lastTurnKey actually changed (0-write idempotency).
	nextState := ViewState{
		Items:       v.Items,
		LastTurnKey: v.LastTurnKey,
		UpdatedAt:   time.Now().UTC(),
	}
	if !viewStateEqual(persisted, nextState) || persistedRaw == nil {
		if len(v.Items) > 0 || v.LastTurnKey != "" {
			if raw, err := json.Marshal(nextState); err == nil {
				if !bytes.Equal(persistedRaw, raw) {
					_ = store.Put(ctx, KeyView, raw)
				}
			}
		}
	}

	return v, nil
}

// BuildView constructs the O(log N) bounded memory view with hysteresis and an unbreakable
// display byte cap (View.Bytes <= HighBytes).
func BuildView(ctx context.Context, store Store, highBytes int) (*View, error) {
	v, err := loadViewFrontier(ctx, store, highBytes)
	if err != nil {
		return nil, err
	}

	// Clone items before applying display-only hard cap (O(N), never re-rendering in a loop)
	// so the persisted frontier stays intact for background compaction.
	display := slices.Clone(v.Items)
	lineLens := make([]int, len(display))
	totalBytes := 0
	for i, it := range display {
		n := len(renderViewLine(it))
		lineLens[i] = n
		if i > 0 {
			totalBytes++ // '\n'
		}
		totalBytes += n
	}

	omitted := 0
	start := 0
	for len(display)-start > 1 {
		omitHeader := 0
		if omitted > 0 {
			omitHeader = len(fmt.Sprintf("[+%d earlier items — use memory(search/zoom)]\n", omitted))
		}
		if totalBytes+omitHeader <= v.HighBytes {
			break
		}
		totalBytes -= lineLens[start] + 1
		start++
		omitted++
	}
	v.Items = display[start:]
	v.OmittedCount = omitted
	v.Bytes = len(v.Render())
	if v.Bytes > v.HighBytes && len(v.Items) == 1 {
		overhead := v.Bytes - len(v.Items[0].Text)
		avail := max(16, v.HighBytes-overhead-16)
		v.Items[0].Text = TruncateUTF8(v.Items[0].Text, avail)
		v.Bytes = len(v.Render())
	}
	return v, nil
}

func viewStateEqual(a, b ViewState) bool {
	if a.LastTurnKey != b.LastTurnKey || len(a.Items) != len(b.Items) {
		return false
	}
	for i := range a.Items {
		if a.Items[i] != b.Items[i] {
			return false
		}
	}
	return true
}

func findChildrenIndices(items []ViewItem, children []string) ([]int, bool) {
	if len(children) == 0 || len(items) < len(children) {
		return nil, false
	}
	pos := make(map[string]int, len(items))
	for i, it := range items {
		pos[it.Ref] = i
	}
	idxs := make([]int, 0, len(children))
	for _, ref := range children {
		i, ok := pos[ref]
		if !ok {
			return nil, false
		}
		idxs = append(idxs, i)
	}
	slices.Sort(idxs)
	return idxs, true
}

func replaceIndices(items []ViewItem, idxs []int, replacement ViewItem) []ViewItem {
	if len(idxs) == 0 {
		return items
	}
	drop := make(map[int]bool, len(idxs)-1)
	for _, i := range idxs[1:] {
		drop[i] = true
	}
	first := idxs[0]
	out := make([]ViewItem, 0, len(items)-len(idxs)+1)
	for i, it := range items {
		if i == first {
			out = append(out, replacement)
			continue
		}
		if drop[i] {
			continue
		}
		out = append(out, it)
	}
	return out
}

// promoteFreeNodes merges b=4 groups whose verbatim combined text fits in <= NodeBytes
// into free SummaryNodes (0 LLM calls). Stops once rendered size <= targetBytes (if targetBytes > 0).
func promoteFreeNodes(ctx context.Context, store Store, items *[]ViewItem, targetBytes int) (int, error) {
	promoted := 0
	for {
		if targetBytes > 0 {
			v := View{Items: *items}
			if len(v.Render()) <= targetBytes {
				break
			}
		}
		idxs, group := findFreeGroup(*items)
		if len(idxs) == 0 {
			break
		}
		node := buildFreeNode(group)
		if err := PutNode(ctx, store, node); err != nil {
			return promoted, err
		}
		*items = replaceIndices(*items, idxs, nodeToViewItem(node))
		promoted++
	}
	return promoted, nil
}

func findFreeGroup(items []ViewItem) ([]int, []ViewItem) {
	if len(items) < BranchFactor {
		return nil, nil
	}
	// 1. Check same-session turn groups of size BranchFactor (supports interleaved sessions!).
	bySess := make(map[string][]int)
	var sessOrder []string
	for i, it := range items {
		if it.Kind != "turn" {
			continue
		}
		if _, ok := bySess[it.Session]; !ok {
			sessOrder = append(sessOrder, it.Session)
		}
		bySess[it.Session] = append(bySess[it.Session], i)
	}
	for _, sess := range sessOrder {
		idxs := bySess[sess]
		if len(idxs) < BranchFactor {
			continue
		}
		pick := idxs[:BranchFactor]
		group := pickItems(items, pick)
		if len(combineVerbatim(group)) <= NodeBytes {
			return pick, group
		}
	}
	// 2. Check same-level summary groups of size BranchFactor.
	byLevel := make(map[int][]int)
	var levels []int
	for i, it := range items {
		if it.Kind != "summary" {
			continue
		}
		if _, ok := byLevel[it.Level]; !ok {
			levels = append(levels, it.Level)
		}
		byLevel[it.Level] = append(byLevel[it.Level], i)
	}
	slices.Sort(levels)
	for _, lvl := range levels {
		idxs := byLevel[lvl]
		if len(idxs) < BranchFactor {
			continue
		}
		pick := idxs[:BranchFactor]
		group := pickItems(items, pick)
		if len(combineVerbatim(group)) <= NodeBytes {
			return pick, group
		}
	}
	return nil, nil
}

func pickItems(items []ViewItem, idxs []int) []ViewItem {
	out := make([]ViewItem, len(idxs))
	for i, idx := range idxs {
		out[i] = items[idx]
	}
	return out
}

func combineVerbatim(group []ViewItem) string {
	parts := make([]string, len(group))
	for i, it := range group {
		parts[i] = strings.Join(strings.Fields(it.Text), " ")
	}
	return strings.Join(parts, " ; ")
}

func buildFreeNode(group []ViewItem) SummaryNode {
	level := 1
	session := ""
	if group[0].Kind == "summary" {
		level = group[0].Level + 1
	} else {
		session = group[0].Session
	}
	children := make([]string, len(group))
	for i, it := range group {
		children[i] = it.Ref
	}
	firstTS := group[0].FirstTS
	lastTS := group[len(group)-1].LastTS
	return SummaryNode{
		ID:       NewNodeKey(level, firstTS),
		Level:    level,
		Session:  session,
		Children: children,
		FirstTS:  firstTS,
		LastTS:   lastTS,
		Text:     combineVerbatim(group),
		TS:       time.Now().UTC(),
	}
}

// Zoom inspects a turn ("e/...") or expands a summary node ("s/...") with UTF-8 safe paging.
func Zoom(ctx context.Context, store Store, ref string, depth, offset int) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", fmt.Errorf("memory: zoom requires a non-empty ref")
	}
	if depth < 1 {
		depth = 1
	}
	if depth > 3 {
		depth = 3
	}
	if offset < 0 {
		offset = 0
	}

	var full string
	switch {
	case strings.HasPrefix(ref, PrefixTurn):
		t, ok, err := GetTurn(ctx, store, ref)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", fmt.Errorf("memory: turn %q not found", ref)
		}
		var b strings.Builder
		fmt.Fprintf(&b, "[turn %s · %s · peer=%s session=%s]\n",
			t.ID, t.TS.UTC().Format(time.RFC3339), t.Peer, t.Session)
		if t.User != "" {
			b.WriteString("User: ")
			b.WriteString(EscapeTags(t.User))
			b.WriteByte('\n')
		}
		if t.Work != "" {
			b.WriteString("Work: ")
			b.WriteString(EscapeTags(t.Work))
			b.WriteByte('\n')
		}
		if t.Talk != "" {
			b.WriteString("Assistant: ")
			b.WriteString(EscapeTags(t.Talk))
			b.WriteByte('\n')
		}
		full = strings.TrimRight(b.String(), "\n")

	case strings.HasPrefix(ref, PrefixNode):
		var b strings.Builder
		if err := expandNode(ctx, store, ref, depth, 0, &b); err != nil {
			return "", err
		}
		full = strings.TrimRight(b.String(), "\n")

	default:
		return "", fmt.Errorf("memory: unsupported ref %q (expected e/... or s/...)", ref)
	}

	return pageUTF8(full, offset, ZoomPageBytes), nil
}

func expandNode(ctx context.Context, store Store, ref string, depth, indent int, b *strings.Builder) error {
	n, ok, err := GetNode(ctx, store, ref)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("memory: summary node %q not found", ref)
	}
	pad := strings.Repeat("  ", indent)
	fmt.Fprintf(b, "%s[summary %s · L%d · %s..%s]\n%s%s\n",
		pad, n.ID, n.Level,
		n.FirstTS.UTC().Format(time.RFC3339),
		n.LastTS.UTC().Format(time.RFC3339),
		pad, EscapeTags(n.Text))
	if depth <= 0 {
		return nil
	}
	for _, child := range n.Children {
		if strings.HasPrefix(child, PrefixNode) {
			if depth > 1 {
				if err := expandNode(ctx, store, child, depth-1, indent+1, b); err != nil {
					fmt.Fprintf(b, "%s  - %s (missing)\n", pad, child)
				}
			} else if cn, ok, _ := GetNode(ctx, store, child); ok {
				fmt.Fprintf(b, "%s  - %s: %s\n", pad, cn.ID, EscapeTags(cn.Text))
			}
		} else if strings.HasPrefix(child, PrefixTurn) {
			if t, ok, _ := GetTurn(ctx, store, child); ok {
				preview := TruncateUTF8(formatTurnViewText(t), 240)
				fmt.Fprintf(b, "%s  - %s: %s\n", pad, t.ID, EscapeTags(preview))
			} else {
				fmt.Fprintf(b, "%s  - %s (missing)\n", pad, child)
			}
		}
	}
	return nil
}

func pageUTF8(s string, offset, pageBytes int) string {
	if offset >= len(s) {
		return fmt.Sprintf("[end of content; total=%d bytes]", len(s))
	}
	// Snap offset backward to a valid UTF-8 rune boundary.
	for offset > 0 && !utf8.RuneStart(s[offset]) {
		offset--
	}
	end := offset + pageBytes
	if end >= len(s) {
		return s[offset:]
	}
	for end > offset && !utf8.RuneStart(s[end]) {
		end--
	}
	return fmt.Sprintf("%s\n[truncated at %d/%d bytes — call zoom with offset=%d for more]",
		s[offset:end], end, len(s), end)
}

// Search delegates to Searcher if implemented by store, otherwise runs a bounded 2-stage scan.
func Search(ctx context.Context, store Store, query string, limit int) ([]SearchHit, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	if sr, ok := store.(Searcher); ok {
		return sr.Search(ctx, query, limit)
	}

	qLower := strings.ToLower(query)
	tokens := tokenize(qLower)
	var hits []SearchHit

	// Stage 1: profile (limit 100) + summaries (limit 500, newest first).
	if recs, err := store.Scan(ctx, ScanOptions{Prefix: PrefixProfile, Limit: 100}); err == nil {
		for _, r := range recs {
			var p ProfileEntry
			if json.Unmarshal(r.Value, &p) != nil {
				continue
			}
			if score := scoreText(p.Content, qLower, tokens); score > 0 {
				hits = append(hits, SearchHit{
					Key:     r.Key,
					Kind:    "profile",
					Snippet: TruncateUTF8(EscapeTags(p.Content), 240),
					TS:      p.TS,
					Score:   score + 1.5, // slight boost for curated profile facts
				})
			}
		}
	}

	if recs, err := store.Scan(ctx, ScanOptions{Prefix: PrefixNode, Limit: 500, Reverse: true}); err == nil {
		for _, r := range recs {
			var n SummaryNode
			if json.Unmarshal(r.Value, &n) != nil {
				continue
			}
			if score := scoreText(n.Text, qLower, tokens); score > 0 {
				hits = append(hits, SearchHit{
					Key:     r.Key,
					Kind:    "summary",
					Session: n.Session,
					Snippet: TruncateUTF8(EscapeTags(n.Text), 240),
					TS:      n.LastTS,
					Score:   score + 0.5,
				})
			}
		}
	}

	// Stage 2: recent turns (limit 500, newest first).
	if recs, err := store.Scan(ctx, ScanOptions{Prefix: PrefixTurn, Limit: 500, Reverse: true}); err == nil {
		for _, r := range recs {
			var t Turn
			if json.Unmarshal(r.Value, &t) != nil {
				continue
			}
			text := formatTurnViewText(t)
			if score := scoreText(text, qLower, tokens); score > 0 {
				hits = append(hits, SearchHit{
					Key:     r.Key,
					Kind:    "turn",
					Session: t.Session,
					Peer:    t.Peer,
					Snippet: TruncateUTF8(EscapeTags(text), 240),
					TS:      t.TS,
					Score:   score,
				})
			}
		}
	}

	slices.SortFunc(hits, func(a, b SearchHit) int {
		if c := cmp.Compare(b.Score, a.Score); c != 0 {
			return c
		}
		return b.TS.Compare(a.TS)
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}

func tokenize(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func scoreText(text, qLower string, tokens []string) float64 {
	lower := strings.ToLower(text)
	var score float64
	if strings.Contains(lower, qLower) {
		score += 4.0
	}
	words := tokenize(lower)
	wordSet := make(map[string]bool, len(words))
	for _, w := range words {
		wordSet[w] = true
	}
	for _, tok := range tokens {
		if wordSet[tok] {
			score += 2.0
		} else if strings.Contains(lower, tok) {
			score += 0.5
		}
	}
	return score
}
