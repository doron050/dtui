package tui

import (
	"context"
	"errors"
	"math"
	"math/bits"
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/dynatrace-oss/dtui/internal/tui/catalog"
)

var dashboardGallerySlugs = []string{
	"markdown-rich",
	"single-plain",
	"single-sparkline",
	"single-trend",
	"single-threshold",
	"meter-custom",
	"meter-field",
	"gauge",
	"line-multi",
	"area-series",
	"bar-series",
	"band-series",
	"bars-horizontal-grouped",
	"bars-horizontal-stacked",
	"bars-vertical-grouped",
	"bars-vertical-stacked",
	"pie-relative",
	"pie-absolute",
	"donut",
	"top-list",
	"honeycomb",
	"histogram",
	"heatmap-records",
	"heatmap-timeseries",
	"scatterplot",
	"treemap",
	"map-choropleth",
	"map-dot",
	"map-bubble",
	"map-connection",
	"table-rich",
	"raw",
	"record-list",
	"record-view",
	"code-tile",
	"davis-tile",
	"davis-copilot",
	"prompt-tile",
	"slo-tile",
	"explore-generated-query",
	"base-query-continuation",
	"timeframe-override",
	"segments-override",
	"error",
	"empty",
	"loading",
	"unknown-viz",
	"variable-modifiers",
}

func dashboardGalleryDoc(t *testing.T) *catalog.DashboardDoc {
	t.Helper()
	raw, err := os.ReadFile("testdata/dashboard-gallery.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := catalog.ParseDashboardDoc(raw)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func dashboardGalleryRun(dql string) ([]map[string]any, error) {
	if strings.Contains(dql, "synthetic.dashboard_options") {
		return []map[string]any{{"service": "checkout"}, {"service": "payments"}}, nil
	}
	slug := dashboardQuerySlug(dql)
	switch slug {
	case "single-plain":
		return []map[string]any{{"value": 42.5}}, nil
	case "single-sparkline", "single-trend":
		return []map[string]any{{"value": []any{5.0, 8.0, 7.0, 12.0}}}, nil
	case "single-threshold":
		return []map[string]any{{"errors": 12.0}}, nil
	case "meter-custom":
		return []map[string]any{{"value": 64.0}}, nil
	case "meter-field":
		return []map[string]any{{"value": 18.0, "floor": 5.0, "ceiling": 25.0}}, nil
	case "gauge":
		return []map[string]any{{"value": 72.0}}, nil
	case "line-multi":
		return []map[string]any{
			{"service": "checkout", "requests": []any{2.0, 4.0, 6.0, 5.0, 8.0}, "errors": []any{1.0, 2.0, nil, 2.5, 3.0}},
			{"service": "payments", "requests": []any{1.0, 3.0, 4.0, 6.0, 7.0}, "errors": []any{0.5, 1.0, 1.5, 2.0, 2.5}},
		}, nil
	case "area-series", "bar-series", "heatmap-timeseries":
		return []map[string]any{{
			"service": "checkout", "requests": []any{2.0, 3.0, 5.0, 4.0, 8.0},
			"timeframe": map[string]any{"start": "2026-07-15T10:00:00Z", "end": "2026-07-15T12:00:00Z"},
			"interval":  "1800000000000",
		}}, nil
	case "band-series":
		return []map[string]any{{
			"duration_min": []any{1.0, 2.0, 3.0, 2.0, 4.0},
			"duration_avg": []any{2.0, 3.0, 5.0, 4.0, 6.0},
			"duration_max": []any{3.0, 5.0, 7.0, 6.0, 8.0},
		}}, nil
	case "bars-horizontal-grouped", "bars-horizontal-stacked", "bars-vertical-grouped", "bars-vertical-stacked":
		return []map[string]any{
			{"service": "checkout", "environment": "synthetic", "errors": 12.0, "requests": 90.0},
			{"service": "payments", "environment": "staging", "errors": 5.0, "requests": 60.0},
		}, nil
	case "pie-relative", "pie-absolute", "donut", "top-list":
		return []map[string]any{
			{"service": "checkout", "requests": 60.0},
			{"service": "payments", "requests": 30.0},
			{"service": "catalog", "requests": 10.0},
		}, nil
	case "honeycomb":
		return []map[string]any{
			{"service": "checkout", "environment": "synthetic", "requests": 10.0},
			{"service": "payments", "environment": "staging", "requests": 20.0},
			{"service": "catalog", "environment": "synthetic", "requests": 30.0},
			{"service": "search", "environment": "staging", "requests": 40.0},
			{"service": "gateway", "environment": "synthetic", "requests": 50.0},
			{"service": "worker", "environment": "staging", "requests": 60.0},
		}, nil
	case "histogram":
		return []map[string]any{
			{"range": map[string]any{"start": "1000000", "end": "2000000"}, "count": 4.0},
			{"range": map[string]any{"start": "2000000", "end": "3000000"}, "count": 8.0},
			{"range": map[string]any{"start": "3000000", "end": "4000000"}, "count": 3.0},
		}, nil
	case "heatmap-records":
		return []map[string]any{
			{"bucket": "10:00", "service": "checkout", "count": 4.0},
			{"bucket": "11:00", "service": "checkout", "count": 8.0},
			{"bucket": "10:00", "service": "payments", "count": 2.0},
			{"bucket": "11:00", "service": "payments", "count": 6.0},
		}, nil
	case "scatterplot":
		return []map[string]any{
			{"latency": 10.0, "requests": 20.0},
			{"latency": 20.0, "requests": 35.0},
			{"latency": 30.0, "requests": 15.0},
			{"latency": 40.0, "requests": 60.0},
		}, nil
	case "treemap":
		return []map[string]any{
			{"service": "checkout", "requests": 60.0},
			{"service": "payments", "requests": 30.0},
			{"service": "catalog", "requests": 10.0},
		}, nil
	case "map-choropleth":
		return []map[string]any{{"country": "SYN", "service": "checkout", "requests": 50.0}}, nil
	case "map-dot":
		return []map[string]any{{"service": "checkout", "lat": 10.0, "lon": 20.0, "requests": 50.0}}, nil
	case "map-bubble":
		return []map[string]any{{"service": "payments", "lat": 30.0, "lon": 40.0, "requests": 75.0}}, nil
	case "map-connection":
		return []map[string]any{{"from": []any{10.0, 20.0}, "to": []any{30.0, 40.0}, "requests": 12.0}}, nil
	case "table-rich":
		return []map[string]any{
			{"service": "checkout", "requests": 42.0, "description": "[docs](https://example.invalid)", "trend": []any{2.0, 4.0, 8.0}, "secret": "hidden"},
			{"service": "payments", "requests": 20.0, "description": "synthetic row", "trend": []any{1.0, 2.0, 3.0}, "secret": "hidden"},
		}, nil
	case "raw":
		return []map[string]any{{"service": "checkout", "nested": map[string]any{"count": 2.0}}}, nil
	case "record-list":
		return []map[string]any{{"name": "first", "count": 1.0}, {"name": "second", "count": 2.0}}, nil
	case "record-view":
		return []map[string]any{{"name": "detail", "count": 3.0, "enabled": true}}, nil
	case "base-query-continuation":
		return []map[string]any{{"requests": 123.0}}, nil
	case "timeframe-override":
		return []map[string]any{{"value": 2.0}}, nil
	case "segments-override":
		return []map[string]any{{"value": 1.0}}, nil
	case "error":
		return nil, errors.New("synthetic query error")
	case "empty":
		return nil, nil
	case "loading":
		return []map[string]any{{"value": 1.0}}, nil
	case "unknown-viz":
		return []map[string]any{{"field": "fallback"}}, nil
	case "variable-modifiers":
		return []map[string]any{{"count": 5.0}}, nil
	default:
		return []map[string]any{{"service": "checkout", "requests": 5.0, "errors": 1.0}}, nil
	}
}

func dashboardQuerySlug(dql string) string {
	const marker = `tile == "`
	i := strings.Index(dql, marker)
	if i < 0 {
		return ""
	}
	value := dql[i+len(marker):]
	if end := strings.IndexByte(value, '"'); end >= 0 {
		return value[:end]
	}
	return ""
}

func dashboardGalleryView(t *testing.T) *dashboardView {
	t.Helper()
	raw, err := os.ReadFile("testdata/dashboard-gallery.json")
	if err != nil {
		t.Fatal(err)
	}
	ds := &dataSource{
		sources: map[string]Source{
			"dashboard-doc": func(_ context.Context, _ catalog.Scope, id string) ([]map[string]any, error) {
				return []map[string]any{{"id": id, "name": "Synthetic gallery", "content": string(raw)}}, nil
			},
		},
		runFn: dashboardGalleryRun,
	}
	v := newDashboardView(ds, "dashboard-synthetic-001", "Synthetic gallery", nil, catalog.DefaultTimeframe)
	driveCmd(v, v.Init())
	if v.Busy() {
		t.Fatal("gallery dashboard still has pending tiles")
	}
	return v
}

func TestDashboardGalleryUsesSyntheticIdentifiersAndComposesQueries(t *testing.T) {
	doc := dashboardGalleryDoc(t)
	if len(doc.Tiles) != len(dashboardGallerySlugs) {
		t.Fatalf("gallery has %d tiles, want %d", len(doc.Tiles), len(dashboardGallerySlugs))
	}
	if query := doc.QueryForTile(doc.Tiles["40"]); !strings.Contains(query, `"explore-generated-query"`) ||
		strings.Contains(query, "must-not-run") {
		t.Errorf("explore tile should execute its generated query: %q", query)
	}
	if query := doc.QueryForTile(doc.Tiles["41"]); !strings.Contains(query, "tile == \"base-query-continuation\"\n| summarize") {
		t.Errorf("base query continuation = %q", query)
	}
	if doc.Tiles["42"].Timeframe == nil || !doc.Tiles["42"].Timeframe.Enabled {
		t.Errorf("wrapped tile timeframe not enabled: %+v", doc.Tiles["42"].Timeframe)
	}
	for _, entry := range doc.OrderedTiles() {
		if strings.Contains(entry.ID, "dynatrace") || strings.Contains(entry.Tile.Title, "customer") {
			t.Fatalf("gallery contains non-synthetic identifier/name: %+v", entry)
		}
	}
}

func TestDashboardRendererFamilies(t *testing.T) {
	doc := dashboardGalleryDoc(t)
	cases := []struct {
		id   string
		want []string
	}{
		{"2", []string{"42.5"}},
		{"3", []string{"12"}},
		{"4", []string{"▲", "%"}},
		{"5", []string{"12"}},
		{"6", []string{"64"}},
		{"8", []string{"◜", "◝"}},
		{"9", []string{}},
		{"10", []string{}},
		{"11", []string{}},
		{"12", []string{"duration_min", "duration_max"}},
		{"13", []string{"checkout", "synthetic"}},
		{"14", []string{"checkout"}},
		{"15", []string{"check"}},
		{"16", []string{"payme"}},
		{"17", []string{"Other"}},
		{"18", []string{"60"}},
		{"19", []string{"total", "◉"}},
		{"20", []string{"1."}},
		{"21", []string{"⬢"}},
		{"22", []string{"range"}},
		{"23", []string{"10:00", "checkout"}},
		{"24", []string{}},
		{"25", []string{"latency ms", "requests"}},
		{"26", []string{"checkout"}},
		{"27", []string{"map → table", "SYN"}},
		{"28", []string{"map → table", "10"}},
		{"29", []string{"r=", "75"}},
		{"30", []string{"map → table", "→"}},
		{"31", []string{"SERVICE", "docs"}},
		{"32", []string{`"service"`, "nested"}},
		{"33", []string{"record 1/2", "first"}},
		{"34", []string{"record 1/1", "detail"}},
		{"35", []string{"JavaScript not executed"}},
		{"36", []string{"analysis is not executed"}},
		{"37", []string{"analysis is not executed"}},
		{"38", []string{"analysis is not executed"}},
		{"39", []string{"SLO-SYNTHETIC-01"}},
		{"40", []string{"checkout"}},
		{"41", []string{"123"}},
		{"42", []string{"2"}},
		{"43", []string{"1"}},
		{"44", []string{"synthetic query error"}},
		{"45", []string{"no data"}},
		{"47", []string{"fallback"}},
	}
	for _, tt := range cases {
		t.Run(tt.id, func(t *testing.T) {
			entry := doc.OrderedTiles()[mustTileIndex(t, doc, tt.id)]
			records, err := dashboardGalleryRun(doc.QueryForTile(entry.Tile))
			st := &tileRenderState{entry: entry, records: records, hasLoaded: true, err: err}
			lines := renderTileBody(st, 100, 30, true)
			got := ansi.Strip(strings.Join(lines, "\n"))
			if strings.TrimSpace(got) == "" {
				t.Fatal("renderer returned empty output")
			}
			if len(tt.want) == 0 && len(got) < 10 {
				t.Errorf("chart renderer output is unexpectedly short: %q", got)
			}
			for _, want := range tt.want {
				if !strings.Contains(got, want) {
					t.Errorf("renderer output missing %q:\n%s", want, got)
				}
			}
			if entry.Tile.Visualization == "futureVisualization" && !strings.Contains(tileVizBadge(entry.Tile), "unsupported viz") {
				t.Errorf("unknown visualization badge = %q", tileVizBadge(entry.Tile))
			}
		})
	}
}

func TestDashboardTileMetadataAndClipping(t *testing.T) {
	v := dashboardGalleryView(t)
	timeCard := ansi.Strip(v.renderTileCard(mustTileIndex(t, v.doc, "42"), 80, false))
	if !strings.Contains(timeCard, "⏱2h") {
		t.Errorf("tile timeframe badge missing: %s", timeCard)
	}
	segmentCard := ansi.Strip(v.renderTileCard(mustTileIndex(t, v.doc, "43"), 80, false))
	if !strings.Contains(segmentCard, " S") {
		t.Errorf("tile segment badge missing: %s", segmentCard)
	}
	v.focus = mustTileIndex(t, v.doc, "1")
	v.zoomed = true
	zoom := ansi.Strip(v.View(100, 30))
	if !strings.Contains(zoom, "Synthetic markdown sample") {
		t.Errorf("zoomed tile description missing: %s", zoom)
	}

	long := strings.Repeat("wide-synthetic-value-", 12)
	st := &tileRenderState{
		entry:     catalog.DashboardTileEntry{Tile: catalog.DashboardTile{Type: "data", Visualization: "raw"}},
		records:   []map[string]any{{"value": long}},
		hasLoaded: true,
	}
	for _, line := range renderTileBody(st, 18, 6, true) {
		if width := ansi.StringWidth(ansi.Strip(line)); width > 18 {
			t.Errorf("rendered line width = %d, want <=18: %q", width, line)
		}
	}
}

func TestDashboardTimeseriesNullsBreakLines(t *testing.T) {
	graph := renderDashboardSeriesGraph(
		[]dashSeries{{name: "synthetic-series", values: []float64{1, math.NaN(), 1}}},
		3, 1, 0, 1, false,
	)
	dots := 0
	for _, r := range strings.Join(graph, "") {
		if r >= 0x2800 && r <= 0x28ff {
			dots += bits.OnesCount8(uint8(r - 0x2800))
		}
	}
	if dots != 2 {
		t.Fatalf("null-separated endpoints contain %d braille dots, want 2: %q", dots, graph)
	}
	if got := resampleSeries([]float64{1, 2, 3}, 1); len(got) != 1 || got[0] != 3 {
		t.Errorf("single point resample = %v, want [3]", got)
	}
}

func mustTileIndex(t *testing.T, doc *catalog.DashboardDoc, id string) int {
	t.Helper()
	for i, entry := range doc.OrderedTiles() {
		if entry.ID == id {
			return i
		}
	}
	t.Fatalf("tile %s missing", id)
	return 0
}

func TestDashboardGalleryQueryOptionsAndVariables(t *testing.T) {
	doc := dashboardGalleryDoc(t)
	variable := doc.Variables[0]
	if variable.Type != "query" || variable.Key != "Service" {
		t.Fatalf("first dashboard variable = %+v", variable)
	}
	vars := map[string]catalog.DashboardVarValue{
		"Service":     {Values: []string{"payments"}},
		"Environment": {Values: []string{"staging"}, Multiple: true},
		"Dimension":   {Values: []string{"service.name"}},
		"Phrase":      {Values: []string{"timeout"}},
		"Limit":       {Values: []string{"25"}},
		"Scripted":    {Values: []string{"synthetic-default"}},
	}
	start, end := catalog.TimeframeBounds(catalog.Timeframes[0], catalog.Now())
	query := catalog.SubstituteVariables(
		doc.QueryForTile(doc.Tiles["48"]),
		catalog.WithTimeframeVars(vars, start, end),
	)
	for _, want := range []string{
		`service == "payments"`,
		`array("staging")`,
		`"""timeout"""`,
		"`service.name`",
		"| limit 25",
		start,
		end,
	} {
		if !strings.Contains(query, want) {
			t.Errorf("substituted query missing %q:\n%s", want, query)
		}
	}
}

func driveGalleryAppCmd(a *app, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if msg == nil {
		return
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, sub := range batch {
			driveGalleryAppCmd(a, sub)
		}
		return
	}
	switch msg.(type) {
	case spinnerTickMsg, refreshTickMsg:
		return
	}
	_, next := a.Update(msg)
	driveGalleryAppCmd(a, next)
}

func openGalleryInApp(t *testing.T, a *app) *dashboardView {
	t.Helper()
	_, cmd := a.Update(key("enter"))
	driveGalleryAppCmd(a, cmd)
	v, ok := a.top().(*dashboardView)
	if !ok {
		t.Fatalf("top view = %T, want dashboardView", a.top())
	}
	if v.Busy() {
		t.Fatal("dashboard app flow has pending tile work")
	}
	return v
}
