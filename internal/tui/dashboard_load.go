package tui

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/Dynatrace/dtctl/pkg/exec"
	"github.com/dynatrace-oss/dtui/internal/tui/catalog"
)

const maxConcurrentTileQueries = 5

func dashboardCatalogSegments(refs []exec.FilterSegmentRef) []catalog.DashboardSegmentRef {
	out := make([]catalog.DashboardSegmentRef, 0, len(refs))
	for _, ref := range refs {
		segment := catalog.DashboardSegmentRef{ID: ref.ID}
		for _, variable := range ref.Variables {
			segment.Variables = append(segment.Variables, catalog.DashboardSegmentVariable{
				Name:   variable.Name,
				Values: append([]string(nil), variable.Values...),
			})
		}
		out = append(out, segment)
	}
	return out
}

func dashboardExecSegments(refs []catalog.DashboardSegmentRef) []exec.FilterSegmentRef {
	out := make([]exec.FilterSegmentRef, 0, len(refs))
	for _, ref := range refs {
		segment := exec.FilterSegmentRef{ID: ref.ID}
		for _, variable := range ref.Variables {
			if variable.Name == "" || len(variable.Values) == 0 {
				continue
			}
			segment.Variables = append(segment.Variables, exec.FilterSegmentVariable{
				Name:   variable.Name,
				Values: append([]string(nil), variable.Values...),
			})
		}
		out = append(out, segment)
	}
	return out
}

func (v *dashboardView) buildTiles() {
	rows := v.doc.LayoutRows()
	v.tiles = nil
	v.rowIndices = make([][]int, 0, len(rows))
	for _, row := range rows {
		idxs := make([]int, 0, len(row))
		for _, entry := range row {
			idx := len(v.tiles)
			v.tiles = append(v.tiles, &tileRenderState{entry: entry})
			idxs = append(idxs, idx)
		}
		v.rowIndices = append(v.rowIndices, idxs)
	}
}

func (v *dashboardView) initVariables() {
	sorted := catalog.SortVariablesByDeps(v.doc.Variables)
	v.vars = make([]*dashVarState, 0, len(sorted))
	v.varByKey = make(map[string]*dashVarState, len(sorted))
	for _, def := range sorted {
		vs := &dashVarState{def: def}
		switch def.Type {
		case "text":
			val := ""
			if len(def.DefaultValue) > 0 {
				val = def.DefaultValue[0]
			}
			vs.selected = []string{val}
			vs.resolved = true
		case "code":
			if len(def.DefaultValue) > 0 {
				vs.selected = []string{def.DefaultValue[0]}
			}
			vs.resolved = true
		case "csv":
			vs.options = catalog.ParseCSVOptions(def.Input)
			applyDefaultSelection(vs)
			vs.resolved = true
		case "query":
			// Resolved asynchronously in dependency order.
		default:
			vs.resolved = true
		}
		v.vars = append(v.vars, vs)
		v.varByKey[def.Key] = vs
	}
}

func applyDefaultSelection(vs *dashVarState) {
	def := vs.def
	if def.IsMultiple() {
		if def.DefaultValue.IsWildcard() || len(def.DefaultValue) == 0 {
			vs.selected = append([]string(nil), vs.options...)
			vs.allSel = true
			return
		}
		vs.selected = append([]string(nil), def.DefaultValue...)
		vs.allSel = len(vs.options) > 0 && len(vs.selected) == len(vs.options)
		return
	}
	// Single-select.
	if len(def.DefaultValue) > 0 && !def.DefaultValue.IsWildcard() {
		vs.selected = []string{def.DefaultValue[0]}
		return
	}
	if len(vs.options) > 0 {
		vs.selected = []string{vs.options[0]}
	}
}

func (v *dashboardView) reloadVarsAndTiles() tea.Cmd {
	v.tileQueue = nil
	v.inFlight = 0
	for _, vs := range v.vars {
		if vs.def.Type == "query" {
			vs.resolved = false
			vs.loading = false
			vs.err = nil
		}
	}
	return v.dispatchPendingVarsOrTiles()
}

func (v *dashboardView) resolvedVarMap() map[string]catalog.DashboardVarValue {
	out := make(map[string]catalog.DashboardVarValue, len(v.vars))
	for _, vs := range v.vars {
		if !vs.resolved {
			continue
		}
		out[vs.def.Key] = catalog.DashboardVarValue{
			Values:   vs.selected,
			Multiple: vs.def.IsMultiple(),
		}
	}
	return out
}

func (v *dashboardView) dispatchPendingVarsOrTiles() tea.Cmd {
	known := make(map[string]bool, len(v.vars))
	for _, vs := range v.vars {
		known[vs.def.Key] = true
	}
	var cmds []tea.Cmd
	anyPending := false
	resolvedMap := v.resolvedVarMap()
	start, end := catalog.TimeframeBounds(v.tf, catalog.Now())
	varMap := catalog.WithTimeframeVars(resolvedMap, start, end)

	for _, vs := range v.vars {
		if vs.resolved {
			continue
		}
		anyPending = true
		if vs.loading {
			continue
		}
		depsReady := true
		for _, dep := range catalog.VariableDeps(vs.def.Input, known) {
			if dep == vs.def.Key {
				continue
			}
			if depState := v.varByKey[dep]; depState != nil && !depState.resolved {
				depsReady = false
				break
			}
		}
		if !depsReady {
			continue
		}
		vs.loading = true
		q := catalog.SubstituteVariables(vs.def.Input, varMap)
		cmds = append(cmds, v.ds.queryWithOpts(dashVarOwner{v: v, key: vs.def.Key}, v.seq, q, queryOpts{
			maxRecords:     1000,
			timeframeStart: start,
			timeframeEnd:   end,
		}))
	}
	if anyPending {
		return tea.Batch(cmds...)
	}
	return v.startTileQueries()
}

func (v *dashboardView) startTileQueries() tea.Cmd {
	v.tileQueue = nil
	v.inFlight = 0
	now := catalog.Now()
	resolvedMap := v.resolvedVarMap()
	for i, st := range v.tiles {
		if st.entry.Tile.Type != "data" {
			continue
		}
		tf := v.tf
		st.timeframeLabel = ""
		st.timeframeBadge = ""
		if st.entry.Tile.Timeframe != nil && st.entry.Tile.Timeframe.Enabled {
			if override, ok := catalog.ParseDashboardTimeframe(st.entry.Tile.Timeframe.From, st.entry.Tile.Timeframe.To, now); ok {
				tf = override
				st.timeframeLabel = override.Label
				st.timeframeBadge = dashboardCompactTimeframeBadge(st.entry.Tile.Timeframe, override)
				if st.timeframeLabel == "" {
					st.timeframeLabel = "custom"
				}
			}
		}
		start, end := catalog.TimeframeBounds(tf, now)
		st.dql = catalog.SubstituteVariables(v.doc.QueryForTile(st.entry.Tile), catalog.WithTimeframeVars(resolvedMap, start, end))
		if st.entry.Tile.Segments.Enabled {
			st.showSegmentBadge = len(st.entry.Tile.Segments.Value) > 0
		} else {
			st.showSegmentBadge = v.doc.Settings.DefaultSegments.Enabled &&
				len(v.doc.Settings.DefaultSegments.Value) > 0
		}
		st.segments = dashboardExecSegments(
			catalog.DashboardSegmentsForTile(st.entry.Tile, v.doc.Settings, dashboardCatalogSegments(v.ds.segments)),
		)
		st.records = nil
		st.err = nil
		st.notices = 0
		st.loading = false
		st.hasLoaded = false
		v.tileQueue = append(v.tileQueue, i)
	}
	return v.dispatchTiles()
}

func (v *dashboardView) dispatchTiles() tea.Cmd {
	if len(v.tileQueue) == 0 || v.inFlight >= maxConcurrentTileQueries {
		return nil
	}
	now := catalog.Now()
	var cmds []tea.Cmd
	for len(v.tileQueue) > 0 && v.inFlight < maxConcurrentTileQueries {
		idx := v.tileQueue[0]
		v.tileQueue = v.tileQueue[1:]
		st := v.tiles[idx]
		st.loading = true
		v.inFlight++

		tf := v.tf
		if st.entry.Tile.Timeframe != nil && st.entry.Tile.Timeframe.Enabled {
			if override, ok := catalog.ParseDashboardTimeframe(st.entry.Tile.Timeframe.From, st.entry.Tile.Timeframe.To, now); ok {
				tf = override
			}
		}
		start, end := catalog.TimeframeBounds(tf, now)
		qopts := queryOpts{
			maxRecords:     st.entry.Tile.QuerySettings.MaxResultRecords,
			scanLimitGB:    st.entry.Tile.QuerySettings.DefaultScanLimitGbytes,
			timeframeStart: start,
			timeframeEnd:   end,
			segments:       st.segments,
			segmentsSet:    true,
		}
		cmds = append(cmds, v.ds.queryWithOpts(dashTileOwner{v: v, idx: idx}, v.seq, st.dql, qopts))
	}
	return tea.Batch(cmds...)
}

func (v *dashboardView) recomputeAfterVarChange(changedKey string) tea.Cmd {
	v.seq++
	// Invalidate any query variable that transitively depends on changedKey.
	dirty := map[string]bool{changedKey: true}
	known := make(map[string]bool, len(v.vars))
	for _, vs := range v.vars {
		known[vs.def.Key] = true
	}
	for _, vs := range v.vars {
		if vs.def.Type != "query" {
			continue
		}
		for _, dep := range catalog.VariableDeps(vs.def.Input, known) {
			if dirty[dep] {
				dirty[vs.def.Key] = true
				vs.resolved = false
				vs.loading = false
				vs.err = nil
				break
			}
		}
	}
	return v.dispatchPendingVarsOrTiles()
}
