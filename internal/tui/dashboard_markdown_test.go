package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/dynatrace-oss/dtui/internal/tui/catalog"
	"github.com/dynatrace-oss/dtui/internal/tui/theme"
)

func TestMarkdownTooComplex(t *testing.T) {
	var nestedList strings.Builder
	for depth := range 9 {
		nestedList.WriteString(strings.Repeat("  ", depth))
		nestedList.WriteString("- item\n")
	}
	flat := "Paragraphs with ordinary words.\n\n" +
		"- shallow list\n  - nested item\n\n" +
		"| name | value |\n| --- | --- |\n| synthetic | 42 |\n\n" +
		"```\nsynthetic code block\n```\n\n"
	flat += strings.Repeat("ordinary paragraph words and values\n\n", 600)
	flat = flat[:16*1024]
	repeatedQuotes := strings.Repeat(strings.Repeat("> ", 8)+"x\n\n", 4096/20)
	repeatedQuotes += strings.Repeat(" ", 4096-len(repeatedQuotes))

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
			text:       nestedList.String(),
			tooComplex: true,
		},
		{
			name:       "indented fence does not hide blockquotes",
			text:       "\n    ```\n" + strings.Repeat("> ", 40) + "x",
			tooComplex: true,
		},
		{
			name:       "backtick in fence info does not hide blockquotes",
			text:       "``` info ` tick\n" + strings.Repeat("> ", 40) + "x",
			tooComplex: true,
		},
		{
			name: "deep blockquote inside fence",
			text: "```\n" + strings.Repeat("> ", 16) + "x\n```",
		},
		{
			name:       "repeated eight-deep quote blocks exceed cost budget",
			text:       repeatedQuotes,
			tooComplex: true,
		},
		{name: "plain 16 KiB document", text: flat},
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
	if got := markdownASTMetrics("> > - x").maxDepth; got != 3 {
		t.Errorf("markdown AST depth for combined containers = %d, want 3", got)
	}
}

func TestMarkdownCostThresholdIsInclusive(t *testing.T) {
	var input strings.Builder
	remaining := maxMarkdownCost
	for remaining > 0 {
		if input.Len() > 0 {
			input.WriteByte(' ')
			remaining--
		}
		wordLength := min(maxMarkdownTokenRunes, remaining)
		input.WriteString(strings.Repeat("x", wordLength))
		remaining -= wordLength
	}
	if got := markdownASTMetrics(input.String()).cost; got != maxMarkdownCost {
		t.Fatalf("markdown AST cost = %d, want exact budget %d", got, maxMarkdownCost)
	}
	if markdownTooComplex(input.String()) {
		t.Fatal("markdown at the exact cost budget was rejected")
	}
}

func TestAddMarkdownCostUsesDepthSquaredWeightAndInclusiveBudget(t *testing.T) {
	for _, depth := range []int{0, 2, 4, 6, 8} {
		metrics := markdownCostMetrics{}
		if addMarkdownCost(&metrics, 3, depth) {
			t.Fatalf("addMarkdownCost rejected depth %d below the budget", depth)
		}
		want := 3 * (depth + 1) * (depth + 1)
		if metrics.cost != want {
			t.Errorf("cost at depth %d = %d, want %d", depth, metrics.cost, want)
		}
	}

	metrics := markdownCostMetrics{cost: maxMarkdownCost - 4}
	if addMarkdownCost(&metrics, 1, 1) || metrics.cost != maxMarkdownCost {
		t.Fatalf("exact-cost addition = (%d, %t), want (%d, false)",
			metrics.cost, metrics.cost > maxMarkdownCost, maxMarkdownCost)
	}
	if !addMarkdownCost(&metrics, 1, 0) || metrics.cost != maxMarkdownCost+1 {
		t.Fatalf("over-budget addition = (%d), want %d and rejected",
			metrics.cost, maxMarkdownCost+1)
	}
	metrics = markdownCostMetrics{cost: maxMarkdownCost - 2}
	if !addMarkdownCost(&metrics, 1, 1) || metrics.cost != maxMarkdownCost+1 {
		t.Fatalf("saturated over-budget addition = (%d), want %d and rejected",
			metrics.cost, maxMarkdownCost+1)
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
			rendered, err := renderGlamourMarkdown(tt.text, 80, "light")
			if !errors.Is(err, errMarkdownTooComplex) || rendered != "" {
				t.Fatalf("renderGlamourMarkdown() = (%q, %v), want empty output and complexity error", rendered, err)
			}
		})
	}
}

func TestDashboardMarkdownPathologicalInputsShowPlainTextFallback(t *testing.T) {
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
				rendered := ansi.Strip(strings.Join(completeMarkdownTileForTest(t, st, 80, 6, zoomed), "\n"))
				if !strings.Contains(rendered, "shown as plain text (markdown too complex)") {
					t.Errorf("complex markdown was not marked as plain text: %q", rendered[:min(len(rendered), 200)])
				}
			})
		}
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
		ansi.Strip(strings.Join(completeMarkdownTileForTest(t, complex, 20, 6, true), "\n")),
		"\n",
	)
	complexNote := strings.Join(wrapLines("shown as plain text (markdown too complex)", 20), "\n")
	if !strings.HasPrefix(strings.Join(complexLines, "\n"), complexNote) {
		t.Fatalf("plain-text note was not wrapped at the top of zoom: %q", strings.Join(complexLines, "\n"))
	}
	gridLines := ansi.Strip(strings.Join(completeMarkdownTileForTest(t, complex, 80, 1, false), "\n"))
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
		ansi.Strip(strings.Join(completeMarkdownTileForTest(t, truncated, 20, 6, true), "\n")),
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

	rendered := strings.Join(completeMarkdownTileForTest(t, st, 80, 6, true), "\n")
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

	grid := strings.Join(completeMarkdownTileForTest(t, st, 80, 6, false), "\n")
	if strings.Contains(grid, zoomTail) {
		t.Fatalf("grid render unexpectedly contains its tail marker:\n%s", grid)
	}
	if !st.mdCaches[0].valid || st.mdCaches[0].key.width != 80 || st.mdCaches[0].key.zoomed {
		t.Fatalf("grid render was not stored in the grid cache: %+v", st.mdCaches[0])
	}
	if strings.Contains(st.mdCaches[0].key.input, zoomTail) || strings.Contains(st.mdCaches[0].rendered, zoomTail) {
		t.Fatal("grid cache unexpectedly contains content beyond its input cap")
	}
	zoom := ansi.Strip(strings.Join(completeMarkdownTileForTest(t, st, 80, 6, true), "\n"))
	if !strings.Contains(zoom, zoomTail) {
		t.Fatalf("zoom reused the capped grid render and lost its tail marker (rendered %d characters)", len(zoom))
	}
	if !st.mdCaches[1].valid || st.mdCaches[1].key.width != 80 || !st.mdCaches[1].key.zoomed {
		t.Fatalf("zoom render was not stored in the zoom cache: %+v", st.mdCaches[1])
	}
}

func TestVulnerabilityMarkdownComplexFallbackUsesSafeText(t *testing.T) {
	raw := strings.Repeat("> ", 9) + "synthetic\x00description"
	lines := renderMarkdown(raw, 40)
	if len(lines) < 2 {
		t.Fatalf("complex fallback lines = %q, want note and body", lines)
	}
	if !strings.Contains(ansi.Strip(lines[0]), "shown as plain text (markdown too complex)") {
		t.Fatalf("complex fallback note missing: %q", lines[0])
	}
	if !strings.Contains(ansi.Strip(strings.Join(lines, "\n")), "␀") {
		t.Fatalf("plain-text fallback did not sanitize the control character: %q", lines)
	}
	want := strings.Split(wrap(catalog.SafeText(raw), 40), "\n")
	got := strings.Split(ansi.Strip(strings.Join(lines[1:], "\n")), "\n")
	if len(got) != len(want) {
		t.Fatalf("plain fallback has %d lines, want %d: %q", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != " "+want[i] {
			t.Errorf("plain fallback line %d = %q, want sanitized line %q", i, got[i], want[i])
		}
	}
}

func TestDashboardMarkdownStaleResultAfterDocumentReloadIsIgnored(t *testing.T) {
	st := &tileRenderState{entry: catalog.DashboardTileEntry{
		ID: "synthetic-markdown",
		Tile: catalog.DashboardTile{
			Type: "markdown", Content: "Synthetic normal markdown.",
		},
	}}
	v := newMarkdownTileTestView(st, false)
	renderMarkdownTile(st, 80, 6, false)
	result := markdownResultForTest(t, v.drainMarkdownJobs())

	generation := v.documentGeneration
	v.loadDocument()
	if v.documentGeneration <= generation {
		t.Fatalf("document generation after reload = %d, want greater than %d",
			v.documentGeneration, generation)
	}
	v.Update(result)
	if st.mdCaches[0].valid {
		t.Fatal("markdown result from the previous document was cached")
	}
	if len(st.mdInFlight) != 0 {
		t.Fatalf("stale in-flight job was not cleared: %+v", st.mdInFlight)
	}
}

func TestDashboardMarkdownViewOnlyJobDrainsOnSpinnerUpdate(t *testing.T) {
	initialSpinner := theme.Spin()
	t.Cleanup(func() {
		for theme.Spin() != initialSpinner {
			theme.Tick()
		}
	})

	doc := syntheticDashboardDoc(t, 1)
	entry := doc.Tiles["1"]
	entry.Type = "markdown"
	entry.Content = "Synthetic markdown queued by View."
	doc.Tiles["1"] = entry

	v := newDashboardView(&dataSource{}, "dashboard-synthetic-markdown", "Synthetic markdown", nil, catalog.DefaultTimeframe)
	v.doc = doc
	v.markdownStyle = glamourMarkdownStyle()
	v.buildTiles()
	v.View(80, 24)
	if v.tiles[0].mdPending[0] == nil {
		t.Fatal("View did not register a pending markdown job")
	}
	if !v.Busy() {
		t.Fatal("pending markdown job did not make the dashboard busy")
	}

	a := &app{stack: []viewModel{v}, spinning: true}
	cmd := a.dispatch(spinnerTickMsg{})
	if cmd == nil {
		t.Fatal("spinner update did not return commands")
	}
	if v.tiles[0].mdPending[0] != nil || len(v.tiles[0].mdInFlight) != 1 {
		t.Fatalf("spinner update did not drain the View-only job: pending=%v in-flight=%v",
			v.tiles[0].mdPending[0], v.tiles[0].mdInFlight)
	}
	if !v.Busy() {
		t.Fatal("in-flight markdown job did not keep the dashboard busy")
	}
}

func TestDashboardMarkdownResultRoutesToCoveredView(t *testing.T) {
	st := &tileRenderState{entry: catalog.DashboardTileEntry{
		ID: "synthetic-markdown",
		Tile: catalog.DashboardTile{
			Type: "markdown", Content: "Synthetic markdown rendered off-update.",
		},
	}}
	v := newMarkdownTileTestView(st, false)
	renderMarkdownTile(st, 80, 6, false)
	result := markdownResultForTest(t, v.drainMarkdownJobs())

	a := &app{stack: []viewModel{v, newHomeView(v.ds, v.tf)}}
	a.dispatch(result)
	if !st.mdCaches[0].valid {
		t.Fatal("markdown result was not routed to the covered dashboard")
	}
	if len(st.mdInFlight) != 0 {
		t.Fatalf("routed markdown job remained in flight: %+v", st.mdInFlight)
	}
}

func TestDashboardMarkdownStaleWidthResultQueuesCurrentRender(t *testing.T) {
	st := &tileRenderState{entry: catalog.DashboardTileEntry{
		ID: "synthetic-markdown",
		Tile: catalog.DashboardTile{
			Type: "markdown", Content: "Synthetic markdown.",
		},
	}}
	v := newMarkdownTileTestView(st, false)
	renderMarkdownTile(st, 80, 6, false)
	staleResult := markdownResultForTest(t, v.drainMarkdownJobs())
	renderMarkdownTile(st, 60, 6, false)

	a := &app{stack: []viewModel{v, newHomeView(v.ds, v.tf)}}
	cmd := a.dispatch(staleResult)
	if cmd == nil {
		t.Fatal("stale result update did not return the current-width render command")
	}
	driveGalleryAppCmd(a, cmd)
	if !st.mdCaches[0].valid || st.mdCaches[0].key.width != 60 {
		t.Fatalf("current-width render was not cached after stale result: %+v", st.mdCaches[0])
	}
}

func TestDashboardMarkdownResultRejectsOutOfRangeTileIndices(t *testing.T) {
	st := &tileRenderState{entry: catalog.DashboardTileEntry{
		ID: "synthetic-markdown",
		Tile: catalog.DashboardTile{
			Type: "markdown", Content: "Synthetic markdown.",
		},
	}}
	v := newMarkdownTileTestView(st, false)
	for _, index := range []int{-1, len(v.tiles)} {
		v.Update(markdownRenderMsg{
			view:               v,
			documentGeneration: v.documentGeneration,
			tileIndex:          index,
		})
	}
	if st.mdCaches[0].valid {
		t.Fatal("out-of-range markdown result was cached")
	}
}

func TestDashboardMarkdownDefaultsToLightStyle(t *testing.T) {
	st := &tileRenderState{entry: catalog.DashboardTileEntry{
		ID: "synthetic-markdown",
		Tile: catalog.DashboardTile{
			Type: "markdown", Content: "Synthetic markdown.",
		},
	}}
	renderMarkdownTile(st, 80, 6, false)
	if st.mdRequested[0].style != "light" {
		t.Fatalf("default markdown style = %q, want light", st.mdRequested[0].style)
	}
}

func TestDashboardMarkdownResultDoesNotResumeInactiveGeneration(t *testing.T) {
	for _, state := range []string{"suspended", "cancelled"} {
		t.Run(state, func(t *testing.T) {
			var calls []string
			ds := &dataSource{runFn: func(query string) ([]map[string]any, error) {
				calls = append(calls, query)
				return []map[string]any{{"option": "synthetic"}}, nil
			}}
			doc := syntheticDashboardDoc(t, 2)
			markdown := doc.Tiles["1"]
			markdown.Type = "markdown"
			markdown.Content = "Synthetic markdown queued before suspension."
			doc.Tiles["1"] = markdown
			doc.Variables = []catalog.DashboardVariable{{
				Key:   "SyntheticOptions",
				Type:  "query",
				Input: "fetch spans | fields option",
			}}

			v := newDashboardView(ds, "dashboard-synthetic-inactive-markdown", "Synthetic", nil, catalog.DefaultTimeframe)
			v.doc = doc
			v.markdownStyle = glamourMarkdownStyle()
			v.documentGeneration = 1
			v.buildTiles()
			v.initVariables()
			v.beginGeneration()
			t.Cleanup(func() {
				if v.generationCancel != nil {
					v.generationCancel()
				}
				if v.viewCancel != nil {
					v.viewCancel()
				}
			})

			v.View(80, 24)
			renderCmd := v.Update(spinnerTickMsg{})
			result := markdownResultForTest(t, renderCmd)
			if len(v.tiles[0].mdInFlight) != 1 {
				t.Fatalf("markdown render was not in flight before navigation: %+v", v.tiles[0].mdInFlight)
			}
			renderMarkdownTile(v.tiles[0], 60, 6, false)
			pendingRender := v.tiles[0].mdPending[0]
			if pendingRender == nil {
				t.Fatal("width change did not queue a second markdown render")
			}

			generationCtx := v.generationCtx
			if state == "suspended" {
				v.Suspend()
			} else {
				v.generationCancel()
			}

			a := &app{ds: ds, stack: []viewModel{v}}
			cmd := a.dispatch(result)
			if cmd != nil {
				driveGalleryAppCmd(a, cmd)
			}
			if cmd != nil {
				t.Error("inactive dashboard returned a command")
			}
			if len(calls) != 0 {
				t.Errorf("inactive dashboard executed %d background queries: %v", len(calls), calls)
			}
			if len(v.tiles[0].mdInFlight) != 0 {
				t.Errorf("markdown in-flight bookkeeping was not cleared: %+v", v.tiles[0].mdInFlight)
			}
			if v.tiles[0].mdPending[0] != pendingRender {
				t.Error("inactive dashboard drained a pending markdown render")
			}

			if state == "suspended" {
				if !v.suspended {
					t.Error("markdown result resumed the suspended dashboard")
				}
			} else {
				if v.suspended || v.generationCtx != generationCtx || generationCtx.Err() == nil {
					t.Error("markdown result resumed the cancelled dashboard generation")
				}
			}
		})
	}
}

func TestDashboardMarkdownDoesNotQueueDuplicateConcurrentJobs(t *testing.T) {
	st := &tileRenderState{entry: catalog.DashboardTileEntry{
		ID: "synthetic-markdown",
		Tile: catalog.DashboardTile{
			Type: "markdown", Content: "Synthetic markdown.",
		},
	}}
	v := newMarkdownTileTestView(st, false)
	renderMarkdownTile(st, 80, 6, false)
	pending := st.mdPending[0]
	renderMarkdownTile(st, 80, 6, false)
	if st.mdPending[0] != pending {
		t.Fatal("same cache key replaced or duplicated its pending job")
	}
	if pending == nil {
		t.Fatal("markdown cache miss did not queue a pending job")
	}

	v.drainMarkdownJobs()
	renderMarkdownTile(st, 80, 6, false)
	if st.mdPending[0] != nil || len(st.mdInFlight) != 1 {
		t.Fatalf("same key queued while in flight: pending=%v in-flight=%v",
			st.mdPending[0], st.mdInFlight)
	}
}

func completeMarkdownTileForTest(t *testing.T, st *tileRenderState, width, maxLines int, zoomed bool) []string {
	t.Helper()
	v := newMarkdownTileTestView(st, zoomed)

	placeholder := renderMarkdownTile(st, width, maxLines, zoomed)
	if strings.Contains(ansi.Strip(strings.Join(placeholder, "\n")), "rendering markdown…") {
		driveCmd(v, v.drainMarkdownJobs())
	}
	return renderMarkdownTile(st, width, maxLines, zoomed)
}

func newMarkdownTileTestView(st *tileRenderState, zoomed bool) *dashboardView {
	v := newDashboardView(&dataSource{}, "dashboard-synthetic-markdown", "Synthetic markdown", nil, catalog.DefaultTimeframe)
	v.doc = &catalog.DashboardDoc{}
	v.documentGeneration = 1
	v.markdownStyle = glamourMarkdownStyle()
	v.tiles = []*tileRenderState{st}
	v.focus = 0
	v.zoomed = zoomed
	st.markdownStyle = v.markdownStyle
	return v
}

func markdownResultForTest(t *testing.T, cmd tea.Cmd) markdownRenderMsg {
	t.Helper()
	if cmd == nil {
		t.Fatal("expected a markdown job command")
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		if len(batch) != 1 {
			t.Fatalf("markdown job batch has %d commands, want one", len(batch))
		}
		msg = batch[0]()
	}
	result, ok := msg.(markdownRenderMsg)
	if !ok {
		t.Fatalf("markdown command returned %T, want markdownRenderMsg", msg)
	}
	return result
}
