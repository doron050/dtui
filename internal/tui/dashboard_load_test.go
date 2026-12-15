package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/dynatrace-oss/dtui/internal/tui/catalog"
)

func syntheticDashboardDoc(t *testing.T, tileCount int) *catalog.DashboardDoc {
	t.Helper()
	tiles := make(map[string]any, tileCount)
	layouts := make(map[string]any, tileCount)
	for i := 1; i <= tileCount; i++ {
		id := fmt.Sprint(i)
		slug := fmt.Sprintf("tile-%02d", i)
		tiles[id] = map[string]any{
			"type":                  "data",
			"title":                 slug,
			"query":                 fmt.Sprintf(`fetch spans | filter tile == %q`, slug),
			"visualization":         "singleValue",
			"visualizationSettings": map[string]any{"singleValue": map[string]any{"recordField": "count"}},
		}
		layouts[id] = map[string]any{"x": 0, "y": i - 1, "w": 24, "h": 1}
	}
	raw, err := json.Marshal(map[string]any{
		"version": 21,
		"tiles":   tiles,
		"layouts": layouts,
	})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := catalog.ParseDashboardDoc(raw)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func dashboardVariableTestDoc() *catalog.DashboardDoc {
	return &catalog.DashboardDoc{
		Variables: []catalog.DashboardVariable{
			{Key: "Base", Type: "text", DefaultValue: catalog.DashboardValue{"alpha"}},
			{Key: "Dependent", Type: "query", Input: `fetch spans | filter region == $Base | fields dependent_option`},
			{Key: "Independent", Type: "query", Input: `fetch spans | fields independent_option`},
		},
		Tiles: map[string]catalog.DashboardTile{
			"1": {Type: "data", Title: "Base tile", Query: `fetch spans | filter service == $Base | fields tile_base`, Visualization: "singleValue"},
			"2": {Type: "data", Title: "Dependent tile", Query: `fetch spans | filter service == $Dependent | fields tile_dependent`, Visualization: "singleValue"},
			"3": {Type: "data", Title: "Independent tile", Query: `fetch spans | filter service == $Independent | fields tile_independent`, Visualization: "singleValue"},
		},
		Layouts: map[string]catalog.DashboardLayout{
			"1": {X: 0, Y: 0, W: 8, H: 1},
			"2": {X: 8, Y: 0, W: 8, H: 1},
			"3": {X: 16, Y: 0, W: 8, H: 1},
		},
	}
}

func newDashboardVariableTestView(t *testing.T, runFn func(string) ([]map[string]any, error)) *dashboardView {
	t.Helper()
	v := newDashboardView(&dataSource{runFn: runFn}, "dashboard-synthetic-vars", "Synthetic variables", nil, catalog.DefaultTimeframe)
	v.doc = dashboardVariableTestDoc()
	v.buildTiles()
	v.initVariables()
	v.Update(bodySizeMsg{width: 120, height: 36})
	v.beginGeneration()
	return v
}

func TestDashboardLoadsOnlyVisibleTilesAndLookahead(t *testing.T) {
	var queries []string
	v := newDashboardView(&dataSource{
		runFn: func(dql string) ([]map[string]any, error) {
			queries = append(queries, dql)
			return []map[string]any{{"count": "1"}}, nil
		},
	}, "dashboard-synthetic-42", "Synthetic 42", nil, catalog.DefaultTimeframe)
	v.doc = syntheticDashboardDoc(t, 42)
	v.buildTiles()
	v.initVariables()
	v.Update(bodySizeMsg{width: 80, height: 20})
	v.beginGeneration()

	cmd := v.startTileQueries()
	want := map[string]bool{}
	lookaheadEnd := v.scrollY + 2*max(2, v.height-1) - 1
	for idx, r := range v.tileRanges {
		if r.start <= lookaheadEnd && r.end >= v.scrollY {
			want[dashboardQuerySlug(v.doc.QueryForTile(v.tiles[idx].entry.Tile))] = true
		}
	}
	wantInFlight := min(maxConcurrentTileQueries, len(want))
	if v.inFlight != wantInFlight {
		t.Fatalf("initial in-flight tile queries = %d, want %d (visible/lookahead tile count %d)", v.inFlight, wantInFlight, len(want))
	}
	driveCmd(v, cmd)

	got := map[string]bool{}
	for _, query := range queries {
		got[dashboardQuerySlug(query)] = true
	}
	if len(got) != len(want) {
		t.Fatalf("initial tile query set has %d tiles, want %d: got %v, want %v", len(got), len(want), got, want)
	}
	for slug := range want {
		if !got[slug] {
			t.Errorf("visible/lookahead tile %q was not queried", slug)
		}
	}
	if len(got) >= 42 {
		t.Fatalf("initial viewport queried all %d tiles", len(got))
	}

	before := len(queries)
	driveCmd(v, v.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}}))
	if len(queries) <= before {
		t.Fatal("scrolling to the end did not query newly visible tiles")
	}
	if !strings.Contains(strings.Join(queries[before:], "\n"), `tile == "tile-42"`) {
		t.Fatalf("end-of-grid query not issued after scrolling: %v", queries[before:])
	}
	if v.inFlight > maxConcurrentTileQueries {
		t.Fatalf("in-flight tile queries = %d, exceeds limit %d", v.inFlight, maxConcurrentTileQueries)
	}

	before = len(queries)
	refresh := v.Refresh()
	wantRefresh := map[string]bool{}
	lookaheadEnd = v.scrollY + 2*max(2, v.height-1) - 1
	for idx, r := range v.tileRanges {
		if r.start <= lookaheadEnd && r.end >= v.scrollY && v.tiles[idx].hasLoaded {
			wantRefresh[dashboardQuerySlug(v.doc.QueryForTile(v.tiles[idx].entry.Tile))] = true
		}
	}
	driveCmd(v, refresh)
	gotRefresh := map[string]bool{}
	for _, query := range queries[before:] {
		gotRefresh[dashboardQuerySlug(query)] = true
	}
	if len(gotRefresh) != len(wantRefresh) {
		t.Fatalf("refresh queried %d tiles, want %d loaded tiles in range: got %v, want %v", len(gotRefresh), len(wantRefresh), gotRefresh, wantRefresh)
	}
	for slug := range wantRefresh {
		if !gotRefresh[slug] {
			t.Errorf("refresh did not re-query in-range loaded tile %q", slug)
		}
	}
}

func TestDashboardSuspendCancelsAndResumesVisibleTiles(t *testing.T) {
	var mu sync.Mutex
	queryCounts := map[string]int{}
	started := make(chan context.Context, 1)
	finished := make(chan tea.Msg, 1)
	ds := &dataSource{
		runContextFn: func(ctx context.Context, dql string) ([]map[string]any, error) {
			slug := dashboardQuerySlug(dql)
			mu.Lock()
			queryCounts[slug]++
			call := queryCounts[slug]
			mu.Unlock()
			if slug == "tile-02" && call == 1 {
				started <- ctx
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return []map[string]any{{"count": "1"}}, nil
		},
	}
	v := newDashboardView(ds, "dashboard-synthetic-suspend", "Suspend", nil, catalog.DefaultTimeframe)
	t.Cleanup(func() {
		if v.generationCancel != nil {
			v.generationCancel()
		}
		if v.viewCancel != nil {
			v.viewCancel()
		}
	})
	v.doc = syntheticDashboardDoc(t, 42)
	v.buildTiles()
	v.initVariables()
	v.width, v.height = 80, 20
	v.beginGeneration()

	initialCmd := v.startTileQueries()
	if initialCmd == nil {
		t.Fatal("visible tile query returned no command")
	}
	initialMsg, ok := initialCmd().(tea.BatchMsg)
	if !ok || len(initialMsg) < 2 {
		t.Fatalf("initial visible tile commands = %T, want at least two batched queries", initialMsg)
	}
	firstResult := initialMsg[0]()
	firstMsg, ok := firstResult.(dataMsg)
	if !ok {
		t.Fatalf("first tile query returned %T, want dataMsg", firstResult)
	}
	v.Update(firstMsg)
	go func() { finished <- initialMsg[1]() }()

	var oldContext context.Context
	select {
	case oldContext = <-started:
	case <-time.After(time.Second):
		t.Fatal("second tile query did not start")
	}

	a := &app{stack: []viewModel{&homeView{}, v}, width: 80, height: 24}
	a.handleKey(key("esc"))
	select {
	case <-oldContext.Done():
	case <-time.After(time.Second):
		t.Fatal("popping the dashboard did not cancel its active query")
	}
	cancelledMsg := <-finished
	a.dispatch(cancelledMsg)

	resumeCmd := a.handleKey(key("-"))
	var drive func(tea.Cmd)
	drive = func(cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		switch msg := cmd().(type) {
		case tea.BatchMsg:
			for _, child := range msg {
				drive(child)
			}
		case dataMsg:
			drive(a.dispatch(msg))
		}
	}
	drive(resumeCmd)

	mu.Lock()
	defer mu.Unlock()
	if got := queryCounts["tile-01"]; got != 1 {
		t.Errorf("already-loaded first tile queried %d times, want once", got)
	}
	if got := queryCounts["tile-02"]; got != 2 {
		t.Errorf("cancelled second tile queried %d times, want cancellation plus one resumed query", got)
	}
	for _, idx := range v.visibleTileIndices() {
		slug := dashboardQuerySlug(v.doc.QueryForTile(v.tiles[idx].entry.Tile))
		if queryCounts[slug] == 0 {
			t.Errorf("visible tile %q was not queried after returning", slug)
		}
	}
}

func TestDashboardVariableEditRequeriesOnlyDependents(t *testing.T) {
	var queries []string
	v := newDashboardVariableTestView(t, func(dql string) ([]map[string]any, error) {
		queries = append(queries, dql)
		switch {
		case strings.Contains(dql, "dependent_option"):
			return []map[string]any{{"dependent_option": "dependent-service"}}, nil
		case strings.Contains(dql, "independent_option"):
			return []map[string]any{{"independent_option": "independent-service"}}, nil
		default:
			return []map[string]any{{"count": "1"}}, nil
		}
	})
	driveCmd(v, v.dispatchPendingVarsOrTiles())
	if !v.tiles[0].hasLoaded || !v.tiles[1].hasLoaded || !v.tiles[2].hasLoaded {
		t.Fatal("initial tile queries did not finish")
	}

	before := len(queries)
	v.varByKey["Base"].selected = []string{"beta"}
	driveCmd(v, v.recomputeAfterVarChange("Base"))
	updated := queries[before:]
	if len(updated) != 3 {
		t.Fatalf("variable edit issued %d queries, want dependent variable + 2 dependent tiles: %v", len(updated), updated)
	}
	if !strings.Contains(updated[0], `region == "beta"`) && !strings.Contains(updated[1], `region == "beta"`) && !strings.Contains(updated[2], `region == "beta"`) {
		t.Errorf("dependent query variable was not resolved with the changed value: %v", updated)
	}
	for _, query := range updated {
		for _, independent := range []string{"independent_option", "tile_independent"} {
			if strings.Contains(query, independent) {
				t.Errorf("independent query was re-run after editing Base: %s", query)
			}
		}
	}
	if !v.tiles[0].hasLoaded || !v.tiles[1].hasLoaded || !v.tiles[2].hasLoaded {
		t.Fatal("loaded tiles were not available after dependent re-query")
	}
}

func TestDashboardVariableEditRedispatchesPendingQueriesAndIgnoresStaleResults(t *testing.T) {
	var queries []string
	v := newDashboardVariableTestView(t, func(dql string) ([]map[string]any, error) {
		queries = append(queries, dql)
		switch {
		case strings.Contains(dql, "dependent_option"):
			return []map[string]any{{"dependent_option": "dependent-service"}}, nil
		case strings.Contains(dql, "independent_option"):
			return []map[string]any{{"independent_option": "independent-service"}}, nil
		default:
			return []map[string]any{{"count": "1"}}, nil
		}
	})
	oldCommand := v.dispatchPendingVarsOrTiles()
	oldGeneration := v.seq
	if !v.varByKey["Dependent"].loading || !v.varByKey["Independent"].loading {
		t.Fatal("initial query variables were not dispatched")
	}

	v.varByKey["Base"].selected = []string{"beta"}
	currentCommand := v.recomputeAfterVarChange("Base")
	if v.seq == oldGeneration {
		t.Fatal("variable edit did not advance the generation")
	}
	if !v.varByKey["Dependent"].loading || !v.varByKey["Independent"].loading {
		t.Fatal("pending variable queries were not redispatched in the current generation")
	}
	_ = oldCommand

	v.Update(dataMsg{
		owner:   dashVarOwner{v: v, key: "Independent"},
		seq:     oldGeneration,
		records: []map[string]any{{"independent_option": "stale-result"}},
	})
	if !v.varByKey["Independent"].loading || v.varByKey["Independent"].resolved {
		t.Fatal("stale variable result changed current-generation state")
	}

	driveCmd(v, currentCommand)
	if !v.varByKey["Independent"].resolved || !v.varByKey["Dependent"].resolved {
		t.Fatal("current-generation variable queries did not resolve")
	}
	if len(queries) < 5 {
		t.Fatalf("current generation did not run both variable queries and visible tiles: %v", queries)
	}
	if !v.tiles[0].hasLoaded {
		t.Fatal("tile query was stranded after the variable edit")
	}
}

func TestDashboardVariableCyclesUseDefaultsAndStillRunTiles(t *testing.T) {
	var queries []string
	v := newDashboardView(&dataSource{
		runFn: func(dql string) ([]map[string]any, error) {
			queries = append(queries, dql)
			return []map[string]any{{"count": "1"}}, nil
		},
	}, "dashboard-synthetic-cycle", "Synthetic cycle", nil, catalog.DefaultTimeframe)
	v.doc = &catalog.DashboardDoc{
		Variables: []catalog.DashboardVariable{
			{Key: "First", Type: "query", Input: `fetch spans | filter name == $Second`, DefaultValue: catalog.DashboardValue{"first-default"}},
			{Key: "Second", Type: "query", Input: `fetch spans | filter name == $First`, DefaultValue: catalog.DashboardValue{"second-default"}},
		},
		Tiles: map[string]catalog.DashboardTile{
			"1": {Type: "data", Title: "Cycle fallback", Query: `fetch spans | filter first == $First and second == $Second | fields count`, Visualization: "singleValue"},
		},
		Layouts: map[string]catalog.DashboardLayout{"1": {X: 0, Y: 0, W: 24, H: 1}},
	}
	v.buildTiles()
	v.initVariables()
	v.Update(bodySizeMsg{width: 120, height: 36})
	v.beginGeneration()

	for key, want := range map[string]string{"First": "first-default", "Second": "second-default"} {
		vs := v.varByKey[key]
		if !vs.cycle || !vs.resolved || len(vs.selected) != 1 || vs.selected[0] != want {
			t.Errorf("cycle variable %s = %+v, want resolved default %q", key, vs, want)
		}
	}
	if !strings.Contains(ansi.Strip(v.renderVarsBar(120)), "cycle; default") {
		t.Fatal("variable bar did not display a cycle error notice")
	}

	driveCmd(v, v.dispatchPendingVarsOrTiles())
	if len(queries) != 1 || !strings.Contains(queries[0], `first == "first-default"`) ||
		!strings.Contains(queries[0], `second == "second-default"`) {
		t.Fatalf("cycle defaults were not used by the tile query: %v", queries)
	}
	if !v.tiles[0].hasLoaded {
		t.Fatal("cycle prevented the dashboard tile from running")
	}
}

func TestDashboardRefreshCancelsPreviousGenerationContext(t *testing.T) {
	started := make(chan context.Context, 1)
	v := newDashboardView(&dataSource{
		runContextFn: func(ctx context.Context, _ string) ([]map[string]any, error) {
			started <- ctx
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}, "dashboard-synthetic-cancel", "Synthetic cancel", nil, catalog.DefaultTimeframe)
	defer func() {
		if v.generationCancel != nil {
			v.generationCancel()
		}
		v.viewCancel()
	}()
	v.doc = syntheticDashboardDoc(t, 1)
	v.buildTiles()
	v.Update(bodySizeMsg{width: 80, height: 20})

	first := v.Refresh()
	if first == nil {
		t.Fatal("first refresh returned no tile query")
	}
	go first()
	var oldContext context.Context
	select {
	case oldContext = <-started:
	case <-time.After(time.Second):
		t.Fatal("tile query did not start")
	}

	oldGeneration := v.seq
	_ = v.Refresh()
	if v.seq == oldGeneration {
		t.Fatal("refresh did not start a new generation")
	}
	select {
	case <-oldContext.Done():
	default:
		t.Fatal("refresh did not cancel the previous generation context")
	}
}
