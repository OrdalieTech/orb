package mitosis

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
	"time"

	runtime "github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/ai/providers/faux"
	"github.com/OrdalieTech/orb/internal/document"
	"github.com/OrdalieTech/orb/mitosis"
	"github.com/OrdalieTech/orb/mitosis/protocol"
)

func benchAttached(tb testing.TB, steps ...faux.ResponseStep) (*Attachment, *runtime.AgentSessionRuntime) {
	tb.Helper()
	ctx := tb.Context()
	cwd := tb.TempDir()
	manager, _ := session.InMemory(cwd)
	provider := faux.New(faux.Options{})
	provider.SetResponses(steps)
	host, err := runtime.NewAgentSessionRuntime(ctx, runtime.AgentSessionOptions{
		CWD: cwd, AgentDir: tb.TempDir(), SessionManager: manager,
		Model: provider.GetModel(), StreamFn: provider.StreamSimple,
	})
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { host.Dispose(context.Background()) })
	a, err := Attach(ctx, host, Options{
		InstanceID: protocol.NewID(), Store: &document.Memory{},
		Authorize: func(mitosis.Request) bool { return true },
	})
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = a.Close() })
	if err = a.SetGeneration("1"); err != nil {
		tb.Fatal(err)
	}
	return a, host
}

func BenchmarkAttachmentPulse(b *testing.B) {
	a, _ := benchAttached(b)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if a.pulse() == "" {
			b.Fatal("empty pulse")
		}
	}
}

func BenchmarkAttachmentStretch(b *testing.B) {
	for _, n := range []int{20, 100, 500} {
		b.Run(fmt.Sprintf("events=%d", n), func(b *testing.B) {
			a, _ := benchAttached(b)
			stream := a.stream
			startCursor := stream.Cursor()
			for i := range n {
				payload := fmt.Sprintf(`{"type":"message_update","message":{"role":"assistant","content":[{"type":"text","text":"%s"}]}}`, strings.Repeat("word ", i%40+1))
				stream.Publish(json.RawMessage(payload))
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				out, err := a.stretch(startCursor, protocol.MaxPage)
				if err != nil || len(out.Events) == 0 {
					b.Fatalf("stretch: %d, %v", len(out.Events), err)
				}
			}
		})
	}
}

func TestAttachmentEventWakeupLatency(t *testing.T) {
	a, _ := benchAttached(t)
	cursor := a.stream.Cursor()
	state := a.pulse()

	var total time.Duration
	const samples = 10
	for i := range samples {
		done := make(chan time.Time, 1)
		go func() {
			_, err := a.await(t.Context(), cursor, state, protocol.MaxPage)
			if err != nil {
				t.Errorf("await: %v", err)
			}
			done <- time.Now()
		}()
		// Give await a moment to enter its wait loop, then publish an event.
		time.Sleep(15 * time.Millisecond)
		sentAt := time.Now()
		a.stream.Publish(json.RawMessage(fmt.Sprintf(`{"type":"message_update","seq":%d}`, i)))
		wokeAt := <-done
		total += wokeAt.Sub(sentAt)
		cursor = a.stream.Cursor()
	}
	avg := total / samples
	t.Logf("await event wakeup avg latency over %d samples: %v", samples, avg)
}

func TestCompactThumbnailJPEGShrinksOpaquePNGAndPreservesAlpha(t *testing.T) {
	// 1. Opaque photo-like synthetic PNG (400x400 with smooth gradients + subtle per-pixel noise).
	opaqueImg := image.NewNRGBA(image.Rect(0, 0, 400, 400))
	var seed uint32 = 0x12345678
	for y := range 400 {
		for x := range 400 {
			seed = seed*1664525 + 1013904223
			noise := int((seed >> 24) & 0x0f)
			opaqueImg.SetNRGBA(x, y, color.NRGBA{
				R: uint8(min(255, x*255/400+noise)),
				G: uint8(min(255, y*255/400+noise)),
				B: uint8(min(255, (x+y)*127/400+noise)),
				A: 255,
			})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, opaqueImg); err != nil {
		t.Fatal(err)
	}
	pngB64 := base64.StdEncoding.EncodeToString(pngBuf.Bytes())

	outB64, outMime := compactThumbnailJPEG(pngB64, "image/png", 400)
	if outMime != "image/jpeg" {
		t.Fatalf("expected image/jpeg for opaque thumbnail, got %q", outMime)
	}
	jpgBytes, err := base64.StdEncoding.DecodeString(outB64)
	if err != nil {
		t.Fatal(err)
	}
	if len(jpgBytes) >= pngBuf.Len()/2 {
		t.Fatalf("expected >50%% reduction: png=%dB jpg=%dB", pngBuf.Len(), len(jpgBytes))
	}
	decoded, err := jpeg.Decode(bytes.NewReader(jpgBytes))
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Bounds().Dx() != 400 || decoded.Bounds().Dy() != 400 {
		t.Fatalf("dimensions changed: got %v, want 400x400", decoded.Bounds())
	}
	t.Logf("opaque thumbnail: png=%dB -> jpg=%dB (%.1f%% smaller)", pngBuf.Len(), len(jpgBytes), 100*(1-float64(len(jpgBytes))/float64(pngBuf.Len())))

	// 2. Transparent PNG must remain PNG to preserve alpha.
	alphaImg := image.NewNRGBA(image.Rect(0, 0, 128, 128))
	for y := range 128 {
		for x := range 128 {
			alphaImg.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 2), G: uint8(y * 2), B: 120, A: 128})
		}
	}
	var alphaBuf bytes.Buffer
	if err := png.Encode(&alphaBuf, alphaImg); err != nil {
		t.Fatal(err)
	}
	alphaB64 := base64.StdEncoding.EncodeToString(alphaBuf.Bytes())
	gotB64, gotMime := compactThumbnailJPEG(alphaB64, "image/png", 128)
	if gotMime != "image/png" || gotB64 != alphaB64 {
		t.Fatalf("expected transparent PNG to stay image/png, got %q", gotMime)
	}
}
