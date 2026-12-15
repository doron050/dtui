package tui

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/dynatrace-oss/dtui/internal/tui/catalog"
)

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
