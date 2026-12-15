package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/Dynatrace/dtctl/pkg/exec"

	"github.com/dynatrace-oss/dtui/internal/tui/catalog"
	"github.com/dynatrace-oss/dtui/internal/tui/theme"
)

const maxConcurrentTileQueries = 5

type dashDocOwner struct{ v *dashboardView }
type dashVarOwner struct {
	v   *dashboardView
	key string
}
type dashTileOwner struct {
	v   *dashboardView
	idx int
}

type dashVarState struct {
	def      catalog.DashboardVariable
	options  []string
	selected []string
	allSel   bool
	resolved bool
	loading  bool
	err      error
}

type varPickerMode int

const (
	varPickerOff varPickerMode = iota
	varPickerSelectVar
	varPickerSelectOpt
	varPickerEditText
)

// dashboardView renders a Dynatrace dashboard document (document API) as a
// scrollable, keyboard-navigable grid of live DQL data tiles, markdown tiles,
// and interactive variables. Strictly read-only (ADR-0011).
type dashboardView struct {
	ds *dataSource
	id string
	// name starts from the list row and updates from the fetched document.
	name string
	rec  map[string]any // list-row metadata for links/fallback

	tf           catalog.Timeframe
	tfOverridden bool

	doc        *catalog.DashboardDoc
	docLoading bool
	docErr     error

	vars     []*dashVarState
	varByKey map[string]*dashVarState

	tiles      []*tileRenderState
	rowIndices [][]int // visual layout rows -> indices into tiles
	tileQueue  []int
	inFlight   int

	focus      int // focused tile index
	scrollY    int // vertical scroll offset in lines (grid mode)
	zoomed     bool
	zoomScroll int

	// Variable picker overlay state.
	varMode    varPickerMode
	varCursor  int
	optCursor  int
	optChecked map[string]bool
	textBuf    string

	width  int
	height int
	seq    int
}

func newDashboardView(ds *dataSource, id, name string, rec map[string]any, tf catalog.Timeframe) *dashboardView {
	if name == "" {
		name = id
	}
	return &dashboardView{
		ds:       ds,
		id:       id,
		name:     name,
		rec:      rec,
		tf:       tf,
		varByKey: map[string]*dashVarState{},
	}
}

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

func (v *dashboardView) Init() tea.Cmd { return v.Refresh() }

func (v *dashboardView) Refresh() tea.Cmd {
	v.seq++
	v.docLoading = true
	v.docErr = nil
	v.tiles = nil
	v.rowIndices = nil
	v.tileQueue = nil
	v.inFlight = 0
	v.vars = nil
	v.varByKey = map[string]*dashVarState{}
	v.focus = 0
	v.scrollY = 0
	v.zoomed = false
	v.zoomScroll = 0
	return v.ds.call(dashDocOwner{v}, v.seq, "dashboard-doc", catalog.Scope{}, v.id)
}

func (v *dashboardView) SetTimeframe(tf catalog.Timeframe) tea.Cmd {
	v.tf = tf
	v.tfOverridden = true
	if v.doc == nil {
		return v.Refresh()
	}
	v.seq++
	return v.reloadVarsAndTiles()
}

func (v *dashboardView) Busy() bool {
	if v.docLoading || v.inFlight > 0 || len(v.tileQueue) > 0 {
		return true
	}
	for _, vs := range v.vars {
		if vs.loading {
			return true
		}
	}
	return false
}

func (v *dashboardView) InputActive() bool {
	return v.varMode != varPickerOff
}

func (v *dashboardView) Crumb() string {
	return "dashboard: " + catalog.SafeText(v.name)
}

func (v *dashboardView) Echo() string {
	if t := v.focusedTile(); t != nil && t.entry.Tile.Type == "data" && t.dql != "" {
		return v.ds.echoQueryWithSegments(t.dql, t.segments)
	}
	return fmt.Sprintf("dtctl get dashboard %s", v.id)
}

func (v *dashboardView) DQL() string {
	if t := v.focusedTile(); t != nil && t.entry.Tile.Type == "data" {
		if t.dql != "" {
			return t.dql
		}
		if v.doc != nil {
			return v.doc.QueryForTile(t.entry.Tile)
		}
		return t.entry.Tile.Query
	}
	return ""
}

func (v *dashboardView) Selection() (map[string]any, *catalog.Entity) {
	return map[string]any{
		"type": "dashboard",
		"id":   v.id,
		"name": v.name,
	}, nil
}

func (v *dashboardView) YankText() (text, label string, ok bool) {
	if t := v.focusedTile(); t != nil {
		if t.entry.Tile.Type == "data" && t.dql != "" {
			return t.dql, "tile DQL", true
		}
		if t.entry.Tile.Type == "markdown" && t.entry.Tile.Content != "" {
			return t.entry.Tile.Content, "markdown", true
		}
	}
	return v.id, "dashboard id", true
}

func (v *dashboardView) Hints() []keyHint {
	if v.varMode != varPickerOff {
		switch v.varMode {
		case varPickerSelectVar:
			return []keyHint{{Key: "j/k", Desc: "variable"}, {Key: "enter", Desc: "edit"}, {Key: "esc", Desc: "close"}}
		case varPickerSelectOpt:
			return []keyHint{{Key: "j/k", Desc: "option"}, {Key: "space", Desc: "toggle"}, {Key: "a", Desc: "all"}, {Key: "enter", Desc: "apply"}, {Key: "esc", Desc: "back"}}
		case varPickerEditText:
			return []keyHint{{Key: "enter", Desc: "apply"}, {Key: "esc", Desc: "back"}}
		}
	}
	if v.zoomed {
		return []keyHint{
			{Key: "j/k", Desc: "scroll"},
			{Key: "ctrl+q", Desc: "DQL"},
			{Key: "c", Desc: "copy"},
			{Key: "o", Desc: "browser"},
			{Key: "esc", Desc: "back to grid"},
		}
	}
	hints := []keyHint{
		{Key: "j/k", Desc: "tile"},
		{Key: "enter", Desc: "zoom"},
	}
	if len(v.editableVisibleVars()) > 0 {
		hints = append(hints, keyHint{Key: "v", Desc: "vars"})
	}
	hints = append(hints,
		keyHint{Key: "ctrl+q", Desc: "DQL"},
		keyHint{Key: "o", Desc: "browser"},
		keyHint{Key: "pgdn", Desc: "page down"},
		keyHint{Key: "pgup", Desc: "page up"},
	)
	return hints
}

func (v *dashboardView) focusedTile() *tileRenderState {
	if v.focus >= 0 && v.focus < len(v.tiles) {
		return v.tiles[v.focus]
	}
	return nil
}

// --- Update ------------------------------------------------------------------

func (v *dashboardView) Update(msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case bodySizeMsg:
		v.width, v.height = m.width, m.height
		return nil
	case dataMsg:
		return v.handleData(m)
	case tea.KeyMsg:
		return v.handleKey(m)
	}
	return nil
}

func (v *dashboardView) handleData(msg dataMsg) tea.Cmd {
	if msg.seq != v.seq {
		return nil
	}
	switch owner := msg.owner.(type) {
	case dashDocOwner:
		if owner.v != v {
			return nil
		}
		v.docLoading = false
		if msg.err != nil {
			v.docErr = msg.err
			return nil
		}
		if len(msg.records) == 0 {
			v.docErr = fmt.Errorf("dashboard %q not found", v.id)
			return nil
		}
		rec := msg.records[0]
		if n := catalog.Str(rec, "name"); n != "" {
			v.name = n
		}
		doc, err := catalog.ParseDashboardDoc([]byte(catalog.Str(rec, "content")))
		if err != nil {
			v.docErr = err
			return nil
		}
		v.doc = doc
		if !v.tfOverridden && doc.Settings.DefaultTimeframe != nil && doc.Settings.DefaultTimeframe.Enabled {
			if parsed, ok := catalog.ParseDashboardTimeframe(
				doc.Settings.DefaultTimeframe.Value.From,
				doc.Settings.DefaultTimeframe.Value.To,
				catalog.Now(),
			); ok {
				v.tf = parsed
			}
		}
		v.buildTiles()
		v.initVariables()
		return v.dispatchPendingVarsOrTiles()

	case dashVarOwner:
		if owner.v != v {
			return nil
		}
		vs := v.varByKey[owner.key]
		if vs == nil {
			return nil
		}
		vs.loading = false
		vs.resolved = true
		vs.err = msg.err
		if msg.err == nil {
			vs.options = catalog.ExtractVariableOptions(msg.records)
			applyDefaultSelection(vs)
		}
		return v.dispatchPendingVarsOrTiles()

	case dashTileOwner:
		if owner.v != v {
			return nil
		}
		if owner.idx < 0 || owner.idx >= len(v.tiles) {
			return nil
		}
		st := v.tiles[owner.idx]
		st.loading = false
		st.hasLoaded = true
		st.records = msg.records
		st.err = msg.err
		st.notices = len(msg.notices)
		if v.inFlight > 0 {
			v.inFlight--
		}
		return v.dispatchTiles()
	}
	return nil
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

// --- Keys --------------------------------------------------------------------

func (v *dashboardView) handleKey(msg tea.KeyMsg) tea.Cmd {
	if v.varMode != varPickerOff {
		return v.handleVarPickerKey(msg)
	}
	if v.zoomed {
		switch msg.String() {
		case "esc", "z", "enter":
			v.zoomed = false
			v.zoomScroll = 0
			return claimKey
		case "j", "down":
			v.zoomScroll++
			return claimKey
		case "k", "up":
			if v.zoomScroll > 0 {
				v.zoomScroll--
			}
			return claimKey
		case "pgdn", "pgdown", "ctrl+d":
			v.zoomScroll += max(1, v.height/2)
			return claimKey
		case "pgup", "pageup", "ctrl+u":
			v.zoomScroll = max(0, v.zoomScroll-max(1, v.height/2))
			return claimKey
		case "g":
			v.zoomScroll = 0
			return claimKey
		}
		return nil
	}

	switch msg.String() {
	case "j", "down", "tab", "l", "right":
		if len(v.tiles) > 0 && v.focus < len(v.tiles)-1 {
			v.focus++
		}
		return claimKey
	case "k", "up", "shift+tab", "h", "left":
		if v.focus > 0 {
			v.focus--
		}
		return claimKey
	case "g":
		v.focus = 0
		v.scrollY = 0
		return claimKey
	case "G":
		if len(v.tiles) > 0 {
			v.focus = len(v.tiles) - 1
		}
		return claimKey
	case "pgdn", "pgdown", "ctrl+d":
		v.moveGridPage(1)
		return claimKey
	case "pgup", "pageup", "ctrl+u":
		v.moveGridPage(-1)
		return claimKey
	case "enter", "z":
		if len(v.tiles) > 0 {
			v.zoomed = true
			v.zoomScroll = 0
			return claimKey
		}
	case "v":
		editable := v.editableVisibleVars()
		if len(editable) == 0 {
			return status("no editable variables on this dashboard")
		}
		v.varCursor = 0
		if len(editable) == 1 && editable[0].def.Type != "code" {
			v.openVarEditor(editable[0])
		} else {
			v.varMode = varPickerSelectVar
		}
		return claimKey
	}
	return nil
}

func (v *dashboardView) moveGridPage(direction int) {
	if len(v.rowIndices) == 0 || direction == 0 {
		return
	}
	currentRow := 0
	for rowIndex, row := range v.rowIndices {
		for _, idx := range row {
			if idx == v.focus {
				currentRow = rowIndex
				goto found
			}
		}
	}
found:
	pageRows := max(1, (v.height-4)/6)
	targetRow := max(0, min(len(v.rowIndices)-1, currentRow+direction*pageRows))
	if targetRow == currentRow {
		return
	}
	if v.focus < 0 || v.focus >= len(v.tiles) {
		return
	}
	currentX := v.tiles[v.focus].entry.Layout.X
	bestIdx, bestDistance := v.rowIndices[targetRow][0], int(^uint(0)>>1)
	for _, idx := range v.rowIndices[targetRow] {
		distance := v.tiles[idx].entry.Layout.X - currentX
		if distance < 0 {
			distance = -distance
		}
		if distance < bestDistance {
			bestIdx, bestDistance = idx, distance
		}
	}
	v.focus = bestIdx
}

func (v *dashboardView) editableVisibleVars() []*dashVarState {
	var out []*dashVarState
	for _, vs := range v.vars {
		if vs.def.IsVisible() && (vs.def.IsEditable() || vs.def.Type == "code") {
			out = append(out, vs)
		}
	}
	return out
}

func (v *dashboardView) openVarEditor(vs *dashVarState) {
	if vs.def.Type == "code" {
		return
	}
	if vs.def.Type == "text" {
		v.textBuf = ""
		if len(vs.selected) > 0 {
			v.textBuf = vs.selected[0]
		}
		v.varMode = varPickerEditText
		return
	}
	v.optCursor = 0
	v.optChecked = map[string]bool{}
	for _, s := range vs.selected {
		v.optChecked[s] = true
	}
	v.varMode = varPickerSelectOpt
}

func (v *dashboardView) handleVarPickerKey(msg tea.KeyMsg) tea.Cmd {
	editable := v.editableVisibleVars()
	if len(editable) == 0 {
		v.varMode = varPickerOff
		return claimKey
	}
	if v.varCursor >= len(editable) {
		v.varCursor = len(editable) - 1
	}
	cur := editable[v.varCursor]

	switch v.varMode {
	case varPickerSelectVar:
		switch msg.String() {
		case "esc":
			v.varMode = varPickerOff
		case "j", "down":
			if v.varCursor < len(editable)-1 {
				v.varCursor++
			}
		case "k", "up":
			if v.varCursor > 0 {
				v.varCursor--
			}
		case "enter":
			if cur.def.Type == "code" {
				return status("code variable uses its default value only")
			}
			v.openVarEditor(cur)
		}
		return claimKey

	case varPickerSelectOpt:
		switch msg.String() {
		case "esc":
			if len(editable) == 1 {
				v.varMode = varPickerOff
			} else {
				v.varMode = varPickerSelectVar
			}
		case "j", "down":
			if v.optCursor < len(cur.options)-1 {
				v.optCursor++
			}
		case "k", "up":
			if v.optCursor > 0 {
				v.optCursor--
			}
		case " ":
			if cur.def.IsMultiple() && v.optCursor >= 0 && v.optCursor < len(cur.options) {
				opt := cur.options[v.optCursor]
				v.optChecked[opt] = !v.optChecked[opt]
			}
		case "a":
			if cur.def.IsMultiple() {
				allOn := len(v.optChecked) == len(cur.options)
				v.optChecked = map[string]bool{}
				if !allOn {
					for _, opt := range cur.options {
						v.optChecked[opt] = true
					}
				}
			}
		case "enter":
			if cur.def.IsMultiple() {
				var sel []string
				for _, opt := range cur.options {
					if v.optChecked[opt] {
						sel = append(sel, opt)
					}
				}
				cur.selected = sel
				cur.allSel = len(cur.options) > 0 && len(sel) == len(cur.options)
			} else if v.optCursor >= 0 && v.optCursor < len(cur.options) {
				cur.selected = []string{cur.options[v.optCursor]}
			}
			v.varMode = varPickerOff
			return v.recomputeAfterVarChange(cur.def.Key)
		}
		return claimKey

	case varPickerEditText:
		switch msg.Type {
		case tea.KeyEsc:
			if len(editable) == 1 {
				v.varMode = varPickerOff
			} else {
				v.varMode = varPickerSelectVar
			}
		case tea.KeyEnter:
			cur.selected = []string{v.textBuf}
			v.varMode = varPickerOff
			return v.recomputeAfterVarChange(cur.def.Key)
		case tea.KeyBackspace:
			runes := []rune(v.textBuf)
			if len(runes) > 0 {
				v.textBuf = string(runes[:len(runes)-1])
			}
		case tea.KeyRunes:
			v.textBuf += string(msg.Runes)
		case tea.KeySpace:
			v.textBuf += " "
		}
		return claimKey
	}
	return claimKey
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

// --- View --------------------------------------------------------------------

func (v *dashboardView) View(width, height int) string {
	v.width, v.height = width, height
	if width < 20 {
		width = 20
	}
	if height < 4 {
		height = 4
	}

	var b strings.Builder
	b.WriteString(v.renderHeader(width) + "\n")
	headerLines := 1

	if bar := v.renderVarsBar(width); bar != "" {
		b.WriteString(bar + "\n")
		headerLines++
	}
	bodyH := max(2, height-headerLines)

	if v.docLoading {
		b.WriteString(" " + theme.Spinner.Render(theme.Spin()+" loading dashboard…"))
		return b.String()
	}
	if v.docErr != nil {
		b.WriteString(" " + theme.Error.Render("✗ "+wrap(catalog.SafeText(v.docErr.Error()), width-3)))
		return b.String()
	}
	if v.varMode != varPickerOff {
		b.WriteString(v.renderVarPicker(width, bodyH))
		return b.String()
	}
	if len(v.tiles) == 0 {
		b.WriteString("\n" + lipgloss.PlaceHorizontal(width, lipgloss.Center, theme.Dim.Render("∅ dashboard has no tiles")))
		return b.String()
	}
	if v.zoomed {
		b.WriteString(v.renderZoomedTile(width, bodyH))
		return b.String()
	}
	b.WriteString(v.renderGrid(width, bodyH))
	return b.String()
}

func (v *dashboardView) renderHeader(width int) string {
	title := " " + theme.OverlayTitle.Render(catalog.SafeText(v.name))
	tfBadge := theme.Badge.Render(v.tf.Label)
	var statusStr string
	if v.doc != nil {
		totalData, doneData := 0, 0
		for _, st := range v.tiles {
			if st.entry.Tile.Type == "data" {
				totalData++
				if st.hasLoaded {
					doneData++
				}
			}
		}
		if v.Busy() {
			statusStr = theme.Spinner.Render(fmt.Sprintf("%s %d/%d tiles", theme.Spin(), doneData, totalData))
		} else {
			statusStr = theme.Dim.Render(fmt.Sprintf("%d tiles", len(v.tiles)))
		}
	}
	line := title + "  " + tfBadge
	if statusStr != "" {
		line += "  " + statusStr
	}
	return ansi.Truncate(line, width, "…")
}

func (v *dashboardView) renderVarsBar(width int) string {
	var parts []string
	for _, vs := range v.vars {
		if !vs.def.IsVisible() {
			continue
		}
		var valStr string
		switch {
		case vs.loading:
			valStr = theme.Spinner.Render(theme.Spin())
		case vs.err != nil:
			valStr = theme.Error.Render("err")
		case vs.def.IsMultiple() && vs.allSel && len(vs.options) > 0:
			valStr = theme.HeaderVal.Render(fmt.Sprintf("All (%d)", len(vs.options)))
		case len(vs.selected) == 0:
			valStr = theme.Dim.Render("∅")
		case len(vs.selected) == 1:
			valStr = theme.HeaderVal.Render(ansi.Truncate(catalog.SafeText(vs.selected[0]), 20, "…"))
		default:
			valStr = theme.HeaderVal.Render(fmt.Sprintf("%d selected", len(vs.selected)))
		}
		parts = append(parts, theme.Label.Render("$"+vs.def.Key)+"="+valStr)
	}
	if len(parts) == 0 {
		return ""
	}
	return ansi.Truncate(" "+strings.Join(parts, "  "), width, "…")
}

func (v *dashboardView) renderGrid(width, bodyH int) string {
	var allLines []string
	focusStart, focusEnd := 0, 0

	for _, idxs := range v.rowIndices {
		// Keep narrow terminal cards side-by-side when each still has a body
		// column after borders and padding.
		availableWidth := width - max(0, len(idxs)-1)
		sideBySide := len(idxs) > 1 && availableWidth/len(idxs) >= 12
		if !sideBySide {
			for _, idx := range idxs {
				start := len(allLines)
				card := v.renderTileCard(idx, width, false)
				cardLines := strings.Split(card, "\n")
				allLines = append(allLines, cardLines...)
				if idx == v.focus {
					focusStart, focusEnd = start, len(allLines)-1
				}
			}
			continue
		}

		// Proportional widths from 24-col grid weights.
		totalW := 0
		for _, idx := range idxs {
			totalW += max(1, v.tiles[idx].entry.Layout.W)
		}
		gap := len(idxs) - 1
		avail := width - gap
		widths := make([]int, len(idxs))
		used := 0
		for i, idx := range idxs {
			if i == len(idxs)-1 {
				widths[i] = avail - used
			} else {
				remainingCards := len(idxs) - i - 1
				maxWidth := avail - used - remainingCards*12
				w := avail * max(1, v.tiles[idx].entry.Layout.W) / totalW
				w = max(12, min(maxWidth, w))
				widths[i] = w
				used += w
			}
		}

		cards := make([]string, len(idxs))
		rowHasFocus := false
		for i, idx := range idxs {
			cards[i] = v.renderTileCard(idx, widths[i], false)
			if idx == v.focus {
				rowHasFocus = true
			}
		}
		// Join cards horizontally with a 1-space gutter.
		joined := cards[0]
		for i := 1; i < len(cards); i++ {
			joined = lipgloss.JoinHorizontal(lipgloss.Top, joined, " ", cards[i])
		}
		start := len(allLines)
		allLines = append(allLines, strings.Split(joined, "\n")...)
		if rowHasFocus {
			focusStart, focusEnd = start, len(allLines)-1
		}
	}

	// Keep focused tile in view.
	if focusStart < v.scrollY {
		v.scrollY = focusStart
	} else if focusEnd >= v.scrollY+bodyH {
		v.scrollY = focusEnd - bodyH + 1
	}
	maxScroll := max(0, len(allLines)-bodyH)
	if v.scrollY > maxScroll {
		v.scrollY = maxScroll
	}
	if v.scrollY < 0 {
		v.scrollY = 0
	}
	end := min(len(allLines), v.scrollY+bodyH)
	return strings.Join(allLines[v.scrollY:end], "\n")
}

func (v *dashboardView) renderTileCard(idx, cardW int, zoomed bool) string {
	st := v.tiles[idx]
	focused := idx == v.focus
	innerW := max(8, cardW-4) // border (2) + horizontal padding (2)

	maxLines := cardBodyMaxLines(st.entry, zoomed)
	bodyLines := renderTileBody(st, innerW, maxLines, zoomed)

	// Tile header line inside card.
	titleText := dashboardTileTitle(st.entry)
	badge := tileVizBadge(st.entry.Tile)
	if st.timeframeLabel != "" {
		gridLabel := st.timeframeBadge
		if gridLabel == "" {
			gridLabel = st.timeframeLabel
		}
		badge += " ⏱" + gridLabel
	}
	if st.showSegmentBadge {
		badge += " S"
	}
	meta := ""
	if st.entry.Tile.Type == "data" && st.hasLoaded && st.err == nil {
		if innerW >= 18 {
			meta = fmt.Sprintf(" %d", len(st.records))
		}
		if st.notices > 0 {
			meta += " ⚠"
		}
	}
	badgePart := theme.Dim.Render("[" + badge + meta + "]")
	titleMax := max(1, innerW-ansi.StringWidth(badgePart)-2)
	titleStyle := theme.PanelTitle2
	if focused {
		titleStyle = theme.PanelTitle
	}
	hdr := titleStyle.Render(ansi.Truncate(titleText, titleMax, "…")) + " " + badgePart

	content := hdr + "\n" + strings.Join(bodyLines, "\n")
	borderColor := theme.Border
	if focused {
		borderColor = theme.Accent
	}
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(borderColor).
		Padding(0, 1).
		Width(max(10, cardW-2))
	return box.Render(content)
}

func cardBodyMaxLines(entry catalog.DashboardTileEntry, zoomed bool) int {
	if zoomed {
		return 200
	}
	switch entry.Tile.Type {
	case "markdown":
		return 6
	case "code", "slo":
		return 3
	}
	switch entry.Tile.Visualization {
	case "singleValue", "meterBar", "gauge":
		return 3
	case "lineChart", "areaChart", "barChart", "bandChart":
		return 9
	case "categoricalBarChart", "pieChart", "donutChart", "honeycomb", "topList",
		"histogram", "heatmap", "scatterplot", "treemap":
		return 8
	default:
		return 8
	}
}

func tileVizBadge(t catalog.DashboardTile) string {
	if t.Type != "data" {
		return t.Type
	}
	switch t.Visualization {
	case "lineChart":
		return "line"
	case "areaChart":
		return "area"
	case "bandChart":
		return "band"
	case "barChart":
		return "bar"
	case "categoricalBarChart":
		return "bars"
	case "singleValue":
		return "value"
	case "pieChart":
		return "pie"
	case "donutChart":
		return "donut"
	case "meterBar":
		return "meter"
	case "gauge":
		return "gauge"
	case "topList":
		return "top"
	case "honeycomb":
		return "honeycomb"
	case "histogram":
		return "hist"
	case "heatmap":
		return "heat"
	case "scatterplot":
		return "scatter"
	case "treemap":
		return "tree"
	case "choropleth", "dotMap", "bubbleMap", "connectionMap":
		return "map"
	case "raw":
		return "raw"
	case "recordList":
		return "records"
	case "recordView":
		return "record"
	case "table":
		return "table"
	case "":
		return "data"
	default:
		return "unsupported viz " + t.Visualization
	}
}

func (v *dashboardView) renderZoomedTile(width, bodyH int) string {
	st := v.focusedTile()
	if st == nil {
		return ""
	}
	innerW := max(12, width-4)
	bodyLines := renderTileBody(st, innerW, max(10, bodyH-4), true)

	titleText := dashboardTileTitle(st.entry)
	badge := tileVizBadge(st.entry.Tile)
	if st.timeframeLabel != "" {
		badge += "  ⏱ " + st.timeframeLabel
	}
	if st.showSegmentBadge {
		badge += "  S"
	}
	hdr := " " + theme.OverlayTitle.Render(titleText) + "  " + theme.Badge.Render(badge)
	var lines []string
	lines = append(lines, hdr)
	if st.entry.Tile.Description != "" {
		lines = append(lines, " "+theme.Dim.Render(ansi.Truncate(catalog.SafeText(st.entry.Tile.Description), width-2, "…")))
	}
	lines = append(lines, theme.Rule.Render(strings.Repeat("─", width)))
	lines = append(lines, bodyLines...)

	maxScroll := max(0, len(lines)-bodyH)
	if v.zoomScroll > maxScroll {
		v.zoomScroll = maxScroll
	}
	end := min(len(lines), v.zoomScroll+bodyH)
	return strings.Join(lines[v.zoomScroll:end], "\n")
}

func dashboardTileTitle(entry catalog.DashboardTileEntry) string {
	if title := catalog.SafeText(entry.Tile.Title); title != "" {
		return title
	}
	if entry.Tile.Type == "markdown" {
		return "Markdown"
	}
	return "Tile " + entry.ID
}

func (v *dashboardView) renderVarPicker(width, bodyH int) string {
	editable := v.editableVisibleVars()
	if len(editable) == 0 {
		return ""
	}
	var lines []string
	switch v.varMode {
	case varPickerSelectVar:
		lines = append(lines, theme.OverlayTitle.Render("Dashboard Variables"))
		lines = append(lines, "")
		for i, vs := range editable {
			prefix := "  "
			style := lipgloss.NewStyle()
			if i == v.varCursor {
				prefix = "▸ "
				style = theme.Selected
			}
			curVal := strings.Join(vs.selected, ", ")
			if vs.def.IsMultiple() && vs.allSel {
				curVal = fmt.Sprintf("All (%d)", len(vs.options))
			}
			varType := vs.def.Type
			if vs.def.Type == "code" {
				varType = "code variable — default only"
			}
			row := fmt.Sprintf("%s$%-18s (%s)  = %s", prefix, vs.def.Key, varType, ansi.Truncate(catalog.SafeText(curVal), 36, "…"))
			lines = append(lines, style.Render(row))
		}
	case varPickerSelectOpt:
		cur := editable[v.varCursor]
		lines = append(lines, theme.OverlayTitle.Render("$"+cur.def.Key)+"  "+theme.Dim.Render("("+cur.def.Type+")"))
		lines = append(lines, "")
		if len(cur.options) == 0 {
			lines = append(lines, theme.Dim.Render("∅ no options returned"))
		} else {
			maxShow := max(5, bodyH-6)
			start := 0
			if v.optCursor >= maxShow {
				start = v.optCursor - maxShow + 1
			}
			end := min(len(cur.options), start+maxShow)
			for i := start; i < end; i++ {
				opt := cur.options[i]
				prefix := "  "
				style := lipgloss.NewStyle()
				if i == v.optCursor {
					prefix = "▸ "
					style = theme.Selected
				}
				box := ""
				if cur.def.IsMultiple() {
					if v.optChecked[opt] {
						box = "[x] "
					} else {
						box = "[ ] "
					}
				}
				lines = append(lines, style.Render(prefix+box+ansi.Truncate(catalog.SafeText(opt), max(10, width-14), "…")))
			}
		}
	case varPickerEditText:
		cur := editable[v.varCursor]
		lines = append(lines, theme.OverlayTitle.Render("Edit $"+cur.def.Key))
		lines = append(lines, "")
		lines = append(lines, "  "+theme.HeaderVal.Render(v.textBuf+"▌"))
	}
	return "\n" + lipgloss.PlaceHorizontal(width, lipgloss.Center, theme.OverlayBox.Render(strings.Join(lines, "\n")))
}
