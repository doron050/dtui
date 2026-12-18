package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/dynatrace-oss/dtui/internal/tui/catalog"
	"github.com/dynatrace-oss/dtui/internal/tui/theme"
)

type dashboardLineRange struct {
	start int
	end   int
}

type dashboardViewportCache struct {
	width       int
	height      int
	generation  uint64
	headerLines int
	valid       bool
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

	header, schemaNotice, varsBar, headerLines := v.renderChrome(width)
	var b strings.Builder
	b.WriteString(header + "\n")
	if schemaNotice != "" {
		b.WriteString(schemaNotice + "\n")
	}

	if varsBar != "" {
		b.WriteString(varsBar + "\n")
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
	v.cacheTileRanges(width, height, headerLines)
	return b.String()
}

func (v *dashboardView) primeMarkdownJobsForCurrentScreen() {
	if !v.hasMarkdownTiles || v.width <= 0 || v.height <= 0 {
		return
	}
	if v.zoomed {
		st := v.focusedTile()
		if st == nil || st.entry.Tile.Type != "markdown" {
			return
		}
	}
	if v.docLoading || v.docErr != nil || v.varMode != varPickerOff || len(v.tiles) == 0 {
		return
	}
	width, height := max(20, v.width), max(4, v.height)
	_, _, _, headerLines := v.renderChrome(width)
	bodyH := max(2, height-headerLines)
	if v.zoomed {
		v.renderZoomedTile(width, bodyH)
		return
	}
	v.ensureTileRangeCache(width, height)
}

func (v *dashboardView) renderChrome(width int) (header, schemaNotice, varsBar string, headerLines int) {
	header = v.renderHeader(width)
	var notices []string
	if notice := v.renderSchemaNotice(width); notice != "" {
		notices = append(notices, notice)
	}
	if notice := v.renderSettingDropNotice(width); notice != "" {
		notices = append(notices, notice)
	}
	schemaNotice = strings.Join(notices, "\n")
	varsBar = v.renderVarsBar(width)
	headerLines = lipgloss.Height(header)
	if schemaNotice != "" {
		headerLines += lipgloss.Height(schemaNotice)
	}
	if varsBar != "" {
		headerLines += lipgloss.Height(varsBar)
	}
	return
}

func (v *dashboardView) renderSettingDropNotice(width int) string {
	if v.doc == nil || !catalog.DashboardDocVersionSupported(v.doc.Version) {
		return ""
	}
	total := 0
	for _, tile := range v.doc.Tiles {
		total += len(tile.SettingDrops)
	}
	if total == 0 {
		return ""
	}
	message := fmt.Sprintf(" %d tile settings unreadable; using defaults", total)
	return ansi.Truncate(theme.Dim.Render(message), width, "…")
}

func (v *dashboardView) cacheTileRanges(width, height, headerLines int) {
	v.tileRangeCache = dashboardViewportCache{
		width:       width,
		height:      height,
		generation:  v.tileSetGeneration,
		headerLines: headerLines,
		valid:       true,
	}
}

func (v *dashboardView) invalidateTileRangeCache() {
	v.tileRangeCache.valid = false
}

func (v *dashboardView) ensureTileRangeCache(width, height int) {
	cache := v.tileRangeCache
	if cache.valid && cache.width == width && cache.height == height &&
		cache.generation == v.tileSetGeneration && len(v.tileRanges) == len(v.tiles) {
		return
	}
	_, _, _, headerLines := v.renderChrome(width)
	v.renderGrid(width, max(2, height-headerLines))
	v.cacheTileRanges(width, height, headerLines)
}

func (v *dashboardView) adjustCachedGridScroll(bodyH int) {
	if v.focus >= 0 && v.focus < len(v.tileRanges) {
		focused := v.tileRanges[v.focus]
		if focused.start < v.scrollY {
			v.scrollY = focused.start
		} else if focused.end >= v.scrollY+bodyH {
			v.scrollY = focused.end - bodyH + 1
		}
	}
	totalLines := 0
	for _, r := range v.tileRanges {
		totalLines = max(totalLines, r.end+1)
	}
	if maxScroll := max(0, totalLines-bodyH); v.scrollY > maxScroll {
		v.scrollY = maxScroll
	}
	if v.scrollY < 0 {
		v.scrollY = 0
	}
}

func (v *dashboardView) renderHeader(width int) string {
	title := " " + theme.OverlayTitle.Render(catalog.SafeText(v.name))
	tfBadge := theme.Badge.Render(catalog.SafeText(v.tf.Label))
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

func (v *dashboardView) renderSchemaNotice(width int) string {
	if v.doc == nil || catalog.DashboardDocVersionSupported(v.doc.Version) {
		return ""
	}
	message := fmt.Sprintf(
		" ⚠ Dashboard document version %d is outside the supported versions %d–%d; parsed best-effort",
		v.doc.Version,
		catalog.DashboardDocMinimumSupportedVersion,
		catalog.DashboardDocSupportedVersion,
	)
	return ansi.Truncate(theme.Error.Render(message), width, "…")
}

func (v *dashboardView) renderVarsBar(width int) string {
	var parts []string
	for _, vs := range v.vars {
		if !vs.def.IsVisible() {
			continue
		}
		key := strings.Join(strings.Fields(catalog.SafeText(vs.def.Key)), " ")
		var valStr string
		switch {
		case vs.cycle:
			valStr = theme.Error.Render("cycle; default")
		case vs.budgetFallback:
			valStr = theme.Error.Render("budget; default")
		case vs.loading:
			valStr = theme.Spinner.Render(theme.Spin())
		case vs.err != nil:
			valStr = theme.Error.Render("err")
		case vs.def.IsMultiple() && vs.allSel && len(vs.options) > 0:
			valStr = theme.HeaderVal.Render(fmt.Sprintf("All (%d)", len(vs.options)))
		case len(vs.selected) == 0:
			valStr = theme.Dim.Render("∅")
		case len(vs.selected) == 1:
			value := strings.Join(strings.Fields(catalog.SafeText(vs.selected[0])), " ")
			valStr = theme.HeaderVal.Render(ansi.Truncate(value, 20, "…"))
		default:
			valStr = theme.HeaderVal.Render(fmt.Sprintf("%d selected", len(vs.selected)))
		}
		parts = append(parts, theme.Label.Render("$"+key)+"="+valStr)
	}
	if len(parts) == 0 {
		return ""
	}
	return ansi.Truncate(" "+strings.Join(parts, "  "), width, "…")
}

func (v *dashboardView) renderGrid(width, bodyH int) string {
	var allLines []string
	focusStart, focusEnd := 0, 0
	v.tileRanges = make([]dashboardLineRange, len(v.tiles))

	for _, idxs := range v.rowIndices {
		// Keep narrow terminal cards side-by-side when each still has a body
		// column after borders and padding.
		availableWidth := max(0, width-max(0, len(idxs)-1))
		sideBySide := len(idxs) > 1 && availableWidth/len(idxs) >= 12
		if !sideBySide {
			for _, idx := range idxs {
				start := len(allLines)
				card := v.renderTileCard(idx, width, false)
				cardLines := strings.Split(card, "\n")
				allLines = append(allLines, cardLines...)
				v.tileRanges[idx] = dashboardLineRange{start: start, end: len(allLines) - 1}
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
		if totalW <= 0 {
			totalW = len(idxs)
		}
		gap := len(idxs) - 1
		avail := max(0, width-gap)
		widths := make([]int, len(idxs))
		used := 0
		for i, idx := range idxs {
			if i == len(idxs)-1 {
				widths[i] = max(1, avail-used)
			} else {
				remainingCards := len(idxs) - i - 1
				maxWidth := max(12, avail-used-remainingCards*12)
				w := avail * max(1, v.tiles[idx].entry.Layout.W) / max(1, totalW)
				w = max(12, min(maxWidth, w))
				widths[i] = w
				used += w
			}
		}

		cards := make([]string, len(idxs))
		bodyLines := make([][]string, len(idxs))
		targetBodyHeight := 0
		rowHasFocus := false
		for i, idx := range idxs {
			st := v.tiles[idx]
			innerW := max(8, widths[i]-4)
			bodyLines[i] = renderTileBody(st, innerW, cardBodyMaxLines(st.entry, false), false)
			targetBodyHeight = max(targetBodyHeight, len(bodyLines[i]))
			if idx == v.focus {
				rowHasFocus = true
			}
		}
		for i, idx := range idxs {
			cards[i] = v.renderTileCardWithBody(idx, widths[i], bodyLines[i], targetBodyHeight)
		}
		// Join cards horizontally with a 1-space gutter.
		joined := cards[0]
		for i := 1; i < len(cards); i++ {
			joined = lipgloss.JoinHorizontal(lipgloss.Top, joined, " ", cards[i])
		}
		start := len(allLines)
		joinedLines := strings.Split(joined, "\n")
		allLines = append(allLines, joinedLines...)
		for _, idx := range idxs {
			v.tileRanges[idx] = dashboardLineRange{start: start, end: len(allLines) - 1}
		}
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
	innerW := max(8, cardW-4) // border (2) + horizontal padding (2)
	maxLines := cardBodyMaxLines(st.entry, zoomed)
	bodyLines := renderTileBody(st, innerW, maxLines, zoomed)
	return v.renderTileCardWithBody(idx, cardW, bodyLines, len(bodyLines))
}

func (v *dashboardView) renderTileCardWithBody(idx, cardW int, bodyLines []string, targetBodyHeight int) string {
	st := v.tiles[idx]
	focused := idx == v.focus
	innerW := max(8, cardW-4) // border (2) + horizontal padding (2)
	if len(bodyLines) < targetBodyHeight {
		bodyLines = append(bodyLines, make([]string, targetBodyHeight-len(bodyLines))...)
	}
	// Tile header line inside card.
	titleText := dashboardTileTitle(st.entry)
	badge, titleMax := dashboardGridHeaderBadge(st, innerW, titleText)
	if badge == "" {
		titleMax = innerW
	}
	titleStyle := theme.PanelTitle2
	if focused {
		titleStyle = theme.PanelTitle
	}
	hdr := titleStyle.Render(ansi.Truncate(titleText, max(1, titleMax), "…"))
	if badge != "" {
		hdr += " " + theme.Dim.Render(badge)
	}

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

func dashboardGridHeaderBadge(st *tileRenderState, innerW int, titleText string) (string, int) {
	base := catalog.SafeText(tileVizBadge(st.entry.Tile))
	titleReserve := min(ansi.StringWidth(titleText), max(8, innerW*2/3))
	badgeWidth := innerW - titleReserve - 1

	timeframe := ""
	if st.timeframeLabel != "" {
		gridLabel := st.timeframeBadge
		if gridLabel == "" {
			gridLabel = st.timeframeLabel
		}
		timeframe = "⏱" + catalog.SafeText(gridLabel)
	}
	segment := st.showSegmentBadge
	count := ""
	if st.entry.Tile.Type == "data" && st.hasLoaded && st.err == nil {
		count = fmt.Sprint(len(st.records))
	}
	_, warning := noticeFor(st.queryNotices)

	renderBadge := func(viz string, includeCount bool) string {
		parts := []string{viz}
		if timeframe != "" {
			parts = append(parts, timeframe)
		}
		if segment {
			parts = append(parts, "S")
		}
		if includeCount && count != "" {
			parts = append(parts, count)
		}
		if warning {
			parts = append(parts, "⚠")
		}
		return "[" + strings.Join(parts, " ") + "]"
	}

	badge := renderBadge(base, true)
	if ansi.StringWidth(badge) > badgeWidth {
		badge = renderBadge(base, false)
	}
	if ansi.StringWidth(badge) > badgeWidth && strings.HasPrefix(base, "unsupported viz ") {
		badge = renderBadge(strings.TrimPrefix(base, "unsupported viz ")+"?", false)
	}
	if ansi.StringWidth(badge) > badgeWidth {
		return "", innerW
	}
	return badge, titleReserve
}

func cardBodyMaxLines(entry catalog.DashboardTileEntry, zoomed bool) int {
	if zoomed {
		return 200
	}
	typeDefault := 8
	switch entry.Tile.Type {
	case "markdown":
		typeDefault = 6
	case "code", "slo":
		typeDefault = 3
	}
	switch entry.Tile.Visualization {
	case "singleValue", "meterBar", "gauge":
		typeDefault = 3
	case "lineChart", "areaChart", "barChart", "bandChart":
		typeDefault = 9
	case "categoricalBarChart", "pieChart", "donutChart", "honeycomb", "topList",
		"histogram", "heatmap", "scatterplot", "treemap":
		typeDefault = 8
	}
	layoutLines := 16
	if entry.Layout.H < 9 {
		layoutLines = 2*max(0, entry.Layout.H) - 2
	}
	return max(typeDefault, layoutLines)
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

	titleText := dashboardTileTitle(st.entry)
	badge := catalog.SafeText(tileVizBadge(st.entry.Tile))
	if st.timeframeLabel != "" {
		badge += "  ⏱ " + catalog.SafeText(st.timeframeLabel)
	}
	if st.showSegmentBadge {
		badge += "  S"
	}
	hdr := " " + theme.OverlayTitle.Render(titleText) + "  " + theme.Badge.Render(catalog.SafeText(badge))
	var lines []string
	lines = append(lines, hdr)
	if st.entry.Tile.Description != "" {
		lines = append(lines, " "+theme.Dim.Render(ansi.Truncate(catalog.SafeText(st.entry.Tile.Description), width-2, "…")))
	}
	if dropLine := dashboardTileSettingDropLine(st, width-2); dropLine != "" {
		lines = append(lines, dropLine)
	}
	lines = append(lines, theme.Rule.Render(strings.Repeat("─", width)))
	maxLines := 200
	if dashboardZoomUsesFixedHeight(st) {
		maxLines = max(1, bodyH-lipgloss.Height(strings.Join(lines, "\n")))
	}
	bodyLines := renderTileBody(st, innerW, maxLines, true)
	lines = append(lines, bodyLines...)

	maxScroll := max(0, len(lines)-bodyH)
	if v.zoomScroll > maxScroll {
		v.zoomScroll = maxScroll
	}
	end := min(len(lines), v.zoomScroll+bodyH)
	return strings.Join(lines[v.zoomScroll:end], "\n")
}

func dashboardTileSettingDropLine(st *tileRenderState, width int) string {
	if len(st.entry.Tile.SettingDrops) == 0 {
		return ""
	}
	const maxPaths = 3
	visible := min(len(st.entry.Tile.SettingDrops), maxPaths)
	paths := make([]string, 0, visible+1)
	for _, path := range st.entry.Tile.SettingDrops[:visible] {
		paths = append(paths, strings.Join(strings.Fields(catalog.SafeText(path)), " "))
	}
	const prefix = " settings unreadable: "
	remaining := len(st.entry.Tile.SettingDrops) - len(paths)
	suffix := ""
	if remaining > 0 {
		suffix = fmt.Sprintf(", +%d more", remaining)
	}
	pathWidth := width - ansi.StringWidth(prefix) - ansi.StringWidth(suffix)
	if pathWidth < 1 {
		return theme.Dim.Render(ansi.Truncate(prefix+suffix, max(1, width), "…"))
	}
	pathList := ansi.Truncate(strings.Join(paths, ", "), pathWidth, "…")
	return theme.Dim.Render(prefix + pathList + suffix)
}

func dashboardTileTitle(entry catalog.DashboardTileEntry) string {
	if title := catalog.SafeText(entry.Tile.Title); title != "" {
		return title
	}
	if entry.Tile.Type == "markdown" {
		return "Markdown"
	}
	return "Tile " + catalog.SafeText(entry.ID)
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
			row := fmt.Sprintf("%s$%-18s (%s)  = %s", prefix, catalog.SafeText(vs.def.Key), catalog.SafeText(varType), ansi.Truncate(catalog.SafeText(curVal), 36, "…"))
			lines = append(lines, style.Render(row))
		}
	case varPickerSelectOpt:
		cur := editable[v.varCursor]
		lines = append(lines, theme.OverlayTitle.Render("$"+catalog.SafeText(cur.def.Key))+"  "+theme.Dim.Render("("+catalog.SafeText(cur.def.Type)+")"))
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
		lines = append(lines, theme.OverlayTitle.Render("Edit $"+catalog.SafeText(cur.def.Key)))
		lines = append(lines, "")
		lines = append(lines, "  "+theme.HeaderVal.Render(v.textBuf+"▌"))
	}
	return "\n" + lipgloss.PlaceHorizontal(width, lipgloss.Center, theme.OverlayBox.Render(strings.Join(lines, "\n")))
}
