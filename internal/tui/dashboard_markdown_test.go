package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/dynatrace-oss/dtui/internal/tui/catalog"
)

func TestMarkdownTooComplex(t *testing.T) {
	tests := []struct {
		name       string
		text       string
		tooComplex bool
	}{
		{
			name: "depth eight blockquote",
			text: strings.Repeat("> ", 8) + "x",
		},
		{
			name:       "depth nine blockquote",
			text:       strings.Repeat("> ", 9) + "x",
			tooComplex: true,
		},
		{
			name:       "depth nine nested list",
			text:       strings.Repeat("  ", 9) + "- x",
			tooComplex: true,
		},
		{
			name: "deep blockquote inside fence",
			text: "```\n" + strings.Repeat("> ", 16) + "x\n```",
		},
		{name: "256-rune token", text: strings.Repeat("x", 256)},
		{
			name:       "257-rune token",
			text:       strings.Repeat("x", 257),
			tooComplex: true,
		},
		{name: "ordinary paragraphs", text: "first paragraph with several words\n\nsecond paragraph with more words"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := markdownTooComplex(tt.text); got != tt.tooComplex {
				t.Fatalf("markdownTooComplex() = %t, want %t", got, tt.tooComplex)
			}
		})
	}
	if got := markdownContainerDepth("> > - x"); got != 3 {
		t.Errorf("markdownContainerDepth(quoted list) = %d, want 3", got)
	}
	if got := markdownContainerDepth("    - x"); got != 3 {
		t.Errorf("markdownContainerDepth(indented list) = %d, want 3", got)
	}
}

func TestMarkdownContainerDepthMarkerSyntax(t *testing.T) {
	for _, tc := range []struct {
		line string
		want int
	}{
		{line: ">", want: 1},
		{line: ">> x", want: 2},
		{line: ">x", want: 1},
		{line: "-", want: 0},
		{line: "-x", want: 0},
		{line: "-\tx", want: 1},
		{line: "0. x", want: 1},
		{line: "9) x", want: 1},
		{line: "1.\tx", want: 1},
		{line: "123456789. x", want: 1},
		{line: "> 123456789. x", want: 2},
		{line: "123", want: 0},
		{line: "1.", want: 0},
		{line: "1, x", want: 0},
		{line: "1.x", want: 0},
		{line: "1234567890. x", want: 0},
		{line: "a. x", want: 0},
	} {
		if got := markdownContainerDepth(tc.line); got != tc.want {
			t.Errorf("markdownContainerDepth(%q) = %d, want %d", tc.line, got, tc.want)
		}
	}
}

func TestRenderGlamourMarkdownRejectsComplexInput(t *testing.T) {
	tests := []struct {
		name string
		text string
	}{
		{name: "long token", text: strings.Repeat("x", maxMarkdownTokenRunes+1)},
		{name: "deep blockquote", text: strings.Repeat("> ", 9) + "x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rendered, err := renderGlamourMarkdown(tt.text, 80)
			if !errors.Is(err, errMarkdownTooComplex) || rendered != "" {
				t.Fatalf("renderGlamourMarkdown() = (%q, %v), want empty output and complexity error", rendered, err)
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
				rendered := ansi.Strip(strings.Join(renderMarkdownTile(st, 80, 6, zoomed), "\n"))
				elapsed := time.Since(start)
				t.Logf("rendered %d bytes in %s (zoom=%t)", len(tt.raw), elapsed, zoomed)
				if elapsed > 2*time.Second {
					t.Errorf("rendering pathological markdown took %s, want under 2s", elapsed)
				}
				if !strings.Contains(rendered, "shown as plain text (markdown too complex)") {
					t.Errorf("complex markdown was not marked as plain text: %q", rendered[:min(len(rendered), 200)])
				}
			})
		}
	}
}

func TestDashboardMarkdownZoomEightDeepListRendersQuickly(t *testing.T) {
	const limit = 16 * 1024
	line := "              - x\n"
	raw := strings.Repeat(line, limit/len(line))
	remaining := limit - len(raw)
	if remaining > 0 {
		raw += strings.Repeat(" ", remaining-1) + "x"
	}
	if len(raw) != limit || markdownTooComplex(raw) {
		t.Fatalf("test markdown length=%d tooComplex=%t, want exactly %d and false",
			len(raw), markdownTooComplex(raw), limit)
	}
	st := &tileRenderState{entry: catalog.DashboardTileEntry{
		ID: "synthetic-eight-deep-list",
		Tile: catalog.DashboardTile{
			Type: "markdown", Content: raw,
		},
	}}
	start := time.Now()
	_ = renderMarkdownTile(st, 80, 6, true)
	elapsed := time.Since(start)
	t.Logf("rendered 16 KiB eight-deep list in %s", elapsed)
	if elapsed > 2*time.Second {
		t.Fatalf("rendering 16 KiB eight-deep list took %s, want under 2s", elapsed)
	}
	if strings.Contains(ansi.Strip(st.mdCaches[1].rendered), "shown as plain text") {
		t.Fatal("8-deep nested list should remain below the complexity threshold")
	}
}

func TestDashboardMarkdownInputLimit(t *testing.T) {
	for _, tc := range []struct {
		name     string
		width    int
		maxLines int
		zoomed   bool
		want     int
	}{
		{name: "minimum grid budget", width: 80, maxLines: 6, want: 4096},
		{name: "grid budget", width: 100, maxLines: 9, want: 7200},
		{name: "clamped grid dimensions", width: 5000, maxLines: 500, want: 1000 * 200 * 8},
		{name: "zoom budget", width: 80, maxLines: 6, zoomed: true, want: 16 * 1024},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := dashboardMarkdownInputLimit(tc.width, tc.maxLines, tc.zoomed); got != tc.want {
				t.Fatalf("dashboardMarkdownInputLimit(%d, %d, %t) = %d, want %d",
					tc.width, tc.maxLines, tc.zoomed, got, tc.want)
			}
		})
	}
}

func TestMarkdownKilobytesRoundsUp(t *testing.T) {
	for _, tc := range []struct {
		size int
		want int
	}{
		{size: 0, want: 0},
		{size: 1, want: 1},
		{size: 1024, want: 1},
		{size: 1025, want: 2},
	} {
		if got := markdownKilobytes(tc.size); got != tc.want {
			t.Errorf("markdownKilobytes(%d) = %d, want %d", tc.size, got, tc.want)
		}
	}
}

func TestDashboardMarkdownNotesAppearFirstAndWrap(t *testing.T) {
	complex := &tileRenderState{entry: catalog.DashboardTileEntry{
		ID: "synthetic-complex-note",
		Tile: catalog.DashboardTile{
			Type: "markdown", Content: strings.Repeat("> ", 9) + "synthetic content",
		},
	}}
	complexLines := strings.Split(
		ansi.Strip(strings.Join(renderMarkdownTile(complex, 20, 6, true), "\n")),
		"\n",
	)
	complexNote := strings.Join(wrapLines("shown as plain text (markdown too complex)", 20), "\n")
	if !strings.HasPrefix(strings.Join(complexLines, "\n"), complexNote) {
		t.Fatalf("plain-text note was not wrapped at the top of zoom: %q", strings.Join(complexLines, "\n"))
	}
	gridLines := ansi.Strip(strings.Join(renderMarkdownTile(complex, 80, 1, false), "\n"))
	if lines := strings.Split(gridLines, "\n"); len(lines) != 1 ||
		!strings.Contains(lines[0], "shown as plain text (markdown too complex)") {
		t.Fatalf("grid notes must count toward maxLines: %q", gridLines)
	}

	raw := strings.Repeat("synthetic words in a normal paragraph\n", 700)
	truncated := &tileRenderState{entry: catalog.DashboardTileEntry{
		ID: "synthetic-truncation-note",
		Tile: catalog.DashboardTile{
			Type: "markdown", Content: raw,
		},
	}}
	shown, _ := truncateDashboardMarkdown(strings.TrimSpace(raw), maxZoomMarkdownBytes)
	wantTruncation := fmt.Sprintf(
		"markdown truncated (showing %d of %d KB); press o for the full tile",
		markdownKilobytes(len(shown)),
		markdownKilobytes(len(raw)),
	)
	truncationLines := strings.Split(
		ansi.Strip(strings.Join(renderMarkdownTile(truncated, 20, 6, true), "\n")),
		"\n",
	)
	truncationNote := strings.Join(wrapLines(wantTruncation, 20), "\n")
	if !strings.HasPrefix(strings.Join(truncationLines, "\n"), truncationNote) {
		t.Fatalf("truncation note was not wrapped at the top of zoom: %q", strings.Join(truncationLines, "\n"))
	}
	for _, tc := range []struct {
		lines     []string
		noteLines []string
	}{
		{lines: complexLines, noteLines: wrapLines("shown as plain text (markdown too complex)", 20)},
		{lines: truncationLines, noteLines: wrapLines(wantTruncation, 20)},
	} {
		if len(tc.noteLines) < 2 || len(tc.lines) < len(tc.noteLines) {
			t.Fatalf("expected note to wrap to multiple lines at width 20: %q", tc.lines)
		}
		for i, noteLine := range tc.noteLines {
			if tc.lines[i] != noteLine {
				t.Fatalf("note line %d = %q, want %q", i, tc.lines[i], noteLine)
			}
			if ansi.StringWidth(tc.lines[i]) > 20 {
				t.Fatalf("note line exceeds width 20: %q", tc.lines[i])
			}
		}
	}
}

func TestTruncateDashboardMarkdownUsesRuneBoundaryAndNearbyNewline(t *testing.T) {
	if got, truncated := truncateDashboardMarkdown("1234", 4); got != "1234" || truncated {
		t.Fatalf("len==limit gave (%q, %t), want unchanged and not truncated", got, truncated)
	}
	if got, truncated := truncateDashboardMarkdown("12345", 4); got != "1234" || !truncated {
		t.Fatalf("len==limit+1 gave (%q, %t), want first four bytes and truncated", got, truncated)
	}
	const lastCompleteLine = "first line\nsecond line\n"
	withNewline := lastCompleteLine + "trailing bytes"
	got, truncated := truncateDashboardMarkdown(withNewline, len(lastCompleteLine)+4)
	if !truncated || got != lastCompleteLine {
		t.Fatalf("newline truncation = (%q, %t), want %q and true", got, truncated, lastCompleteLine)
	}

	const firstLine = "synthetic paragraph\n"
	input := firstLine + strings.Repeat("界", 8)
	got, truncated = truncateDashboardMarkdown(input, len(firstLine)+4)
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
	lines := strings.Split(rendered, "\n")
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "markdown truncated (showing ") ||
		!strings.Contains(lines[0], "press o for the full tile") {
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
