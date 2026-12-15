package catalog

import (
	"encoding/json"
	"math"
	"slices"
	"testing"
	"time"
)

func TestParseDashboardDocAndLayoutRows(t *testing.T) {
	raw := []byte(`{
		"version": 21,
		"settings": {
			"defaultTimeframe": {
				"enabled": true,
				"value": { "from": "now()-7d", "to": "now()" }
			}
		},
		"variables": [
			{ "key": "Env", "type": "csv", "input": "synthetic, staging", "multiple": true, "defaultValue": ["3420b2ac-f1cf-4b24-b62d-61ba1ba8ed05*"] },
			{ "key": "Threshold", "type": "text", "defaultValue": "50" }
		],
		"tiles": {
			"10": { "type": "data", "title": "Bottom", "query": "fetch logs", "visualization": "table" },
			"1":  { "type": "markdown", "content": "# Header" },
			"2":  { "type": "data", "title": "Left", "query": "fetch logs", "visualization": "singleValue" },
			"3":  { "type": "data", "title": "Right", "query": "fetch logs", "visualization": "lineChart" }
		},
		"layouts": {
			"1":  { "x": 0,  "y": 0, "w": 24, "h": 2 },
			"2":  { "x": 0,  "y": 2, "w": 12, "h": 6 },
			"3":  { "x": 12, "y": 2, "w": 12, "h": 6 },
			"10": { "x": 0,  "y": 8, "w": 24, "h": 8 }
		}
	}`)

	doc, err := ParseDashboardDoc(raw)
	if err != nil {
		t.Fatalf("ParseDashboardDoc: %v", err)
	}
	if doc.Version != 21 {
		t.Errorf("version = %d, want 21", doc.Version)
	}
	if !doc.Variables[0].DefaultValue.IsWildcard() {
		t.Errorf("Env defaultValue should be wildcard: %v", doc.Variables[0].DefaultValue)
	}
	if !slices.Equal([]string(doc.Variables[1].DefaultValue), []string{"50"}) {
		t.Errorf("Threshold defaultValue = %v, want [50]", doc.Variables[1].DefaultValue)
	}

	rows := doc.LayoutRows()
	if len(rows) != 3 {
		t.Fatalf("LayoutRows = %d rows, want 3", len(rows))
	}
	if len(rows[0]) != 1 || rows[0][0].ID != "1" {
		t.Errorf("row 0 = %+v, want [1]", rows[0])
	}
	if len(rows[1]) != 2 || rows[1][0].ID != "2" || rows[1][1].ID != "3" {
		t.Errorf("row 1 = %+v, want [2, 3]", rows[1])
	}
	if len(rows[2]) != 1 || rows[2][0].ID != "10" {
		t.Errorf("row 2 = %+v, want [10]", rows[2])
	}
}

func TestDashboardDocumentVersionSupportIsExplicitAndBestEffort(t *testing.T) {
	for _, tc := range []struct {
		version   int
		supported bool
	}{
		{version: 18, supported: false},
		{version: 19, supported: true},
		{version: 20, supported: true},
		{version: 21, supported: true},
		{version: 22, supported: false},
	} {
		if got := DashboardDocVersionSupported(tc.version); got != tc.supported {
			t.Errorf("DashboardDocVersionSupported(%d) = %v, want %v", tc.version, got, tc.supported)
		}
	}
	doc, err := ParseDashboardDoc([]byte(`{"version":22,"tiles":{},"layouts":{}}`))
	if err != nil || doc.Version != 22 {
		t.Fatalf("unsupported version should still parse best-effort: doc=%+v err=%v", doc, err)
	}
}

func TestDashboardTableSortVariantsAndLayoutBoundaries(t *testing.T) {
	var table DashboardTableCfg
	if err := json.Unmarshal([]byte(`{"sortBy":[
		{"field":"service","direction":"desc"},
		{"field":"time","direction":"asc"}
	]}`), &table); err != nil {
		t.Fatalf("unmarshal legacy sort array: %v", err)
	}
	if table.SortBy.Field != "service" || table.SortBy.Direction != "desc" {
		t.Fatalf("legacy sort array selected %+v, want its first entry", table.SortBy)
	}
	if err := json.Unmarshal([]byte(`{"sortBy":{"column":"time","order":"asc"}}`), &table); err != nil {
		t.Fatalf("unmarshal sort aliases: %v", err)
	}
	if table.SortBy.Field != "time" || table.SortBy.Direction != "asc" {
		t.Fatalf("sort aliases parsed as %+v, want time/asc", table.SortBy)
	}
	var emptySort DashboardTableCfg
	if err := json.Unmarshal([]byte(`{"sortBy":[]}`), &emptySort); err != nil {
		t.Fatalf("unmarshal empty sort array: %v", err)
	}
	if emptySort.SortBy.Field != "" || emptySort.SortBy.Direction != "" {
		t.Fatalf("empty sort array produced %+v, want an unset sort", emptySort.SortBy)
	}

	doc := DashboardDoc{
		Tiles: map[string]DashboardTile{
			"1": {}, "2": {}, "3": {}, "4": {}, "5": {}, "6": {}, "10": {}, "11": {}, "12": {},
		},
		Layouts: map[string]DashboardLayout{
			"1":  {X: 0, Y: 0, W: 12, H: 1},
			"2":  {X: 6, Y: 0, W: 12, H: 1},
			"3":  {X: 18, Y: 0, W: 6, H: 1},
			"4":  {X: 24, Y: 0, W: 1, H: 1},
			"5":  {X: 0, Y: 1, W: 0, H: 1},
			"6":  {X: 0, Y: 2, W: 12, H: 1},
			"10": {X: 0, Y: 2, W: 12, H: 1},
			"11": {X: 12, Y: 2, W: 12, H: 1},
		},
	}
	ordered := doc.OrderedTiles()
	if got := []string{ordered[5].ID, ordered[6].ID}; !slices.Equal(got, []string{"6", "10"}) {
		t.Fatalf("equal-position numeric tile IDs ordered as %v, want [6 10]", got)
	}
	if ordered[4].Layout.W != DashboardGridCols {
		t.Fatalf("nonpositive tile width = %d, want %d", ordered[4].Layout.W, DashboardGridCols)
	}
	rows := doc.LayoutRows()
	wantRows := [][]string{
		{"1"},
		{"2", "3"},
		{"4"},
		{"5"},
		{"6"},
		{"10", "11"},
		{"12"},
	}
	if len(rows) != len(wantRows) {
		t.Fatalf("layout rows = %d, want %d: %+v", len(rows), len(wantRows), rows)
	}
	for i, row := range rows {
		got := make([]string, len(row))
		for j, entry := range row {
			got[j] = entry.ID
		}
		if !slices.Equal(got, wantRows[i]) {
			t.Errorf("layout row %d = %v, want %v", i, got, wantRows[i])
		}
	}
	if got := rows[len(rows)-1][0].Layout.Y; got != math.MaxInt32 {
		t.Errorf("missing layout Y = %d, want MaxInt32", got)
	}
}

func TestDashboardWildcardRequiresExactToken(t *testing.T) {
	if !(DashboardValue{DashboardWildcardToken}).IsWildcard() {
		t.Fatal("Dynatrace wildcard token should be recognized")
	}
	if (DashboardValue{"foo*"}).IsWildcard() {
		t.Fatal("ordinary values ending with * must not be treated as wildcard")
	}
}

func TestSortVariablesByDeps(t *testing.T) {
	vars := []DashboardVariable{
		{Key: "Page", Type: "query", Input: "fetch user.events | filter $Frontend == \"*\""},
		{Key: "Frontend", Type: "query", Input: "smartscapeNodes FRONTEND | fields name"},
		{Key: "Label", Type: "text", DefaultValue: DashboardValue{"ok"}},
	}
	sorted := SortVariablesByDeps(vars)
	keys := []string{sorted[0].Key, sorted[1].Key, sorted[2].Key}
	// Frontend must come before Page.
	if slices.Index(keys, "Frontend") > slices.Index(keys, "Page") {
		t.Errorf("expected Frontend before Page, got %v", keys)
	}
}

func TestSortVariablesByDepsKeepsReadyOrderUntilAllDependenciesResolve(t *testing.T) {
	vars := []DashboardVariable{
		{Key: "Child", Type: "query", Input: "fetch spans | filter name == $First and name == $Second"},
		{Key: "Unrelated", Type: "text"},
		{Key: "Second", Type: "query", Input: "fetch spans"},
		{Key: "First", Type: "query", Input: "fetch spans"},
	}
	sorted := SortVariablesByDeps(vars)
	got := make([]string, len(sorted))
	for i, variable := range sorted {
		got[i] = variable.Key
	}
	want := []string{"Unrelated", "Second", "First", "Child"}
	if !slices.Equal(got, want) {
		t.Fatalf("variable order = %v, want stable topological order %v", got, want)
	}
}

func TestCyclicVariables(t *testing.T) {
	vars := []DashboardVariable{
		{Key: "First", Type: "query", Input: `fetch spans | filter name == $Second`},
		{Key: "Second", Type: "query", Input: `fetch spans | filter name == $First`},
		{Key: "Downstream", Type: "query", Input: `fetch spans | filter name == $First`},
		{Key: "Self", Type: "query", Input: `fetch spans | filter name == $Self`},
	}
	cyclic := CyclicVariables(vars)
	for _, key := range []string{"First", "Second", "Self"} {
		if !cyclic[key] {
			t.Errorf("variable %q not marked cyclic: %v", key, cyclic)
		}
	}
	if cyclic["Downstream"] {
		t.Errorf("downstream variable incorrectly marked cyclic: %v", cyclic)
	}
}

func TestSubstituteVariables(t *testing.T) {
	vars := map[string]DashboardVarValue{
		"Frontend": {Values: []string{"FRONTEND-1: Shop"}, Multiple: false},
		"Products": {Values: []string{"snyk", "trivy"}, Multiple: true},
		"Empty":    {Values: nil, Multiple: true},
		"Limit":    {Values: []string{"25"}, Multiple: false},
		"GroupBy":  {Values: []string{"host.name"}, Multiple: false},
		"Search":   {Values: []string{"error timeout"}, Multiple: false},
	}

	dql := `fetch logs | filter app == $Frontend and in(src, array($Products)) and in(x, $Empty) and matchesPhrase(content, $Search:triplequote) | summarize c=count(), by:{$GroupBy:backtick} | limit $Limit:noquote`
	got := SubstituteVariables(dql, vars)
	want := `fetch logs | filter app == "FRONTEND-1: Shop" and in(src, array("snyk", "trivy")) and in(x, null) and matchesPhrase(content, """error timeout""") | summarize c=count(), by:{` + "`host.name`" + `} | limit 25`
	if got != want {
		t.Errorf("SubstituteVariables:\n got: %s\nwant: %s", got, want)
	}
}

func TestExtractVariableOptions(t *testing.T) {
	// Single-column rows
	rows := []map[string]any{{"v": "*"}, {"v": "app-a"}, {"v": "app-a"}, {"v": ""}}
	if got := ExtractVariableOptions(rows); !slices.Equal(got, []string{"*", "app-a"}) {
		t.Errorf("single-col options = %v", got)
	}
	// Multi-column row with array "values" field (real security dashboard pattern)
	arrRows := []map[string]any{
		{"rawValues": []any{"a", "b"}, "values": []any{"a", "b"}},
	}
	if got := ExtractVariableOptions(arrRows); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("array-col options = %v", got)
	}
}

func TestParseDashboardTimeframeAndBounds(t *testing.T) {
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	tf, ok := ParseDashboardTimeframe("now()-7d", "now()", now)
	if !ok || tf.Label != "7d" {
		t.Fatalf("ParseDashboardTimeframe(now()-7d) = (%+v, %v)", tf, ok)
	}
	start, end := TimeframeBounds(tf, now)
	if start != "2026-04-24T12:00:00Z" || end != "2026-05-01T12:00:00Z" {
		t.Errorf("TimeframeBounds = (%s, %s)", start, end)
	}
	sub := SubstituteVariables(
		`fetch dt.system.events, from:toTimestamp($dt_timeframe_from)-1d, to:toTimestamp($dt_timeframe_to)`,
		WithTimeframeVars(nil, start, end),
	)
	want := `fetch dt.system.events, from:toTimestamp("2026-04-24T12:00:00Z")-1d, to:toTimestamp("2026-05-01T12:00:00Z")`
	if sub != want {
		t.Errorf("WithTimeframeVars sub = %q, want %q", sub, want)
	}
}

func TestParseTableColumnOrder(t *testing.T) {
	got := ParseTableColumnOrder([]string{`["Time"]`, `["Risk level"]`, "plain"})
	want := []string{"Time", "Risk level", "plain"}
	if !slices.Equal(got, want) {
		t.Errorf("ParseTableColumnOrder = %v, want %v", got, want)
	}
}

func TestEvalThreshold(t *testing.T) {
	rules := []DashboardThresholdRule{
		{Comparator: "=", Value: "CRITICAL", Color: map[string]string{"Default": "var(--dt-colors-charts-loglevel-emergency-default, #9033a3)"}},
		{Comparator: "≥", Value: 10, Color: map[string]string{"Default": "var(--dt-colors-charts-categorical-color-12-default, #cd3741)"}},
	}
	if cls, ok := EvalThreshold("CRITICAL", rules); !ok || cls != "crit" {
		t.Errorf("EvalThreshold(CRITICAL) = (%q, %v), want (crit, true)", cls, ok)
	}
	if cls, ok := EvalThreshold(12.0, rules); !ok || cls != "err" {
		t.Errorf("EvalThreshold(12) = (%q, %v), want (err, true)", cls, ok)
	}
	if _, ok := EvalThreshold(2.0, rules); ok {
		t.Errorf("EvalThreshold(2) should not match")
	}
}

func TestDashboardTimeframeExpressions(t *testing.T) {
	now := time.Date(2026, time.May, 6, 15, 42, 17, 0, time.FixedZone("offset", 2*60*60))
	tests := []struct {
		name      string
		from, to  string
		wantLabel string
		wantFrom  time.Time
		wantTo    time.Time
	}{
		{name: "relative seconds", from: "now()-30s", to: "now()", wantLabel: "30s", wantFrom: now.UTC().Add(-30 * time.Second), wantTo: now.UTC()},
		{name: "relative minutes", from: "now()-5m", to: "now()", wantLabel: "5m", wantFrom: now.UTC().Add(-5 * time.Minute), wantTo: now.UTC()},
		{name: "relative hours", from: "now()-2h", to: "now()", wantLabel: "2h", wantFrom: now.UTC().Add(-2 * time.Hour), wantTo: now.UTC()},
		{name: "relative days", from: "now()-7d", to: "now()", wantLabel: "7d", wantFrom: now.UTC().AddDate(0, 0, -7), wantTo: now.UTC()},
		{name: "relative month length", from: "now()-30d", to: "now()", wantLabel: "30d", wantFrom: now.UTC().AddDate(0, 0, -30), wantTo: now.UTC()},
		{name: "relative weeks", from: "now()-1w", to: "now()", wantLabel: "1w", wantFrom: now.UTC().AddDate(0, 0, -7), wantTo: now.UTC()},
		{name: "relative calendar months", from: "now()-1M", to: "now()", wantFrom: now.UTC().AddDate(0, -1, 0), wantTo: now.UTC()},
		{name: "relative years", from: "now()-1y", to: "now()", wantFrom: now.UTC().AddDate(-1, 0, 0), wantTo: now.UTC()},
		{name: "now", from: "now()", to: "now()", wantFrom: now.UTC(), wantTo: now.UTC()},
		{name: "now prefix without parentheses", from: "now-1d", to: "now", wantLabel: "1d", wantFrom: now.UTC().AddDate(0, 0, -1), wantTo: now.UTC()},
		{name: "positive offset", from: "now()+1d", to: "now()", wantFrom: now.UTC().AddDate(0, 0, 1), wantTo: now.UTC()},
		{name: "snap previous day", from: "-1d@d", to: "now()", wantFrom: time.Date(2026, time.May, 5, 0, 0, 0, 0, time.UTC), wantTo: now.UTC()},
		{name: "snap current day", from: "@d", to: "now()", wantFrom: time.Date(2026, time.May, 6, 0, 0, 0, 0, time.UTC), wantTo: now.UTC()},
		{name: "hour snap", from: "now()-2h@h", to: "now()", wantFrom: time.Date(2026, time.May, 6, 11, 0, 0, 0, time.UTC), wantTo: now.UTC()},
		{name: "week snap Monday", from: "@w", to: "now()", wantFrom: time.Date(2026, time.May, 4, 0, 0, 0, 0, time.UTC), wantTo: now.UTC()},
		{name: "month snap", from: "@M", to: "now()", wantFrom: time.Date(2026, time.May, 1, 0, 0, 0, 0, time.UTC), wantTo: now.UTC()},
		{name: "year snap", from: "@y", to: "now()", wantFrom: time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC), wantTo: now.UTC()},
		{name: "RFC3339", from: "2026-03-10T04:05:06-05:00", to: "2026-03-11T10:00:00Z",
			wantFrom: time.Date(2026, time.March, 10, 9, 5, 6, 0, time.UTC), wantTo: time.Date(2026, time.March, 11, 10, 0, 0, 0, time.UTC)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ParseDashboardTimeframe(tt.from, tt.to, now)
			if !ok {
				t.Fatal("ParseDashboardTimeframe rejected expression")
			}
			gotStart, gotEnd := TimeframeBounds(got, now)
			if gotStart != tt.wantFrom.Format(time.RFC3339) || gotEnd != tt.wantTo.Format(time.RFC3339) {
				t.Errorf("bounds = (%s, %s), want (%s, %s)", gotStart, gotEnd,
					tt.wantFrom.Format(time.RFC3339), tt.wantTo.Format(time.RFC3339))
			}
			if tt.wantLabel != "" && got.Label != tt.wantLabel {
				t.Errorf("label = %q, want %q", got.Label, tt.wantLabel)
			}
		})
	}
	if _, ok := ParseDashboardTimeframe("not-a-time", "now()", now); ok {
		t.Fatal("accepted invalid timeframe")
	}
}

func TestDashboardTileTimeframeShapes(t *testing.T) {
	doc, err := ParseDashboardDoc([]byte(`{
		"tiles": {
			"wrapped-on": {"type":"data","timeframe":{"tileTimeframe":{"from":"now()-2h","to":"now()"},"tileTimeframeEnabled":true}},
			"wrapped-off": {"type":"data","timeframe":{"tileTimeframe":{"from":"now()-7d","to":"now()"},"tileTimeframeEnabled":false}},
			"legacy": {"type":"data","timeframe":{"from":"now()-30d","to":"now()"}}
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := doc.Tiles["wrapped-on"].Timeframe; got == nil || !got.Enabled || got.From != "now()-2h" {
		t.Errorf("wrapped enabled timeframe = %+v", got)
	}
	if got := doc.Tiles["wrapped-off"].Timeframe; got == nil || got.Enabled {
		t.Errorf("wrapped disabled timeframe = %+v", got)
	}
	if got := doc.Tiles["legacy"].Timeframe; got == nil || !got.Enabled || got.To != "now()" {
		t.Errorf("legacy timeframe = %+v", got)
	}
}

func TestDashboardBaseQueryAndSegmentResolution(t *testing.T) {
	doc, err := ParseDashboardDoc([]byte(`{
		"settings": {"defaultSegments":{"enabled":true,"value":[{"id":"segment-dashboard","variables":[{"name":"env","values":["prod"]}]}]}},
		"content":{"baseQueries":[{"key":"base-a","name":"base","query":"fetch logs | filter active == true"}]},
		"tiles": {
			"continued":{"type":"data","query":"| summarize count()","baseQueryKey":"base-a"},
			"standalone":{"type":"data","query":"fetch logs | summarize count()","baseQueryKey":"base-a"},
			"tile-segments":{"type":"data","query":"fetch logs","segments":{"tileSegments":[{"id":"segment-tile","variables":[{"name":"env","values":"stage"}]}],"tileSegmentsEnabled":true}},
			"tile-segments-disabled":{"type":"data","query":"fetch logs","segments":{"tileSegments":[{"id":"segment-ignored","variables":"unknown-shape"}],"tileSegmentsEnabled":false}}
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	got := doc.QueryForTile(doc.Tiles["continued"])
	if got != "fetch logs | filter active == true\n| summarize count()" {
		t.Errorf("composed base query = %q", got)
	}
	if got := doc.QueryForTile(doc.Tiles["standalone"]); got != "fetch logs | summarize count()" {
		t.Errorf("base query was prepended to standalone query: %q", got)
	}
	global := []DashboardSegmentRef{{ID: "segment-global"}}
	for _, tt := range []struct {
		name string
		tile DashboardTile
		want []string
	}{
		{name: "dashboard default", tile: DashboardTile{}, want: []string{"segment-global", "segment-dashboard"}},
		{name: "tile override", tile: doc.Tiles["tile-segments"], want: []string{"segment-global", "segment-tile"}},
		{name: "disabled tile segments", tile: doc.Tiles["tile-segments-disabled"], want: []string{"segment-global", "segment-dashboard"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			refs := DashboardSegmentsForTile(tt.tile, doc.Settings, global)
			ids := make([]string, len(refs))
			for i, ref := range refs {
				ids[i] = ref.ID
			}
			if !slices.Equal(ids, tt.want) {
				t.Fatalf("segment ids = %v, want %v", ids, tt.want)
			}
			if tt.name == "tile override" {
				if len(refs[1].Variables) != 1 || refs[1].Variables[0].Name != "env" ||
					!slices.Equal(refs[1].Variables[0].Values, []string{"stage"}) {
					t.Errorf("tile segment variables = %+v", refs[1].Variables)
				}
			}
		})
	}
}

func TestDashboardVisualizationSettingsTolerateVariants(t *testing.T) {
	doc, err := ParseDashboardDoc([]byte(`{
		"tiles":{"1":{"type":"data","visualization":"categoricalBarChart","visualizationSettings":{
			"chartSettings":{"categoricalBarChartSettings":{"categoryAxis":"service.name","valueAxis":["errors","requests"],"layout":"vertical","groupMode":"stacked"}},
			"table":{"columnOrder":["[\"time\"]"],"hiddenColumns":[["secret"]],"enableSparklines":true,"sortBy":{"field":"errors","direction":"desc"}},
			"singleValue":{"recordField":"errors","trend":{"isVisible":true},"sparklineSettings":{"isVisible":true}},
			"valueBoundaries":{"min":{"mode":"custom","value":0},"max":{"mode":"data-field"}},
			"dataMapping":{"maxDataField":"ceiling","value":"errors"},
			"mapView":{"dataMapping":{"countryCode":"country"}},
			"coloring":{"colorRules":[{"colorMode":"custom-color","comparator":"≥","field":"errors","value":10,"customColor":{"Default":"var(--dt-color, #c4233b)"}}]},
			"unknownFutureSetting":{"value":true}
		}}}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	vs := doc.Tiles["1"].VisualizationSettings
	cfg := vs.ChartSettings.CategoricalBarChartSettings
	if len(cfg.CategoryAxis) != 1 || cfg.CategoryAxis[0] != "service.name" ||
		len(cfg.ValueAxis) != 2 || cfg.ValueAxis[1] != "requests" || cfg.Layout != "vertical" || cfg.GroupMode != "stacked" {
		t.Errorf("categorical chart settings = %+v", cfg)
	}
	if !vs.Table.EnableSparklines || vs.Table.SortBy.Field != "errors" || vs.Table.SortBy.Direction != "desc" {
		t.Errorf("table settings = %+v", vs.Table)
	}
	if vs.SingleValue == nil || vs.SingleValue.Trend == nil || !vs.SingleValue.Trend.IsVisible {
		t.Errorf("singleValue settings = %+v", vs.SingleValue)
	}
	if vs.ValueBoundaries == nil || vs.DataMapping.MaxDataField != "ceiling" || len(vs.Coloring.ColorRules) != 1 {
		t.Errorf("extended visualization settings = %+v", vs)
	}
}

func TestDashboardDataMappingAcceptsAxisAliasesAndConnectionFields(t *testing.T) {
	doc, err := ParseDashboardDoc([]byte(`{
		"tiles":{
			"axes":{"type":"data","visualizationSettings":{
				"dataMapping":{
					"xAxis":"count","yAxis":"avg_ms","value":"count",
					"displayedFields":["route"],"latitudes":"latitudes","longitudes":"longitudes",
					"fromLatitude":"from_lat","fromLongitude":"from_lon",
					"toLatitude":"to_lat","toLongitude":"to_lon"
				},
				"chartSettings":{
					"fieldMapping":{"lower":"bottom","upper":"top"},
					"bandChartSettings":{"lower":"lo","upper":"hi"}
				}
			}},
			"legacy":{"type":"data","visualizationSettings":{
				"dataMapping":{"x":"old_x","y":"old_y"}
			}}
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	mapping := doc.Tiles["axes"].VisualizationSettings.DataMapping
	if mapping == nil || mapping.X != "count" || mapping.Y != "avg_ms" ||
		mapping.Value != "count" || mapping.Latitudes != "latitudes" ||
		mapping.Longitudes != "longitudes" || len(mapping.DisplayedFields) != 1 ||
		mapping.DisplayedFields[0] != "route" {
		t.Fatalf("axis and connection mapping = %+v", mapping)
	}
	if mapping.FromLatitude != "from_lat" || mapping.FromLongitude != "from_lon" ||
		mapping.ToLatitude != "to_lat" || mapping.ToLongitude != "to_lon" {
		t.Errorf("connection endpoint mapping = %+v", mapping)
	}
	band := doc.Tiles["axes"].VisualizationSettings.ChartSettings.BandChartSettings
	if band == nil || band.Lower != "lo" || band.Upper != "hi" {
		t.Errorf("band chart settings = %+v", band)
	}
	fieldMapping := doc.Tiles["axes"].VisualizationSettings.ChartSettings.FieldMapping
	if fieldMapping == nil || fieldMapping.Lower != "bottom" || fieldMapping.Upper != "top" {
		t.Errorf("band field mapping = %+v", fieldMapping)
	}
	legacy := doc.Tiles["legacy"].VisualizationSettings.DataMapping
	if legacy == nil || legacy.X != "old_x" || legacy.Y != "old_y" {
		t.Errorf("legacy mapping aliases = %+v", legacy)
	}
}
