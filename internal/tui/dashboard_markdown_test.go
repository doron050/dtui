package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/dynatrace-oss/dtui/internal/tui/catalog"
)

func TestShortenLongMarkdownTokens(t *testing.T) {
	longASCII := strings.Repeat("x", 300)
	longMultibyte := strings.Repeat("界", 300)
	tests := []struct {
		name string
		text string
		want string
	}{
		{name: "short unchanged", text: "short text\nwith words", want: "short text\nwith words"},
		{name: "long token", text: longASCII, want: strings.Repeat("x", maxMarkdownTokenRunes-1) + "…"},
		{name: "multibyte token", text: longMultibyte, want: strings.Repeat("界", maxMarkdownTokenRunes-1) + "…"},
		{
			name: "whitespace preserved",
			text: "left \t\n" + longASCII + "\r\n right",
			want: "left \t\n" + strings.Repeat("x", maxMarkdownTokenRunes-1) + "…\r\n right",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := shortenLongMarkdownTokens(tt.text); got != tt.want {
				t.Fatalf("shortenLongMarkdownTokens() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDashboardMarkdownPathologicalInputsRenderQuickly(t *testing.T) {
	tests := []struct {
		name string
		raw  string
	}{
		{
			name: "data URI image",
			raw:  "![synthetic](data:image/png;base64," + strings.Repeat("A", 200*1024) + ")",
		},
		{name: "single no-space token", raw: strings.Repeat("x", 200*1024)},
	}
	for _, tt := range tests {
		for _, zoomed := range []bool{false, true} {
			zoomed := zoomed
			t.Run(fmt.Sprintf("%s/zoom=%t", tt.name, zoomed), func(t *testing.T) {
				st := &tileRenderState{entry: catalog.DashboardTileEntry{
					ID: "synthetic-markdown",
					Tile: catalog.DashboardTile{
						Type: "markdown", Content: tt.raw,
					},
				}}
				start := time.Now()
				_ = renderMarkdownTile(st, 80, 6, zoomed)
				elapsed := time.Since(start)
				t.Logf("rendered %d bytes in %s (zoom=%t)", len(tt.raw), elapsed, zoomed)
				if elapsed > 2*time.Second {
					t.Errorf("rendering pathological markdown took %s, want under 2s", elapsed)
				}
			})
		}
	}
}

func TestTruncateDashboardMarkdownUsesRuneBoundaryAndNearbyNewline(t *testing.T) {
	const firstLine = "synthetic paragraph\n"
	input := firstLine + strings.Repeat("界", 8)
	got, truncated := truncateDashboardMarkdown(input, len(firstLine)+4)
	if !truncated || got != firstLine {
		t.Fatalf("truncated markdown = %q, truncated=%t, want %q and true", got, truncated, firstLine)
	}

	input = strings.Repeat("界", 4)
	got, truncated = truncateDashboardMarkdown(input, 4)
	if !truncated || got != "界" {
		t.Fatalf("rune-boundary markdown = %q, truncated=%t, want one complete rune and true", got, truncated)
	}
}

func TestDashboardMarkdownZoomTruncationNotice(t *testing.T) {
	raw := strings.Repeat("Synthetic paragraph with several ordinary words for linear rendering behavior.\n\n", 1400)
	if len(raw) < 100*1024 {
		t.Fatalf("test markdown is %d bytes, want at least 100 KiB", len(raw))
	}
	st := &tileRenderState{entry: catalog.DashboardTileEntry{
		ID: "synthetic-markdown",
		Tile: catalog.DashboardTile{
			Type: "markdown", Content: raw,
		},
	}}

	start := time.Now()
	rendered := strings.Join(renderMarkdownTile(st, 80, 6, true), "\n")
	elapsed := time.Since(start)
	if elapsed > 2*time.Second {
		t.Errorf("rendering 100 KiB of normal markdown took %s, want under 2s", elapsed)
	}
	rendered = ansi.Strip(rendered)
	if !strings.Contains(rendered, "markdown truncated (") ||
		!strings.Contains(rendered, "press o to open in the browser") {
		t.Fatalf("zoomed markdown is missing the truncation note (rendered %d characters)", len(rendered))
	}
}

func TestDashboardMarkdownZoomDoesNotReuseGridRender(t *testing.T) {
	const zoomTail = "synthetic zoom-only tail marker"
	raw := strings.Repeat("Synthetic grid paragraph with several ordinary words.\n", 180) + zoomTail
	st := &tileRenderState{entry: catalog.DashboardTileEntry{
		ID: "synthetic-markdown",
		Tile: catalog.DashboardTile{
			Type: "markdown", Content: raw,
		},
	}}

	grid := strings.Join(renderMarkdownTile(st, 80, 6, false), "\n")
	if strings.Contains(grid, zoomTail) {
		t.Fatalf("grid render unexpectedly contains its tail marker:\n%s", grid)
	}
	if !st.mdCaches[0].valid || st.mdCaches[0].key != (markdownRenderCacheKey{width: 80}) {
		t.Fatalf("grid render was not stored in the grid cache: %+v", st.mdCaches[0])
	}
	if strings.Contains(st.mdCaches[0].rendered, zoomTail) {
		t.Fatal("grid cache unexpectedly contains content beyond its input cap")
	}
	zoom := ansi.Strip(strings.Join(renderMarkdownTile(st, 80, 6, true), "\n"))
	if !strings.Contains(zoom, zoomTail) {
		t.Fatalf("zoom reused the capped grid render and lost its tail marker (rendered %d characters)", len(zoom))
	}
	if !st.mdCaches[1].valid || st.mdCaches[1].key != (markdownRenderCacheKey{width: 80, zoomed: true}) {
		t.Fatalf("zoom render was not stored in the zoom cache: %+v", st.mdCaches[1])
	}
}
