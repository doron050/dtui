package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/bits"
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/Dynatrace/dtctl/pkg/exec"
	"github.com/dynatrace-oss/dtui/internal/tui/catalog"
	"github.com/dynatrace-oss/dtui/internal/tui/theme"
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
	case "single-sparkline":
		return []map[string]any{{"value": []any{"5", "8", nil, "7", "12"}}}, nil
	case "single-trend":
		return []map[string]any{{"cpu": []any{0.42, 0.56, nil, 0.81, 0.73}}}, nil
	case "single-threshold":
		return []map[string]any{{"errors": "104"}}, nil
	case "meter-custom":
		return []map[string]any{{"value": "64"}}, nil
	case "meter-field":
		return []map[string]any{{"value": "18", "floor": "5", "ceiling": "25"}}, nil
	case "gauge":
		return []map[string]any{{"value": "72"}}, nil
	case "line-multi":
		return []map[string]any{
			{"service": "checkout", "requests": []any{"2", "4", "6", "5", "8"}, "errors": []any{"1", "2", nil, "2", "3"}},
			{"service": "payments", "requests": []any{"1", "3", "4", "6", "7"}, "errors": []any{"0", "1", "1", "2", "2"}},
		}, nil
	case "area-series":
		requests := syntheticLongRange(16, 48, 24)
		errors := syntheticLongRange(3, 18, 24)
		duration := syntheticLongRange(5, 30, 24)
		requests[7], errors[11], duration[17] = nil, nil, nil
		return []map[string]any{{
			"requests": requests, "errors": errors, "duration": duration,
			"timeframe": map[string]any{"start": "2026-12-13T23:00:00Z", "end": "2026-12-14T00:10:00Z"},
			"interval":  "300000000000",
		}}, nil
	case "bar-series":
		return []map[string]any{{
			"requests":  syntheticLongRange(629, 720, 48),
			"timeframe": map[string]any{"start": "2026-12-13T23:00:00Z", "end": "2026-12-14T00:10:00Z"},
			"interval":  "87500000000",
		}}, nil
	case "heatmap-timeseries":
		errors := syntheticLongRange(1, 4, 24)
		warnings := syntheticLongRange(3, 18, 24)
		errors[8], warnings[16] = nil, nil
		return []map[string]any{{
			"ERROR": errors, "WARN": warnings,
			"timeframe": map[string]any{"start": "2026-12-13T23:00:00Z", "end": "2026-12-14T00:10:00Z"},
			"interval":  "300000000000",
		}}, nil
	case "band-series":
		return []map[string]any{{
			"lo":  []any{"1000000", "2000000", "3000000", "2000000", "4000000"},
			"avg": []any{"2000000", "3000000", "5000000", "4000000", "6000000"},
			"hi":  []any{"3000000", "5000000", "7000000", "6000000", "8000000"},
		}}, nil
	case "bars-horizontal-grouped", "bars-horizontal-stacked", "bars-vertical-grouped", "bars-vertical-stacked":
		return []map[string]any{
			{"service": "checkout", "environment": "synthetic", "errors": "12", "requests": "90"},
			{"service": "payments", "environment": "staging", "errors": "5", "requests": "60"},
		}, nil
	case "pie-relative":
		return []map[string]any{
			{"service": "checkout", "requests": "997"},
			{"service": "payments", "requests": "3"},
		}, nil
	case "pie-absolute", "donut", "top-list":
		return []map[string]any{
			{"service": "checkout", "requests": "60"},
			{"service": "payments", "requests": "30"},
			{"service": "catalog", "requests": "10"},
		}, nil
	case "honeycomb":
		return []map[string]any{
			{"service": "checkout", "environment": "synthetic", "requests": "10"},
			{"service": "payments", "environment": "staging", "requests": "20"},
			{"service": "catalog", "environment": "synthetic", "requests": "30"},
			{"service": "search", "environment": "staging", "requests": "40"},
			{"service": "gateway", "environment": "synthetic", "requests": "50"},
			{"service": "worker", "environment": "staging", "requests": "60"},
		}, nil
	case "histogram":
		records := make([]map[string]any, 14)
		for i := range records {
			start, end := fmt.Sprint(i*1_000_000), fmt.Sprint((i+1)*1_000_000)
			records[i] = map[string]any{
				"range": map[string]any{"start": start, "end": end},
				"count": fmt.Sprint((i*7)%19 + 1),
			}
		}
		return records, nil
	case "heatmap-records":
		return []map[string]any{
			{"hour": "2026-12-13T23:00:00Z", "loglevel": "ERROR", "c": "1"},
			{"hour": "2026-12-14T00:00:00Z", "loglevel": "ERROR", "c": "2"},
			{"hour": "2026-12-13T23:00:00Z", "loglevel": "WARN", "c": "8"},
			{"hour": "2026-12-14T00:00:00Z", "loglevel": "WARN", "c": "12"},
		}, nil
	case "scatterplot":
		return []map[string]any{
			{"c": "0", "avg_ms": 0.02},
			{"c": "5027", "avg_ms": 0.35},
			{"c": "13820", "avg_ms": 0.91},
			{"c": "25909", "avg_ms": 2.05},
		}, nil
	case "treemap":
		return []map[string]any{
			{"service": "checkout", "requests": "60"},
			{"service": "payments", "requests": "30"},
			{"service": "catalog", "requests": "10"},
		}, nil
	case "map-choropleth":
		return []map[string]any{{"country": "SYN", "users": "50"}}, nil
	case "map-dot":
		return []map[string]any{{"city": "Northport", "latitude": 10.0, "longitude": 20.0}}, nil
	case "map-bubble":
		return []map[string]any{{"city": "Southport", "latitude": 30.0, "longitude": 40.0, "users": "75"}}, nil
	case "map-connection":
		return []map[string]any{{
			"route": "SYN → LAB", "latitudes": []any{52.52, 32.08},
			"longitudes": []any{13.40, 34.78}, "flights": "12",
		}}, nil
	case "table-rich":
		return []map[string]any{
			{"loglevel": "ERROR", "timestamp": "2026-12-14T00:00:00Z", "content": "SYNTHETIC sample row with enough text to fill the remaining table width.", "duration": "2306000", "count": "42"},
			{"loglevel": "WARN", "timestamp": "2026-12-13T23:00:00Z", "content": "Another synthetic row with a deliberately longer text column for zoom.", "duration": "5000000", "count": "20"},
		}, nil
	case "raw":
		return []map[string]any{{"service": "checkout", "nested": map[string]any{"count": "2"}}}, nil
	case "record-list":
		return []map[string]any{{"name": "first", "duration": "2306000", "count": "1"}, {"name": "second", "duration": "5000000", "count": "2"}}, nil
	case "record-view":
		return []map[string]any{{"name": "detail", "duration": "2306000", "count": "3", "enabled": true}}, nil
	case "base-query-continuation":
		return []map[string]any{{"requests": "123"}}, nil
	case "timeframe-override":
		return []map[string]any{{"value": "2"}}, nil
	case "segments-override":
		return []map[string]any{{"value": "1"}}, nil
	case "error":
		return nil, errors.New("synthetic query error")
	case "empty":
		return nil, nil
	case "loading":
		return []map[string]any{{"value": "1"}}, nil
	case "unknown-viz":
		return []map[string]any{{"field": "fallback"}}, nil
	case "variable-modifiers":
		return []map[string]any{{"count": "5"}}, nil
	default:
		return []map[string]any{{"service": "checkout", "requests": "5", "errors": "1"}}, nil
	}
}

func syntheticLongRange(start, end int64, count int) []any {
	values := make([]any, count)
	for i := range values {
		value := start
		if count > 1 {
			value += (end - start) * int64(i) / int64(count-1)
		}
		values[i] = fmt.Sprint(value)
	}
	return values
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

func dashboardGalleryTileState(t *testing.T, slug string) *tileRenderState {
	t.Helper()
	doc := dashboardGalleryDoc(t)
	for _, entry := range doc.OrderedTiles() {
		if dashboardQuerySlug(doc.QueryForTile(entry.Tile)) != slug {
			continue
		}
		records, err := dashboardGalleryRun(doc.QueryForTile(entry.Tile))
		return &tileRenderState{entry: entry, records: records, hasLoaded: true, err: err}
	}
	t.Fatalf("gallery tile %q not found", slug)
	return nil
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

func TestDashboardGalleryUsesGrailSerializationAndMixedLayouts(t *testing.T) {
	doc := dashboardGalleryDoc(t)
	widths := map[int]bool{}
	heights := map[int]bool{}
	for _, entry := range doc.OrderedTiles() {
		widths[entry.Layout.W] = true
		heights[entry.Layout.H] = true
	}
	for _, width := range []int{24, 16, 12, 8, 6} {
		if !widths[width] {
			t.Errorf("gallery layout is missing width %d", width)
		}
	}
	for _, height := range []int{3, 4, 5, 6, 8} {
		if !heights[height] {
			t.Errorf("gallery layout is missing height %d", height)
		}
	}
	view := dashboardGalleryView(t)
	card := strings.Split(ansi.Strip(view.renderTileCard(mustTileIndex(t, view.doc, "2"), 19, false)), "\n")
	if len(card) < 3 || !strings.Contains(card[1], "[value S]") {
		t.Errorf("narrow grid card should keep its badge on the header line: %q", card)
	}

	checkString := func(slug, field string) {
		t.Helper()
		rows, err := dashboardGalleryRun(`fetch synthetic.dashboard | filter tile == "` + slug + `"`)
		if err != nil || len(rows) == 0 {
			t.Fatalf("%s result = %v, %v", slug, rows, err)
		}
		if _, ok := rows[0][field].(string); !ok {
			t.Errorf("%s.%s has type %T, want Grail long string", slug, field, rows[0][field])
		}
	}
	checkString("single-threshold", "errors")
	checkString("record-list", "duration")
	checkString("table-rich", "count")

	histogram, err := dashboardGalleryRun(`fetch synthetic.dashboard | filter tile == "histogram"`)
	if err != nil || len(histogram) != 14 {
		t.Fatalf("histogram buckets = %d, %v", len(histogram), err)
	}
	rangeBounds, ok := histogram[0]["range"].(map[string]any)
	if !ok {
		t.Fatalf("histogram range has type %T", histogram[0]["range"])
	}
	if _, ok := rangeBounds["start"].(string); !ok {
		t.Errorf("histogram start has type %T, want duration nanosecond string", rangeBounds["start"])
	}

	bars, err := dashboardGalleryRun(`fetch synthetic.dashboard | filter tile == "bar-series"`)
	if err != nil || len(bars) == 0 {
		t.Fatalf("bar series = %v, %v", bars, err)
	}
	buckets, ok := bars[0]["requests"].([]any)
	if !ok || len(buckets) != 48 {
		t.Fatalf("bar buckets = %T (%d), want 48 values", bars[0]["requests"], len(buckets))
	}
	if _, ok := buckets[0].(string); !ok {
		t.Errorf("bar bucket has type %T, want Grail long string", buckets[0])
	}
	if _, ok := bars[0]["interval"].(string); !ok {
		t.Errorf("timeseries interval has type %T, want nanosecond string", bars[0]["interval"])
	}

	area, err := dashboardGalleryRun(`fetch synthetic.dashboard | filter tile == "area-series"`)
	if err != nil || len(area) == 0 {
		t.Fatalf("area series = %v, %v", area, err)
	}
	areaValues := area[0]["requests"].([]any)
	hasGap := false
	for _, value := range areaValues {
		hasGap = hasGap || value == nil
	}
	if !hasGap {
		t.Error("area series should contain a Grail null gap")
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
		{"5", []string{"104"}},
		{"6", []string{"64"}},
		{"8", []string{"◜", "◝"}},
		{"9", []string{}},
		{"10", []string{}},
		{"11", []string{}},
		{"12", []string{"lo", "hi", "avg"}},
		{"13", []string{"checkout", "synthetic"}},
		{"14", []string{"checkout"}},
		{"15", []string{"check"}},
		{"16", []string{"payme"}},
		{"17", []string{"payments", "0.3%"}},
		{"18", []string{"60", "Other"}},
		{"19", []string{"total", "◉"}},
		{"20", []string{"1."}},
		{"21", []string{"⬢"}},
		{"22", []string{"count", "1ms"}},
		{"23", []string{"23:00", "ERROR"}},
		{"24", []string{}},
		{"25", []string{"avg ms", "spans"}},
		{"26", []string{"checkout"}},
		{"27", []string{"map → table", "SYN"}},
		{"28", []string{"map → table", "Northport"}},
		{"29", []string{"map → table", "75"}},
		{"30", []string{"map → table", "→"}},
		{"31", []string{"LOGLEVEL", "SYNTHETIC sample"}},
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

func TestDashboardCategoryLabelsReserveBarsAndFitZoom(t *testing.T) {
	for _, slug := range []string{"top-list", "treemap", "map-choropleth", "bars-horizontal-grouped"} {
		t.Run(slug, func(t *testing.T) {
			st := dashboardGalleryTileState(t, slug)
			lines := renderTileBody(st, 100, 30, true)
			hasBar := false
			for _, line := range lines {
				if ansi.StringWidth(line) > 100 {
					t.Errorf("zoom line width = %d: %q", ansi.StringWidth(line), line)
				}
				stripped := ansi.Strip(line)
				hasBar = hasBar || strings.ContainsAny(stripped, "█▓▒░")
			}
			if !hasBar {
				t.Errorf("zoom renderer has no visible bar: %s", ansi.Strip(strings.Join(lines, "\n")))
			}
		})
	}
	if got := dashboardLabelWidth([]string{strings.Repeat("x", 100)}, 100); got > 40 {
		t.Errorf("category label width = %d, want at most 40%%", got)
	}
}

func TestDashboardCategoryScalesAcrossUnsortedGrailRows(t *testing.T) {
	records := []map[string]any{
		{"country": "DE", "users": "120"},
		{"country": "IL", "users": "55"},
		{"country": "JP", "users": "90"},
		{"country": "US", "users": "340"},
	}
	tinyRecords := append(append([]map[string]any(nil), records...), map[string]any{"country": "CA", "users": "1"})
	barState := &tileRenderState{
		entry: catalog.DashboardTileEntry{Tile: catalog.DashboardTile{
			Visualization: "categoricalBarChart",
			VisualizationSettings: catalog.DashboardVizSettings{
				ChartSettings: &catalog.DashboardChartCfg{
					CategoricalBarChartSettings: &catalog.DashboardCategoricalChartCfg{
						CategoryAxis: []string{"country"},
						ValueAxis:    []string{"users"},
					},
				},
			},
		}},
		records: records,
	}
	limitedBars := renderCategoricalBarTile(barState, 80, 3, true)
	deLine := ""
	for _, line := range limitedBars {
		if strings.Contains(ansi.Strip(line), "DE") {
			deLine = ansi.Strip(line)
			break
		}
	}
	if deLine == "" {
		t.Fatalf("missing visible category row:\n%s", ansi.Strip(strings.Join(limitedBars, "\n")))
	}
	labelW := dashboardLabelWidth([]string{"DE", "IL"}, 80)
	valueW := dashboardValueWidth([]string{
		catalog.FormatDashboardNumber(120, nil),
		catalog.FormatDashboardNumber(55, nil),
	}, 80)
	barW := max(1, 80-labelW-valueW-3)
	if got := strings.Count(deLine, "█"); got == 0 || got >= barW/2 {
		t.Errorf("category bar used a visible-row maximum: %d filled cells of %d", got, barW)
	}

	alignedState := &tileRenderState{
		entry: barState.entry,
		records: []map[string]any{
			{"loglevel": "INFO", "count": "61060"},
			{"loglevel": "WARN", "count": "32265"},
			{"loglevel": "ERROR", "count": "104"},
		},
	}
	alignedState.entry.Tile.VisualizationSettings.ChartSettings.CategoricalBarChartSettings = &catalog.DashboardCategoricalChartCfg{
		CategoryAxis: []string{"loglevel"},
		ValueAxis:    []string{"count"},
	}
	barLines := renderCategoricalBarTile(alignedState, 80, 8, true)
	valueStarts := make([]int, 0, 3)
	var errorLine string
	expectedValues := map[string]float64{"INFO": 61060, "WARN": 32265, "ERROR": 104}
	for _, line := range barLines {
		plain := ansi.Strip(line)
		for label, value := range expectedValues {
			if !strings.Contains(plain, label) {
				continue
			}
			valueText := catalog.FormatDashboardNumber(value, nil)
			valuePos := strings.Index(plain, valueText)
			if valuePos < 0 {
				valueStarts = append(valueStarts, -1)
			} else {
				valueStarts = append(valueStarts, ansi.StringWidth(plain[:valuePos]))
			}
			if label == "ERROR" {
				errorLine = plain
			}
			break
		}
	}
	if len(valueStarts) != 3 || valueStarts[0] < 0 || valueStarts[0] != valueStarts[1] || valueStarts[1] != valueStarts[2] {
		t.Errorf("category values are not column-aligned: %v\n%s", valueStarts, ansi.Strip(strings.Join(barLines, "\n")))
	}
	if errorLine == "" {
		t.Fatalf("missing small positive category:\n%s", ansi.Strip(strings.Join(barLines, "\n")))
	}
	errorBarStart := strings.Index(errorLine, "ERROR") + len("ERROR") + 1
	errorCells := []rune(errorLine)
	if errorBarStart >= len(errorCells) || errorCells[errorBarStart] != '█' {
		t.Errorf("positive small category has no filled bar cell:\n%s", errorLine)
	}
	columnState := &tileRenderState{
		entry: catalog.DashboardTileEntry{Tile: catalog.DashboardTile{
			Visualization: "categoricalBarChart",
			VisualizationSettings: catalog.DashboardVizSettings{
				ChartSettings: &catalog.DashboardChartCfg{
					CategoricalBarChartSettings: &catalog.DashboardCategoricalChartCfg{
						CategoryAxis: []string{"country"},
						ValueAxis:    []string{"users"},
						Layout:       "vertical",
					},
				},
			},
		}},
		records: []map[string]any{
			{"country": "IL", "users": "1"},
			{"country": "US", "users": "61060"},
		},
	}
	columnLines := renderCategoricalBarTile(columnState, 40, 8, true)
	if len(columnLines) < 7 || !strings.Contains(ansi.Strip(columnLines[5]), "█") {
		t.Errorf("positive vertical category value has no filled cell:\n%s", ansi.Strip(strings.Join(columnLines, "\n")))
	}
	columnState.records = records
	limitedColumns := renderCategoricalBarTile(columnState, 8, 8, true)
	if len(limitedColumns) < 6 || strings.Contains(ansi.Strip(limitedColumns[0]), "█") {
		t.Errorf("vertical category bars should scale against rows beyond the visible columns:\n%s",
			ansi.Strip(strings.Join(limitedColumns, "\n")))
	}

	topState := &tileRenderState{
		entry:   catalog.DashboardTileEntry{Tile: catalog.DashboardTile{Visualization: "topList"}},
		records: tinyRecords,
	}
	topLines := renderTopListTile(topState, 100, 10, true)
	var usTopLine, deTopLine, caTopLine string
	for _, line := range topLines {
		plain := ansi.Strip(line)
		if strings.Contains(plain, "US") {
			usTopLine = plain
		}
		if strings.Contains(plain, "DE") {
			deTopLine = plain
		}
		if strings.Contains(plain, "CA") {
			caTopLine = plain
		}
	}
	if usTopLine == "" || strings.Contains(usTopLine, "░") || strings.Count(usTopLine, "█") == 0 {
		t.Errorf("topList maximum is not scaled against all rows:\n%s", ansi.Strip(strings.Join(topLines, "\n")))
	}
	if strings.Count(deTopLine, "█") >= strings.Count(usTopLine, "█") {
		t.Errorf("topList values do not scale by the global maximum:\n%s", ansi.Strip(strings.Join(topLines, "\n")))
	}
	if strings.Count(caTopLine, "█") == 0 {
		t.Errorf("positive topList value has no filled cell:\n%s", ansi.Strip(strings.Join(topLines, "\n")))
	}

	treeState := &tileRenderState{
		entry: catalog.DashboardTileEntry{Tile: catalog.DashboardTile{
			Visualization: "treemap",
			VisualizationSettings: catalog.DashboardVizSettings{
				DataMapping: &catalog.DashboardDataMapping{Nodes: "country", Value: "users"},
			},
		}},
		records: tinyRecords,
	}
	treeLines := renderTreemapTile(treeState, 80, 10, true)
	treeText := ansi.Strip(strings.Join(treeLines, "\n"))
	if !strings.Contains(treeText, "US") || !strings.Contains(treeText, "56.1%") || strings.Contains(treeText, "56.…") {
		t.Errorf("treemap percentage was truncated or scaled incorrectly:\n%s", treeText)
	}
	var caTreeLine string
	for _, line := range treeLines {
		plain := ansi.Strip(line)
		if strings.Contains(plain, "CA") {
			caTreeLine = plain
		}
	}
	if strings.Count(caTreeLine, "█") == 0 {
		t.Errorf("positive treemap value has no filled cell:\n%s", treeText)
	}
	for _, line := range treeLines {
		if ansi.StringWidth(line) > 80 {
			t.Errorf("treemap row exceeds width: %q", line)
		}
	}

	mapState := &tileRenderState{
		entry: catalog.DashboardTileEntry{Tile: catalog.DashboardTile{
			Visualization: "choropleth",
			VisualizationSettings: catalog.DashboardVizSettings{
				DataMapping: &catalog.DashboardDataMapping{CountryCode: "country", Dimension: "users"},
			},
		}},
		records: tinyRecords,
	}
	mapLines := renderMapTableTile(mapState, 80, 10, true)
	mapCells := map[string]int{}
	for _, line := range mapLines {
		plain := ansi.Strip(line)
		for _, country := range []string{"CA", "DE", "IL", "JP", "US"} {
			if strings.Contains(plain, country) {
				mapCells[country] = strings.Count(plain, "█")
			}
		}
	}
	if !(mapCells["US"] > mapCells["DE"] && mapCells["DE"] > mapCells["JP"] &&
		mapCells["JP"] > mapCells["IL"] && mapCells["IL"] > mapCells["CA"] && mapCells["CA"] > 0) {
		t.Errorf("choropleth bars were not scaled to the global maximum: %v\n%s", mapCells, ansi.Strip(strings.Join(mapLines, "\n")))
	}

	honeycombState := &tileRenderState{
		entry: catalog.DashboardTileEntry{Tile: catalog.DashboardTile{
			Visualization: "honeycomb",
			VisualizationSettings: catalog.DashboardVizSettings{
				Honeycomb: &catalog.DashboardHoneycomb{
					DataMappings:    catalog.DashboardDataMapping{Value: "users"},
					DisplayedFields: []string{"country"},
					ColorPalette:    "red-green",
				},
			},
		}},
		records: tinyRecords,
	}
	honeycombLines := renderHoneycombTile(honeycombState, 68, 1, false)
	honeycombStyled := strings.Join(honeycombLines, "\n")
	if !strings.Contains(honeycombStyled, dashboardClass("warn", "⬢DE 120")) ||
		!strings.Contains(honeycombStyled, dashboardClass("crit", "⬢IL 55")) {
		t.Errorf("honeycomb colors did not use the all-row maximum:\n%s", ansi.Strip(honeycombStyled))
	}
}

func TestDashboardTimeSeriesAndBandRegressions(t *testing.T) {
	for _, viz := range []string{
		"lineChart", "areaChart", "barChart", "bandChart", "categoricalBarChart",
		"singleValue", "pieChart", "donutChart", "meterBar", "gauge", "topList",
		"honeycomb", "histogram", "heatmap", "scatterplot", "treemap", "choropleth",
		"dotMap", "bubbleMap", "connectionMap", "raw", "recordList", "recordView", "table",
	} {
		if badge := tileVizBadge(catalog.DashboardTile{Type: "data", Visualization: viz}); strings.Contains(badge, "unsupported") {
			t.Errorf("supported visualization %q has unsupported badge %q", viz, badge)
		}
	}
	start, end := dashboardTimeframeAxisLabels("2026-12-13T23:00:00Z", "2026-12-14T00:10:00Z")
	if !strings.Contains(start, " ") || !strings.Contains(end, " ") || start == end {
		t.Errorf("cross-midnight labels = %q → %q, want matching date-bearing endpoints", start, end)
	}
	sameDayStart, sameDayEnd := dashboardTimeframeAxisLabels("2026-12-14T12:00:00Z", "2026-12-14T12:30:00Z")
	if strings.Contains(sameDayStart, " ") || strings.Contains(sameDayEnd, " ") {
		t.Errorf("same-day labels should omit the date: %q → %q", sameDayStart, sameDayEnd)
	}

	area := dashboardGalleryTileState(t, "area-series")
	areaText := ansi.Strip(strings.Join(renderTimeseriesTile(area, 156, 12, true), "\n"))
	_, intervalEnd := dashboardTimeframeAxisLabels("2026-12-13T23:00:00Z", "2026-12-13T23:05:00Z")
	if !strings.Contains(areaText, start) || !strings.Contains(areaText, end) ||
		strings.Contains(areaText, intervalEnd) {
		t.Errorf("timeseries endpoints should use timeframe start/end, not start plus interval:\n%s", areaText)
	}
	areaSeries := extractTimeseries(area.records, area.entry.Tile.VisualizationSettings)
	graph := renderDashboardStackedAreaGraph(areaSeries, 40, 6)
	if len(graph) != 6 {
		t.Fatalf("area graph has %d rows, want 6", len(graph))
	}
	areaStyled := strings.Join(graph, "\n")
	visibleSeriesStyles := 0
	for i := range areaSeries {
		styledMarker := theme.SeriesAt(i).Render("x")
		if marker := strings.Index(styledMarker, "x"); marker > 0 &&
			strings.Contains(areaStyled, styledMarker[:marker]) {
			visibleSeriesStyles++
		}
	}
	if visibleSeriesStyles > 0 && visibleSeriesStyles < 2 {
		t.Errorf("area chart does not visibly retain distinct series colors: %q", areaStyled)
	}
	lastColumnFilled := false
	for _, row := range graph {
		runes := []rune(ansi.Strip(row))
		if len(runes) == 40 && runes[len(runes)-1] != '⠀' && runes[len(runes)-1] != ' ' &&
			runes[len(runes)-1] != 0x2800 {
			lastColumnFilled = true
		}
		if ansi.StringWidth(row) != 40 {
			t.Errorf("area graph row width = %d, want 40", ansi.StringWidth(row))
		}
	}
	if !lastColumnFilled {
		t.Error("area series did not reach the final plot column")
	}

	bars := dashboardGalleryTileState(t, "bar-series")
	barLines := renderTimeseriesBarTile(bars, 156, 12, true)
	if len(barLines) < 7 {
		t.Fatalf("timeseries bar output has %d lines, want plot rows", len(barLines))
	}
	barText := ansi.Strip(strings.Join(barLines, "\n"))
	if !strings.Contains(barText, start) || !strings.Contains(barText, end) {
		t.Errorf("bar-chart endpoints should use timeframe start/end:\n%s", barText)
	}
	topBars := strings.Count(ansi.Strip(barLines[0]), "█")
	bottomBars := strings.Count(ansi.Strip(barLines[6]), "█")
	if topBars >= bottomBars || bottomBars != 48 {
		t.Errorf("bar heights are not scaled from zero or buckets were dropped: top=%d bottom=%d", topBars, bottomBars)
	}
	if strings.Contains(ansi.Strip(strings.Join(barLines, "\n")), "…") {
		t.Error("timeseries bar output should resample to width rather than append an ellipsis")
	}
	narrowBars := renderTimeseriesBarTile(bars, 80, 12, true)
	if len(narrowBars) < 7 || strings.Count(ansi.Strip(narrowBars[6]), "█") != 39 {
		t.Errorf("narrow timeseries bar chart did not resample to its available width: %q", narrowBars)
	}
	for _, line := range narrowBars {
		if ansi.StringWidth(line) > 80 {
			t.Errorf("narrow timeseries bar line exceeds width: %q", line)
		}
	}

	band := dashboardGalleryTileState(t, "band-series")
	bandText := ansi.Strip(strings.Join(renderBandChartTile(band, 100, 14, true), "\n"))
	for _, want := range []string{"lo", "hi", "avg", "▒", "█"} {
		if !strings.Contains(bandText, want) {
			t.Errorf("band chart missing %q:\n%s", want, bandText)
		}
	}
	if got := tileVizBadge(band.entry.Tile); got != "band" {
		t.Errorf("band chart badge = %q, want band", got)
	}
	if got := tileVizBadge(dashboardGalleryTileState(t, "honeycomb").entry.Tile); got != "honeycomb" {
		t.Errorf("honeycomb badge = %q", got)
	}
	mappedBand := &tileRenderState{
		entry: catalog.DashboardTileEntry{Tile: catalog.DashboardTile{
			Visualization: "bandChart",
			VisualizationSettings: catalog.DashboardVizSettings{
				ChartSettings: &catalog.DashboardChartCfg{
					FieldMapping: &catalog.DashboardChartFieldMapping{
						Lower: "bottom", Upper: "top", LeftAxisValues: []string{"mean"},
					},
				},
			},
		}},
		records: []map[string]any{{
			"bottom": []any{"1", "2", "3", "4"},
			"mean":   []any{"4", "5", "6", "7"},
			"top":    []any{"8", "9", "10", "11"},
		}},
	}
	mappedBandText := ansi.Strip(strings.Join(renderBandChartTile(mappedBand, 80, 12, true), "\n"))
	if !strings.Contains(mappedBandText, "bottom") || !strings.Contains(mappedBandText, "top") ||
		!strings.Contains(mappedBandText, "mean") {
		t.Errorf("band chart did not honor configured field mapping: %s", mappedBandText)
	}
	geometryBand := &tileRenderState{
		entry: catalog.DashboardTileEntry{Tile: catalog.DashboardTile{Visualization: "bandChart"}},
		records: []map[string]any{{
			"lo":  []any{"2", "3", "4", "3"},
			"avg": []any{"4", "5", "6", "5"},
			"hi":  []any{"6", "7", "8", "7"},
		}},
	}
	geometryLines := renderBandChartTile(geometryBand, 80, 10, true)
	geometryRows := strings.Split(ansi.Strip(strings.Join(geometryLines, "\n")), "\n")
	topBandRow, bottomBandRow, averageRow := -1, -1, -1
	plotColumn := 11
	for row, line := range geometryRows[:min(7, len(geometryRows))] {
		cells := []rune(line)
		if len(cells) <= plotColumn {
			continue
		}
		if cells[plotColumn] == '▒' || cells[plotColumn] == '█' {
			if topBandRow < 0 {
				topBandRow = row
			}
			bottomBandRow = row
		}
		if cells[plotColumn] == '█' {
			averageRow = row
		}
	}
	if topBandRow < 0 || averageRow < topBandRow || averageRow > bottomBandRow {
		t.Errorf("average glyph row %d falls outside band rows %d–%d:\n%s",
			averageRow, topBandRow, bottomBandRow, strings.Join(geometryRows, "\n"))
	}
	if !strings.Contains(geometryRows[0], "8") || !strings.Contains(geometryRows[min(6, len(geometryRows)-1)], "2") {
		t.Errorf("band chart is missing line-chart-style y-axis labels:\n%s", strings.Join(geometryRows, "\n"))
	}
}

func TestDashboardSingleValueAutoselectsLastNonNullNumericArray(t *testing.T) {
	st := &tileRenderState{
		entry: catalog.DashboardTileEntry{Tile: catalog.DashboardTile{
			Title:         "CPU sparkline",
			Visualization: "singleValue",
		}},
		records: []map[string]any{{
			"service": "synthetic",
			"cpu":     []any{"5.8", nil, "6.4"},
		}},
	}
	lines := renderSingleValueTile(st, 60, 8)
	if len(lines) == 0 {
		t.Fatal("single-value renderer returned no lines")
	}
	valueLine := ansi.Strip(lines[0])
	if !strings.Contains(valueLine, "6.4") || strings.Contains(valueLine, "—") {
		t.Errorf("unconfigured single-value tile did not select the last non-null array value:\n%s",
			ansi.Strip(strings.Join(lines, "\n")))
	}
}

func TestDashboardHoneycombHistogramHeatmapAndScatterRegressions(t *testing.T) {
	honeycomb := dashboardGalleryTileState(t, "honeycomb")
	honeycombLines := renderTileBody(honeycomb, 100, 16, true)
	honeycombText := ansi.Strip(strings.Join(honeycombLines, "\n"))
	for _, want := range []string{"checkout", "10", "worker", "60"} {
		if !strings.Contains(honeycombText, want) {
			t.Errorf("honeycomb missing %q:\n%s", want, honeycombText)
		}
	}
	if !strings.Contains(strings.Join(honeycombLines, "\n"), dashboardClass("crit", "⬢checkout · synthetic 10")) ||
		!strings.Contains(strings.Join(honeycombLines, "\n"), dashboardClass("ok", "⬢worker · staging 60")) {
		t.Errorf("honeycomb values did not receive palette-scaled theme colors: %q", honeycombLines)
	}
	for _, line := range honeycombLines {
		if ansi.StringWidth(line) > 100 {
			t.Errorf("honeycomb line exceeds width: %q", line)
		}
	}
	honeycombGrid := renderHoneycombTile(honeycomb, 72, 4, false)
	if len(honeycombGrid) > 4 || !strings.Contains(ansi.Strip(strings.Join(honeycombGrid, "\n")), "10") {
		t.Errorf("grid honeycomb is not compact or omits values: %q", honeycombGrid)
	}
	for _, line := range honeycombGrid {
		if ansi.StringWidth(line) > 72 {
			t.Errorf("grid honeycomb line exceeds width: %q", line)
		}
	}

	histogram := dashboardGalleryTileState(t, "histogram")
	histogramLines := renderHistogramTile(histogram, 156, 12, true)
	histogramText := ansi.Strip(strings.Join(histogramLines, "\n"))
	if !strings.Contains(histogramText, "0–1.0ms") && !strings.Contains(histogramText, "0–1ms") {
		t.Errorf("histogram ranges are not duration-formatted: %s", histogramText)
	}
	if !strings.Contains(histogramText, "1–2ms") {
		t.Errorf("histogram duration ranges do not share their unit compactly: %s", histogramText)
	}
	if strings.Contains(histogramText, "range range") || strings.Contains(histogramText, "range ·") {
		t.Errorf("histogram shows a meaningless range legend: %s", histogramText)
	}
	for _, line := range histogramLines {
		if ansi.StringWidth(line) > 156 {
			t.Errorf("histogram line exceeds width: %q", line)
		}
	}
	positiveBuckets := 0
	for _, record := range histogram.records {
		if value, ok := dashToFloat(record["count"]); ok && value > 0 {
			positiveBuckets++
		}
	}
	barCellW := max(1, min(3, (156-len(histogram.records))/len(histogram.records)))
	if got, want := strings.Count(ansi.Strip(histogramLines[5]), "█"), positiveBuckets*barCellW; got != want {
		t.Errorf("histogram hides positive buckets: visible bar cells = %d, want %d", got, want)
	}
	narrowHistogram := renderHistogramTile(histogram, 80, 12, true)
	narrowHistogramText := ansi.Strip(strings.Join(narrowHistogram, "\n"))
	if !strings.Contains(narrowHistogramText, "count · ms bins") || strings.Contains(narrowHistogramText, "…") {
		t.Errorf("narrow histogram ranges were not compacted to fit: %s", narrowHistogramText)
	}
	for _, line := range narrowHistogram {
		if ansi.StringWidth(line) > 80 {
			t.Errorf("narrow histogram line exceeds width: %q", line)
		}
	}
	narrowBarCellW := max(1, min(3, (80-len(histogram.records))/len(histogram.records)))
	if got, want := strings.Count(ansi.Strip(narrowHistogram[5]), "█"), positiveBuckets*narrowBarCellW; got != want {
		t.Errorf("narrow histogram hides positive buckets: visible bar cells = %d, want %d", got, want)
	}
	numericHistogram := &tileRenderState{
		entry: catalog.DashboardTileEntry{Tile: catalog.DashboardTile{
			Visualization: "histogram",
			VisualizationSettings: catalog.DashboardVizSettings{
				Histogram: &catalog.DashboardHistogram{DataMappings: []catalog.DashboardHistogramMapping{
					{RangeAxis: "range", ValueAxis: "count"},
				}},
			},
		}},
		records: []map[string]any{{
			"range": map[string]any{"start": "0", "end": "10"},
			"count": "4",
		}},
	}
	numericHistogramText := ansi.Strip(strings.Join(renderHistogramTile(numericHistogram, 80, 8, true), "\n"))
	if !strings.Contains(numericHistogramText, "0–10") {
		t.Errorf("numeric histogram range was not preserved: %s", numericHistogramText)
	}

	heatmap := dashboardGalleryTileState(t, "heatmap-timeseries")
	heatmapLines := renderTimeseriesHeatmap(heatmap, 80, 8, true)
	if len(heatmapLines) == 0 || !strings.Contains(heatmapLines[0], "ERROR") ||
		!strings.Contains(ansi.Strip(heatmapLines[0]), "░") {
		t.Errorf("positive low-valued heatmap cells should have a visible shade: %q", heatmapLines)
	}
	records := dashboardGalleryTileState(t, "heatmap-records")
	recordHeatmap := renderHeatmapTile(records, 80, 8, true)
	recordHeatmapText := ansi.Strip(strings.Join(recordHeatmap, "\n"))
	for _, want := range []string{"23:00", "00:00"} {
		if !strings.Contains(recordHeatmapText, want) {
			t.Errorf("heatmap timestamp labels missing %q:\n%s", want, recordHeatmapText)
		}
	}
	if strings.Contains(recordHeatmapText, "2026") {
		t.Errorf("heatmap timestamps were not shortened:\n%s", recordHeatmapText)
	}
	for _, line := range recordHeatmap {
		if ansi.StringWidth(line) > 80 {
			t.Errorf("heatmap line exceeds width: %q", line)
		}
	}
	wideHeatmapRecords := make([]map[string]any, 80)
	for i := range wideHeatmapRecords {
		wideHeatmapRecords[i] = map[string]any{
			"hour":     fmt.Sprintf("2026-12-%02dT%02d:00:00Z", 13+i/24, i%24),
			"loglevel": "ERROR",
			"c":        fmt.Sprint(i + 1),
		}
	}
	wideHeatmap := &tileRenderState{
		entry: catalog.DashboardTileEntry{Tile: catalog.DashboardTile{
			Visualization: "heatmap",
			VisualizationSettings: catalog.DashboardVizSettings{
				DataMapping: &catalog.DashboardDataMapping{X: "hour", Y: "loglevel", Value: "c"},
			},
		}},
		records: wideHeatmapRecords,
	}
	wideHeatmapLines := renderHeatmapTile(wideHeatmap, 80, 8, true)
	for _, line := range wideHeatmapLines {
		if ansi.StringWidth(line) > 80 {
			t.Errorf("wide heatmap line exceeds width: %q", line)
		}
	}
	if strings.Contains(ansi.Strip(wideHeatmapLines[0]), "2026") {
		t.Errorf("wide heatmap timestamp labels were not shortened: %q", wideHeatmapLines[0])
	}
	unsortedHeatmapRecords := make([]map[string]any, 24)
	for i := range unsortedHeatmapRecords {
		hour := (23 - i + 24) % 24
		unsortedHeatmapRecords[i] = map[string]any{
			"hour":     fmt.Sprintf("2026-12-14T%02d:00:00Z", hour),
			"loglevel": "ERROR",
			"c":        fmt.Sprint(i + 1),
		}
	}
	unsortedHeatmap := &tileRenderState{
		entry: catalog.DashboardTileEntry{Tile: catalog.DashboardTile{
			Visualization: "heatmap",
			VisualizationSettings: catalog.DashboardVizSettings{
				DataMapping: &catalog.DashboardDataMapping{X: "hour", Y: "loglevel", Value: "c"},
			},
		}},
		records: unsortedHeatmapRecords,
	}
	unsortedHeatmapLines := renderHeatmapTile(unsortedHeatmap, 80, 8, true)
	unsortedHeader := ansi.Strip(unsortedHeatmapLines[0])
	if strings.Count(unsortedHeader, ":00") < 3 ||
		!strings.Contains(unsortedHeader, "23:00") ||
		!strings.Contains(unsortedHeader, "18:00") ||
		strings.Contains(unsortedHeader, "…") {
		t.Errorf("heatmap should sample complete HH:MM labels across unsorted columns:\n%s", unsortedHeader)
	}
	for _, line := range unsortedHeatmapLines {
		if ansi.StringWidth(line) > 80 {
			t.Errorf("unsorted heatmap line exceeds width: %q", line)
		}
	}

	scatter := dashboardGalleryTileState(t, "scatterplot")
	scatterLines := renderScatterplotTile(scatter, 80, 14, true)
	scatterText := ansi.Strip(strings.Join(scatterLines, "\n"))
	for _, want := range []string{"avg ms", "spans"} {
		if !strings.Contains(scatterText, want) {
			t.Errorf("scatterplot axis label %q missing:\n%s", want, scatterText)
		}
	}
	if !strings.Contains(scatterText, "avg ms 0 → 2.05") {
		t.Errorf("scatterplot did not honor its configured y-axis range:\n%s", scatterText)
	}
	plotTop := []rune(ansi.Strip(scatterLines[1]))
	if len(plotTop) < 2 || plotTop[len(plotTop)-1] == 0x2800 {
		t.Errorf("scatterplot did not use the full plot width: %q", scatterLines[1])
	}
	for _, line := range scatterLines {
		if ansi.StringWidth(line) > 80 {
			t.Errorf("scatterplot line exceeds width: %q", line)
		}
	}
}

func TestDashboardMapPieGaugeTableAndDurationRegressions(t *testing.T) {
	dot := dashboardGalleryTileState(t, "map-dot")
	dotText := ansi.Strip(strings.Join(renderMapTableTile(dot, 100, 10, true), "\n"))
	if !strings.Contains(dotText, "Northport") || strings.Contains(dotText, "10.00") || strings.Contains(dotText, "20.00") {
		t.Errorf("dot map without a value should show displayed fields only:\n%s", dotText)
	}
	bubble := dashboardGalleryTileState(t, "map-bubble")
	bubble.records = []map[string]any{
		{"city": "Southport", "latitude": 30.0, "longitude": 40.0, "users": "75"},
		{"city": "Northport", "latitude": 10.0, "longitude": 20.0, "users": "12"},
	}
	bubbleText := ansi.Strip(strings.Join(renderMapTableTile(bubble, 100, 10, true), "\n"))
	if !strings.Contains(bubbleText, "Southport") || !strings.Contains(bubbleText, "Northport") ||
		!strings.Contains(bubbleText, "75") ||
		strings.Count(bubbleText, "30.00") != 1 {
		t.Errorf("bubble map should show its radius value, not repeat latitude:\n%s", bubbleText)
	}
	connection := dashboardGalleryTileState(t, "map-connection")
	connectionText := ansi.Strip(strings.Join(renderMapTableTile(connection, 120, 10, true), "\n"))
	for _, want := range []string{"SYN → LAB", "52.52,13.40 → 32.08,34.78", "12"} {
		if !strings.Contains(connectionText, want) {
			t.Errorf("connection map missing %q:\n%s", want, connectionText)
		}
	}

	pie := dashboardGalleryTileState(t, "pie-relative")
	pieLines := renderTileBody(pie, 100, 12, true)
	pieText := ansi.Strip(strings.Join(pieLines, "\n"))
	for _, want := range []string{"99.7%", "0.3%", "▓"} {
		if !strings.Contains(pieText, want) {
			t.Errorf("pie split missing %q:\n%s", want, pieText)
		}
	}
	tinyPie := &tileRenderState{
		entry: catalog.DashboardTileEntry{Tile: catalog.DashboardTile{Visualization: "pieChart"}},
		records: []map[string]any{
			{"service": "main", "requests": "9999"},
			{"service": "tiny", "requests": "1"},
		},
	}
	tinyPieText := ansi.Strip(strings.Join(renderPieTile(tinyPie, 100, 12, true, false), "\n"))
	if !strings.Contains(tinyPieText, "<0.1%") {
		t.Errorf("tiny pie slice percentage = %s", tinyPieText)
	}

	for _, test := range []struct {
		slug string
		want string
	}{
		{"meter-custom", "ERROR+WARN of all"},
		{"meter-field", "races finished"},
		{"gauge", "of 100 %"},
	} {
		t.Run(test.slug, func(t *testing.T) {
			text := ansi.Strip(strings.Join(renderTileBody(dashboardGalleryTileState(t, test.slug), 80, 8, true), "\n"))
			if !strings.Contains(text, test.want) {
				t.Errorf("meter label %q missing:\n%s", test.want, text)
			}
		})
	}
	gauge := dashboardGalleryTileState(t, "gauge")
	gauge.records = []map[string]any{{"value": "6.4"}}
	gaugeLines := renderMeterTile(gauge, 12, 4, true)
	if len(gaugeLines) < 3 || !strings.Contains(ansi.Strip(gaugeLines[2]), "█") {
		t.Errorf("positive 6.4%% gauge value has no filled cell: %q", gaugeLines)
	}

	content := strings.Repeat("synthetic-content-", 5)
	tableState := &tileRenderState{
		entry: catalog.DashboardTileEntry{Tile: catalog.DashboardTile{
			Visualization: "table",
			VisualizationSettings: catalog.DashboardVizSettings{
				Table: &catalog.DashboardTableCfg{ColumnOrder: []string{`["loglevel"]`, `["count"]`, `["duration"]`, `["content"]`}},
			},
		}},
		records: []map[string]any{{"loglevel": "ERROR", "count": "5027", "duration": "2306000", "content": content}},
	}
	tableText := ansi.Strip(strings.Join(renderTableTile(tableState, 100, 8, true), "\n"))
	if !strings.Contains(tableText, strings.Repeat("synthetic-content-", 3)) {
		t.Errorf("zoom table did not give the last text column remaining width:\n%s", tableText)
	}
	if !strings.Contains(tableText, "2.3ms") || strings.Contains(tableText, "2306000") {
		t.Errorf("table duration was not formatted:\n%s", tableText)
	}
	columns := tableColumnsForTile([]map[string]any{{"count": "5027", "loglevel": "ERROR"}}, catalog.DashboardVizSettings{})
	if len(columns) != 2 || columns[0] != "loglevel" || columns[1] != "count" {
		t.Errorf("default table columns = %v, want dimensions before numeric columns", columns)
	}
	duration := formatTableCell("2306000", "response.duration", catalog.DashboardVizSettings{}, false)
	if duration == "2306000" || !strings.Contains(duration, "ms") {
		t.Errorf("table duration = %q, want formatted nanoseconds", duration)
	}
	if got := dashboardRecordValue("duration", "2306000"); got == "2306000" || !strings.Contains(got, "ms") {
		t.Errorf("record duration = %q, want formatted nanoseconds", got)
	}
	for _, slug := range []string{"record-list", "record-view"} {
		recordText := ansi.Strip(strings.Join(renderRecordCardsTile(dashboardGalleryTileState(t, slug), 100, 16, true), "\n"))
		if !strings.Contains(recordText, "2.3ms") || strings.Contains(recordText, "2306000") {
			t.Errorf("%s duration was not formatted:\n%s", slug, recordText)
		}
	}
}

func TestDashboardSingleValueColorRulesAndViewNavigation(t *testing.T) {
	coloring := &catalog.DashboardColoring{ColorRules: []catalog.DashboardColorRule{
		{Field: "errors", Comparator: "≥", Value: 0, Color: "#00ff00"},
		{Field: "errors", Comparator: "≥", Value: 50, Color: "#ff0000"},
	}}
	class, ok := evalDashboardColoring(coloring, "errors", "104")
	if !ok || class != dashboardColorClass("#ff0000") {
		t.Fatalf("last matching color rule = %q, want %q", class, dashboardColorClass("#ff0000"))
	}
	if first := dashboardColorClass("#00ff00"); first == class {
		t.Fatalf("test colors map to the same theme class %q", class)
	}
	cfg := &catalog.DashboardSingleValueCfg{RecordField: "errors", ColorThresholdTarget: "background"}
	expectedStyle := theme.Badge.Foreground(theme.Ink).Background(theme.Red).Render("104")
	st := &tileRenderState{
		entry: catalog.DashboardTileEntry{Tile: catalog.DashboardTile{
			Type:          "data",
			Visualization: "singleValue",
			VisualizationSettings: catalog.DashboardVizSettings{
				DataMapping: &catalog.DashboardDataMapping{Value: "errors"},
				SingleValue: cfg,
				Coloring:    coloring,
			},
		}},
		records:   []map[string]any{{"errors": "104"}},
		hasLoaded: true,
	}
	rendered := strings.Join(renderTileBody(st, 40, 6, true), "\n")
	if !strings.Contains(rendered, expectedStyle) {
		t.Errorf("single value did not apply the expected colored background block: %q", rendered)
	}
	thresholdTile := &tileRenderState{
		entry: catalog.DashboardTileEntry{Tile: catalog.DashboardTile{
			Type:          "data",
			Visualization: "singleValue",
			VisualizationSettings: catalog.DashboardVizSettings{
				SingleValue: &catalog.DashboardSingleValueCfg{
					RecordField: "errors", ColorThresholdTarget: "background",
				},
				Thresholds: []catalog.DashboardThreshold{{
					Field: "errors",
					Rules: []catalog.DashboardThresholdRule{{
						Comparator: ">=", Value: 50, Color: map[string]string{"Default": "red"},
					}},
				}},
			},
		}},
		records:   []map[string]any{{"errors": "104"}},
		hasLoaded: true,
	}
	thresholdClass, thresholdMatched := evalFieldThreshold(
		"errors",
		thresholdTile.records[0]["errors"],
		thresholdTile.entry.Tile.VisualizationSettings.Thresholds,
	)
	if !thresholdMatched || thresholdClass != "err" {
		t.Fatalf("single-value threshold result = %q, matched %t; want err", thresholdClass, thresholdMatched)
	}
	thresholdExpected := theme.Badge.Foreground(theme.Ink).Background(theme.Red).Render("104")
	thresholdRendered := strings.Join(renderTileBody(thresholdTile, 40, 6, true), "\n")
	if !strings.Contains(thresholdRendered, thresholdExpected) {
		t.Errorf("single value did not apply threshold styling %q: %q", thresholdExpected, thresholdRendered)
	}

	trend := dashboardGalleryTileState(t, "single-trend")
	trendText := ansi.Strip(strings.Join(renderTileBody(trend, 60, 8, true), "\n"))
	if !strings.Contains(trendText, "▲") || !strings.Contains(trendText, "%") {
		t.Errorf("single-value trend arrow missing for numeric-array field:\n%s", trendText)
	}

	v := dashboardGalleryView(t)
	markdownIndex := mustTileIndex(t, v.doc, "1")
	gridCard := ansi.Strip(v.renderTileCard(markdownIndex, 80, false))
	v.focus, v.zoomed = markdownIndex, true
	zoom := ansi.Strip(v.renderZoomedTile(80, 20))
	if !strings.Contains(gridCard, "Markdown") || !strings.Contains(zoom, "Markdown") {
		t.Errorf("Markdown fallback title differs between grid and zoom:\ngrid=%s\nzoom=%s", gridCard, zoom)
	}
	hintCount := 0
	for _, hint := range v.Hints() {
		if hint.Key == "r" {
			hintCount++
		}
	}
	if hintCount > 0 {
		t.Errorf("dashboard contributes duplicate refresh hint: %+v", v.Hints())
	}

	segmentApp := dashboardGalleryApp(t)
	raw, err := os.ReadFile("testdata/dashboard-gallery.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	settings, ok := doc["settings"].(map[string]any)
	if !ok {
		t.Fatal("gallery settings missing")
	}
	settings["defaultSegments"] = map[string]any{"enabled": false, "value": []any{}}
	raw, err = json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	segmentApp.ds.sources["dashboard-doc"] = func(_ context.Context, _ catalog.Scope, id string) ([]map[string]any, error) {
		return []map[string]any{{"id": id, "name": "Synthetic gallery", "content": string(raw)}}, nil
	}
	segmentApp.ds.segments = []exec.FilterSegmentRef{{ID: "synthetic-global"}}
	segmentView := openGalleryInApp(t, segmentApp)
	globalSegmentTile := mustTileIndex(t, segmentView.doc, "2")
	card := ansi.Strip(segmentView.renderTileCard(globalSegmentTile, 80, false))
	if strings.Contains(card, tileVizBadge(segmentView.tiles[globalSegmentTile].entry.Tile)+" S") {
		t.Errorf("global-only segments should not add a tile S badge: %s", card)
	}
	tileSegment := mustTileIndex(t, segmentView.doc, "43")
	card = ansi.Strip(segmentView.renderTileCard(tileSegment, 80, false))
	if !strings.Contains(card, tileVizBadge(segmentView.tiles[tileSegment].entry.Tile)+" S") {
		t.Errorf("tile-selected segments should add the tile S badge: %s", card)
	}
	segmentApp.Update(tea.WindowSizeMsg{Width: 160, Height: 50})
	footer := ansi.Strip(segmentApp.renderFooter())
	if count := strings.Count(footer, "r refresh"); count != 1 {
		t.Errorf("footer refresh hint count = %d, want one: %s", count, footer)
	}

	v.zoomed = false
	v.focus = 0
	before := ansi.Strip(v.View(160, 50))
	beforeFocus := v.focus
	v.handleKey(tea.KeyMsg{Type: tea.KeyCtrlD})
	after := ansi.Strip(v.View(160, 50))
	if v.focus == beforeFocus || before == after {
		t.Errorf("ctrl+d did not move the grid page: focus %d → %d", beforeFocus, v.focus)
	}
	pagedFocus := v.focus
	v.handleKey(tea.KeyMsg{Type: tea.KeyCtrlU})
	_ = v.View(160, 50)
	if v.focus == pagedFocus {
		t.Errorf("ctrl+u did not move the grid page back from tile %d", pagedFocus)
	}
	beforeFocus = v.focus
	v.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("pgdn")})
	if v.focus == beforeFocus {
		t.Errorf("pgdn did not move the grid page from tile %d", beforeFocus)
	}
	pagedFocus = v.focus
	v.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("pgup")})
	if v.focus == pagedFocus {
		t.Errorf("pgup did not move the grid page back from tile %d", pagedFocus)
	}
}

func TestDashboardTileMetadataAndClipping(t *testing.T) {
	v := dashboardGalleryView(t)
	timeCard := ansi.Strip(v.renderTileCard(mustTileIndex(t, v.doc, "42"), 80, false))
	if !strings.Contains(timeCard, "⏱-2h") {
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

func TestDashboardTileTimeframeGridBadgeIsCompact(t *testing.T) {
	now := catalog.Now()
	relativeSpec := &catalog.DashboardTileTimeframe{From: "-1d@d", To: "@d", Enabled: true}
	relative, ok := catalog.ParseDashboardTimeframe(relativeSpec.From, relativeSpec.To, now)
	if !ok {
		t.Fatal("failed to parse synthetic snapped timeframe")
	}
	if got := dashboardCompactTimeframeBadge(relativeSpec, relative); got != "-1d@d" {
		t.Errorf("relative grid timeframe badge = %q, want raw expression", got)
	}

	absoluteSpec := &catalog.DashboardTileTimeframe{
		From:    "2026-12-13T00:00:00Z",
		To:      "2026-12-14T00:00:00Z",
		Enabled: true,
	}
	absolute, ok := catalog.ParseDashboardTimeframe(absoluteSpec.From, absoluteSpec.To, now)
	if !ok {
		t.Fatal("failed to parse synthetic absolute timeframe")
	}
	if got := dashboardCompactTimeframeBadge(absoluteSpec, absolute); got != "24h" {
		t.Errorf("absolute grid timeframe badge = %q, want 24h", got)
	}

	v := dashboardGalleryView(t)
	index := mustTileIndex(t, v.doc, "42")
	st := v.tiles[index]
	st.entry.Tile.Timeframe = absoluteSpec
	st.timeframeLabel = absolute.Label
	st.timeframeBadge = dashboardCompactTimeframeBadge(absoluteSpec, absolute)
	grid := ansi.Strip(v.renderTileCard(index, 80, false))
	if !strings.Contains(grid, "⏱24h") || strings.Contains(grid, absolute.Label) {
		t.Errorf("grid card did not use a compact timeframe badge:\n%s", grid)
	}
	v.focus = index
	zoom := ansi.Strip(v.renderZoomedTile(100, 20))
	if !strings.Contains(zoom, absolute.Label) {
		t.Errorf("zoom header lost the full timeframe label %q:\n%s", absolute.Label, zoom)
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
	values := make([]float64, 48)
	for i := range values {
		values[i] = float64(i)
	}
	resampled := resampleSeries(values, 47)
	if len(resampled) != 47 || resampled[len(resampled)-1] != values[len(values)-1] {
		t.Errorf("resampling to a nearby bucket count lost the final value: %v", resampled)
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
