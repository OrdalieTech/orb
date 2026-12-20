package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func testPNGBase64(t *testing.T, c color.RGBA) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 120, 72))
	for y := 0; y < 72; y++ {
		for x := 0; x < 120; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestChatAssetsDrawerAndInlineImage(t *testing.T) {
	pngA := testPNGBase64(t, color.RGBA{R: 224, G: 92, B: 46, A: 255})
	pngB := testPNGBase64(t, color.RGBA{R: 46, G: 132, B: 224, A: 255})

	tab := Tab{
		ID:     "t1",
		Title:  "Visual design pass",
		Peer:   self,
		Where:  "Lab",
		CWD:    "/work/orb",
		Model:  "openai/gpt-5.4",
		Loaded: true,
	}
	rows := []Row{
		{Key: "r1", Kind: "you", Text: "Render the light and dark overview cards"},
		{
			Key: "r2", Kind: "run",
			Actions: []Action{
				{Key: "a1", Verb: "edit", Did: "edited", Target: "platforms/desktop/overview.go", Result: "+38 -12"},
				{Key: "a2", Verb: "write", Did: "edited", Target: "/tmp/out/overview-dark.png", Result: "+24 KB"},
				{Key: "a3", Verb: "write", Did: "edited", Target: "/tmp/out/spec.pdf", Result: "+120 KB"},
			},
		},
		{
			Key: "r3", Kind: "md",
			Block: &Block{Type: "image", Text: "Overview dark card", Src: "/tmp/out/overview-dark.png"},
		},
		{
			Key: "r4", Kind: "md",
			Block: &Block{
				Type: "p",
				Spans: []Span{
					{Text: "Also exported light variant to "},
					{Text: "/tmp/out/overview-light.png", Code: true},
					{Text: " and vector mark "},
					{Text: "/tmp/out/logo.svg", Code: true},
					{Text: " for comparison."},
				},
			},
		},
	}

	o := testOrb(State{Self: self, Up: true, Tabs: []Tab{tab}}, Home{}, map[string][]Row{tab.ID: rows})
	fakeView(t, o, func(in map[string]any) (any, error) {
		if in["do"] == "fs.read" {
			p, _ := in["path"].(string)
			if strings.HasSuffix(p, ".svg") {
				return FSRead{
					Path: p, Name: assetBase(p), Binary: false, MIME: "image/svg+xml",
					Content: `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64" viewBox="0 0 64 64"><circle cx="32" cy="32" r="24" fill="#d94e2a"/></svg>`,
				}, nil
			}
			data := pngA
			if strings.Contains(p, "light") {
				data = pngB
			}
			return FSRead{
				Path: p, Name: assetBase(p), Binary: true, MIME: "image/png", Content: data,
			}, nil
		}
		return nil, nil
	})

	a := testApp(t, o)
	a.show(tab.ID)
	tt := ui.NewTester(a.view, 1280, 820)
	frames(tt, o)
	frames(tt, o)

	if !tt.HasText("Overview dark card") {
		t.Fatalf("expected inline markdown image caption to render")
	}
	if !tt.HasText("overview-light.png") || !tt.HasText("logo.svg") {
		t.Fatalf("expected mentioned local PNG and SVG cards to render inline")
	}

	// Open the conversation assets drawer
	a.toggleAssets(tab.ID)
	frames(tt, o)
	if !tt.HasText("All 5") || !tt.HasText("Media 4") || !tt.HasText("Files 1") {
		t.Fatalf("expected assets tray with All 5, Media 4, and Files 1 to open")
	}
	if !tt.HasText("overview.go") || !tt.HasText("spec.pdf") {
		t.Fatalf("expected touched files and pdf in assets tray")
	}

	// Open unified gallery across PNG and SVG images
	a.openGalleryAt(tab.ID, "file:/tmp/out/overview-dark.png")
	frames(tt, o)
	if len(a.viewRefs) != 3 || a.viewIndex != 0 {
		t.Fatalf("expected 3 unified gallery images (2 PNG + 1 SVG) at index 0, got %v idx=%d", a.viewRefs, a.viewIndex)
	}
	if !tt.HasText("1 / 3") || !tt.HasText("split") {
		t.Fatalf("expected gallery counter 1 / 3 and split action")
	}
}

func TestCollectConversationAssetsAndGallery(t *testing.T) {
	rows := []Row{
		{Kind: "you", Text: "Check render", Images: []string{"ref-1"}},
		{
			Kind: "run",
			Actions: []Action{
				{Verb: "read", Did: "read", Target: "platforms/desktop/overview.go:1-40", Result: "40 ln"},
				{Verb: "edit", Did: "edited", Target: "platforms/desktop/overview.go", Result: "+24 -11"},
				{Verb: "write", Did: "edited", Target: "/tmp/out/preview.png", Result: "+12 KB"},
				{Verb: "write", Did: "edited", Target: "/tmp/out/report.pdf", Result: "+80 KB"},
			},
		},
		{
			Kind:  "md",
			Block: &Block{Type: "image", Text: "Desktop dark", Src: "/tmp/out/desktop-dark.png"},
		},
		{
			Kind: "md",
			Block: &Block{
				Type: "p",
				Spans: []Span{
					{Text: "Also saved "},
					{Text: "/tmp/out/light.png", Code: true},
					{Text: " (ignore https://example.com/a.png)."},
				},
			},
		},
	}

	assets := collectConversationAssets(rows, "/home/ordalie/orb-main")
	if len(assets.Media) != 5 {
		t.Fatalf("expected 5 media items, got %d: %+v", len(assets.Media), assets.Media)
	}
	if assets.Media[0].Path != "/tmp/out/light.png" {
		t.Fatalf("expected newest media /tmp/out/light.png first, got %+v", assets.Media[0])
	}
	if len(assets.Files) != 1 {
		t.Fatalf("expected 1 non-media file, got %d: %+v", len(assets.Files), assets.Files)
	}
	idx := slices.IndexFunc(assets.Files, func(f fileAsset) bool { return f.Name == "overview.go" })
	if idx < 0 || assets.Files[idx].Verb != "edited" || assets.Files[idx].Result != "+24 -11" {
		t.Fatalf("expected edited overview.go with +24 -11, got %+v", assets.Files)
	}

	refs, labels := collectGalleryItems(rows, "/home/ordalie/orb-main")
	wantRefs := []string{"ref-1", "file:/tmp/out/preview.png", "file:/tmp/out/desktop-dark.png", "file:/tmp/out/light.png"}
	if !slices.Equal(refs, wantRefs) {
		t.Fatalf("gallery refs = %v, want %v", refs, wantRefs)
	}
	if labels[2] != "Desktop dark" {
		t.Fatalf("gallery label[2] = %q, want Desktop dark", labels[2])
	}
}
