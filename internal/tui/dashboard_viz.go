package tui

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/Dynatrace/dtctl/pkg/exec"
	"github.com/Dynatrace/dtctl/pkg/output"
	"github.com/dynatrace-oss/dtui/internal/tui/catalog"
	"github.com/dynatrace-oss/dtui/internal/tui/theme"
)

// tileRenderState carries one tile's fetched data and status for rendering.
type tileRenderState struct {
	entry          catalog.DashboardTileEntry
	dql            string // resolved DQL after variable substitution
	records        []map[string]any
	loading        bool
	err            error
	notices        int
	mdCache        string
	mdWidth        int
	hasLoaded      bool
	segments       []exec.FilterSegmentRef
	timeframeLabel string
}

// mdLinkRe strips Markdown links `[label](url)` -> `label` in table cells.
var mdLinkRe = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)
var dashboardHexColorRe = regexp.MustCompile(`#([0-9a-fA-F]{6})`)

// renderTileBody renders the inner content of a dashboard tile (excluding its
// outer card border and header) within width x maxLines. When zoomed is true,
// tables and charts get fuller detail and line limits relax.
func renderTileBody(st *tileRenderState, width, maxLines int, zoomed bool) []string {
	if width < 8 {
		width = 8
	}
	if maxLines < 1 {
		maxLines = 1
	}

	switch st.entry.Tile.Type {
	case "markdown":
		return fitDashboardLines(renderMarkdownTile(st, width, maxLines, zoomed), width, maxLines)
	case "code":
		return fitDashboardLines([]string{
			theme.Dim.Render("code tile (JavaScript not executed in read-only TUI)"),
			theme.Dim.Render("press 'o' to open this dashboard in the browser"),
		}, width, maxLines)
	case "davis", "davisCopilot", "prompt":
		return fitDashboardLines([]string{
			theme.Dim.Render(catalog.SafeText(st.entry.Tile.Type) + " tile (analysis is not executed)"),
			theme.Dim.Render("press 'o' to open this dashboard in the browser"),
		}, width, maxLines)
	case "slo":
		id := catalog.SafeText(st.entry.Tile.Input)
		if id == "" {
			id = "—"
		}
		return fitDashboardLines([]string{
			theme.FactLabel.Render("SLO ") + theme.UID.Render(id),
			theme.Dim.Render("press 'o' to view in Dashboards or ':slos' for live SLO status"),
		}, width, maxLines)
	case "data":
		if st.loading {
			return fitDashboardLines([]string{theme.Spinner.Render(theme.Spin() + " running query…")}, width, maxLines)
		}
		if st.err != nil {
			errLines := strings.Split(wrap(catalog.SafeText(st.err.Error()), width-2), "\n")
			out := make([]string, 0, len(errLines))
			for i, l := range errLines {
				prefix := "  "
				if i == 0 {
					prefix = "✗ "
				}
				out = append(out, theme.Error.Render(prefix+l))
			}
			return fitDashboardLines(out, width, maxLines)
		}
		if !st.hasLoaded {
			return fitDashboardLines([]string{theme.Dim.Render("queued…")}, width, maxLines)
		}
		if len(st.records) == 0 {
			return fitDashboardLines([]string{theme.Dim.Render("∅ no data in timeframe")}, width, maxLines)
		}
		return fitDashboardLines(renderDataTile(st, width, maxLines, zoomed), width, maxLines)
	default:
		return fitDashboardLines([]string{theme.Dim.Render("unsupported tile type: " + catalog.SafeText(st.entry.Tile.Type))}, width, maxLines)
	}
}

func fitDashboardLines(lines []string, width, maxLines int) []string {
	if width < 1 {
		width = 1
	}
	if len(lines) > maxLines {
		lines = clampLinesWithMore(lines, maxLines)
	}
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = ansi.Truncate(line, width, "…")
	}
	return out
}

func renderMarkdownTile(st *tileRenderState, width, maxLines int, zoomed bool) []string {
	raw := strings.TrimSpace(st.entry.Tile.Content)
	if raw == "" {
		return []string{theme.Dim.Render("(empty markdown)")}
	}
	if st.mdCache == "" || st.mdWidth != width {
		style := "light"
		if lipgloss.HasDarkBackground() {
			style = "dark"
		}
		r, err := glamour.NewTermRenderer(
			glamour.WithStandardStyle(style),
			glamour.WithWordWrap(width),
		)
		if err != nil {
			st.mdCache = wrap(catalog.SafeText(raw), width)
		} else if rendered, err := r.Render(raw); err == nil {
			st.mdCache = strings.TrimSpace(rendered)
		} else {
			st.mdCache = wrap(catalog.SafeText(raw), width)
		}
		st.mdWidth = width
	}
	lines := strings.Split(st.mdCache, "\n")
	if zoomed {
		return lines
	}
	return clampLinesWithMore(lines, maxLines)
}

func renderDataTile(st *tileRenderState, width, maxLines int, zoomed bool) []string {
	viz := st.entry.Tile.Visualization
	switch viz {
	case "singleValue":
		return renderSingleValueTile(st, width, maxLines)
	case "meterBar", "gauge":
		return renderMeterTile(st, width, maxLines, viz == "gauge")
	case "lineChart", "areaChart", "bandChart":
		if hasTimeseriesShape(st.records) {
			return renderTimeseriesTile(st, width, maxLines, zoomed)
		}
		return renderTableTile(st, width, maxLines, zoomed)
	case "barChart":
		if hasTimeseriesShape(st.records) {
			return renderTimeseriesTile(st, width, maxLines, zoomed)
		}
		return renderCategoricalTile(st, width, maxLines, zoomed, false)
	case "categoricalBarChart":
		return renderCategoricalBarTile(st, width, maxLines, zoomed)
	case "honeycomb":
		return renderHoneycombTile(st, width, maxLines, zoomed)
	case "pieChart", "donutChart":
		return renderPieTile(st, width, maxLines, zoomed, viz == "donutChart")
	case "topList":
		return renderTopListTile(st, width, maxLines, zoomed)
	case "histogram":
		return renderHistogramTile(st, width, maxLines, zoomed)
	case "heatmap":
		return renderHeatmapTile(st, width, maxLines, zoomed)
	case "scatterplot":
		return renderScatterplotTile(st, width, maxLines, zoomed)
	case "treemap":
		return renderTreemapTile(st, width, maxLines, zoomed)
	case "choropleth", "dotMap", "bubbleMap", "connectionMap":
		return renderMapTableTile(st, width, maxLines, zoomed)
	case "raw":
		return renderRawTile(st, width, maxLines, zoomed)
	case "recordList", "recordView":
		return renderRecordCardsTile(st, width, maxLines, zoomed)
	case "table":
		return renderTableTile(st, width, maxLines, zoomed)
	default:
		return renderTableTile(st, width, maxLines, zoomed)
	}
}

// --- singleValue -------------------------------------------------------------

func renderSingleValueTile(st *tileRenderState, width, maxLines int) []string {
	rec := st.records[0]
	vs := st.entry.Tile.VisualizationSettings
	cfg := vs.SingleValue
	if st.entry.Tile.SingleValue != nil {
		cfg = st.entry.Tile.SingleValue
	}

	field := ""
	if cfg != nil && cfg.RecordField != "" {
		if _, ok := rec[cfg.RecordField]; ok {
			field = cfg.RecordField
		}
	}
	if field == "" && vs.DataMapping != nil {
		if _, ok := rec[vs.DataMapping.Value]; ok {
			field = vs.DataMapping.Value
		}
	}
	if field == "" {
		field = firstScalarField(rec)
	}
	val := rec[field]
	valueSeries := dashFloatSeries(val)
	if len(valueSeries) > 0 {
		for i := len(valueSeries) - 1; i >= 0; i-- {
			if !math.IsNaN(valueSeries[i]) {
				val = valueSeries[i]
				break
			}
		}
	}
	uo := findUnitOverride(vs.UnitsOverrides, field)

	var text string
	if f, ok := dashToFloat(val); ok {
		text = catalog.FormatDashboardNumber(f, uo)
	} else {
		text = catalog.SafeText(catalog.FormatValue(val))
	}
	if text == "" {
		text = "—"
	}

	if cfg != nil && cfg.PrefixIcon != "" {
		text = catalog.SafeText(cfg.PrefixIcon) + " " + text
	}
	styled := theme.HeaderVal.Render(text)
	if cls, ok := evalFieldThreshold(field, val, vs.Thresholds); ok {
		styled = dashboardClass(cls, text)
	} else if cls, ok := evalDashboardColoring(vs.Coloring, field, val); ok {
		styled = dashboardClass(cls, text)
	}

	var out []string
	out = append(out, " "+styled)

	// Optional label below value.
	label := ""
	showLabel := true
	if cfg != nil {
		if cfg.ShowLabel != nil {
			showLabel = *cfg.ShowLabel
		}
		if cfg.Label != "" {
			label = cfg.Label
		}
	}
	if vs.Label != nil {
		if vs.Label.ShowLabel != nil && !*vs.Label.ShowLabel {
			showLabel = false
		}
		if vs.Label.Label != "" {
			label = vs.Label.Label
		}
	}
	if label == "" && field != "" && !strings.EqualFold(field, st.entry.Tile.Title) {
		label = field
	}
	if showLabel && label != "" {
		out = append(out, " "+theme.Dim.Render(ansi.Truncate(catalog.SafeText(label), width-2, "…")))
	}

	// Optional sparkline if record carries a numericArray field.
	showSparkline := true
	if cfg != nil && cfg.SparklineSettings != nil {
		if cfg.SparklineSettings.IsVisible != nil {
			showSparkline = *cfg.SparklineSettings.IsVisible
		}
	}
	arr := valueSeries
	if len(arr) == 0 {
		arr = firstNumericArray(rec)
	}
	if maxLines >= 3 && showSparkline {
		if len(arr) > 1 {
			sparkW := width - 2
			if sparkW > 36 {
				sparkW = 36
			}
			if sparkW >= 6 {
				out = append(out, " "+output.RenderColoredSparkline(arr, sparkW))
			}
		}
	}
	if maxLines >= 2 && cfg != nil && cfg.Trend != nil && cfg.Trend.IsVisible && len(arr) > 1 {
		first, last := arr[0], arr[len(arr)-1]
		if !math.IsNaN(first) && !math.IsNaN(last) {
			change := 0.0
			if first != 0 {
				change = (last - first) / math.Abs(first) * 100
			}
			arrow := "→"
			if last > first {
				arrow = "▲"
			} else if last < first {
				arrow = "▼"
			}
			out = append(out, " "+theme.Dim.Render(fmt.Sprintf("%s %+.1f%%", arrow, change)))
		}
	}
	return clampLines(out, maxLines)
}

// --- meterBar / gauge --------------------------------------------------------

func renderMeterTile(st *tileRenderState, width, maxLines int, gauge bool) []string {
	rec := st.records[0]
	vs := st.entry.Tile.VisualizationSettings
	field := ""
	if vs.DataMapping != nil {
		field = vs.DataMapping.Value
	}
	if field == "" {
		field = firstNumericField(rec)
	}
	if field == "" {
		return renderSingleValueTile(st, width, maxLines)
	}
	val, _ := dashToFloat(rec[field])
	uo := findUnitOverride(vs.UnitsOverrides, field)
	formatted := catalog.FormatDashboardNumber(val, uo)
	minVal, maxVal := 0.0, val
	if uo != nil && (uo.DisplayUnit == "%" || uo.Suffix == "%") {
		maxVal = 100
	}
	if vs.ValueBoundaries != nil {
		minVal = dashboardValueBound(vs.ValueBoundaries.Min, vs.DataMapping, rec, true, minVal)
		maxVal = dashboardValueBound(vs.ValueBoundaries.Max, vs.DataMapping, rec, false, maxVal)
	}
	if maxVal <= minVal {
		maxVal = minVal + 1
	}
	barW := width - 2
	if barW < 10 {
		barW = 10
	}
	if barW > 40 {
		barW = 40
	}
	valLine := theme.Number.Render(formatted)
	if cls, ok := evalFieldThreshold(field, val, vs.Thresholds); ok {
		valLine = dashboardClass(cls, formatted)
	} else if cls, ok := evalDashboardColoring(vs.Coloring, field, val); ok {
		valLine = dashboardClass(cls, formatted)
	}
	out := []string{
		" " + valLine + "  " + theme.Dim.Render(catalog.SafeText(field)),
	}
	if gauge {
		out = append(out, " "+theme.Dim.Render("◜"+strings.Repeat("─", max(1, barW-2))+"◝"))
	}
	out = append(out, " "+output.RenderProgressBar(val-minVal, maxVal-minVal, barW, false))
	if gauge {
		out = append(out, " "+theme.Dim.Render(catalog.FormatDashboardNumber(minVal, uo)+" "+strings.Repeat(" ", max(1, barW-12))+catalog.FormatDashboardNumber(maxVal, uo)))
	}
	return clampLines(out, maxLines)
}

func dashboardValueBound(bound *catalog.DashboardBound, mapping *catalog.DashboardDataMapping, rec map[string]any, isMin bool, fallback float64) float64 {
	if bound == nil {
		return fallback
	}
	if strings.EqualFold(bound.Mode, "custom") {
		if value, ok := dashToFloat(bound.Value); ok {
			return value
		}
	}
	if strings.EqualFold(bound.Mode, "data-field") && mapping != nil {
		field := mapping.MaxDataField
		if isMin {
			field = mapping.MinDataField
		}
		if value, ok := dashToFloat(rec[field]); ok {
			return value
		}
	}
	return fallback
}

// --- timeseries (lineChart / areaChart / barChart) ---------------------------

type dashSeries struct {
	name   string
	values []float64
	unit   *catalog.DashboardUnitOverride
}

func hasTimeseriesShape(records []map[string]any) bool {
	if len(records) == 0 {
		return false
	}
	for _, rec := range records {
		if len(firstNumericArray(rec)) > 0 {
			return true
		}
	}
	return false
}

func renderTimeseriesTile(st *tileRenderState, width, maxLines int, zoomed bool) []string {
	viz := st.entry.Tile.Visualization
	if viz == "barChart" {
		return renderTimeseriesBarTile(st, width, maxLines, zoomed)
	}
	if viz == "bandChart" {
		if band := renderBandChartTile(st, width, maxLines, zoomed); len(band) > 0 {
			return band
		}
	}
	vs := st.entry.Tile.VisualizationSettings
	series := extractTimeseries(st.records, vs)
	if len(series) == 0 {
		return []string{theme.Dim.Render("∅ no timeseries values")}
	}

	maxSeries := 3
	if zoomed {
		maxSeries = 8
	}
	omitted := 0
	if len(series) > maxSeries {
		omitted = len(series) - maxSeries
		series = series[:maxSeries]
	}

	const yAxisW = 9
	chartW := width - yAxisW - 2
	if chartW < 12 {
		chartW = 12
	}

	showLegend := vs.Legend == nil || vs.Legend.ShowLegend == nil || *vs.Legend.ShowLegend
	// Reserve lines for legend + time axis.
	legendLines := 0
	if showLegend {
		legendLines = len(series)
	}
	if omitted > 0 {
		legendLines++
	}
	chartH := maxLines - legendLines - 1
	if zoomed && chartH > 14 {
		chartH = 14
	} else if !zoomed && chartH > 6 {
		chartH = 6
	}
	if chartH < 2 {
		chartH = 2
	}

	// Compute shared Y range across plotted series.
	minV, maxV := math.Inf(1), math.Inf(-1)
	for _, s := range series {
		for _, v := range s.values {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				continue
			}
			if v < minV {
				minV = v
			}
			if v > maxV {
				maxV = v
			}
		}
	}
	if math.IsInf(minV, 1) || math.IsInf(maxV, -1) {
		return []string{theme.Dim.Render("∅ all points null")}
	}
	if maxV == minV {
		maxV = minV + 1
	}

	// Plot primary series on braille canvas (and overlay up to 3 series).
	canvas := renderDashboardSeriesGraph(series, chartW, chartH, minV, maxV, viz == "areaChart")

	unit := series[0].unit
	topLbl := fmt.Sprintf("%*s", yAxisW, ansi.Truncate(catalog.FormatDashboardNumber(maxV, unit), yAxisW, "…"))
	botLbl := fmt.Sprintf("%*s", yAxisW, ansi.Truncate(catalog.FormatDashboardNumber(minV, unit), yAxisW, "…"))
	blankLbl := strings.Repeat(" ", yAxisW)

	var out []string
	for i, row := range canvas {
		lbl := blankLbl
		tick := "│"
		switch i {
		case 0:
			lbl = topLbl
			tick = "┤"
		case len(canvas) - 1:
			lbl = botLbl
			tick = "┤"
		}
		out = append(out, theme.Dim.Render(lbl+tick)+theme.Chart.Render(row))
	}

	// Time axis labels from timeframe field if present.
	if startLbl, endLbl := extractTimeframeLabels(st.records[0]); startLbl != "" {
		pad := chartW - len(startLbl) - len(endLbl)
		if pad < 1 {
			pad = 1
		}
		out = append(out, theme.Dim.Render(strings.Repeat(" ", yAxisW+1)+startLbl+strings.Repeat(" ", pad)+endLbl))
	}

	// Compact series legend with latest & avg stats.
	for i, s := range series {
		if !showLegend {
			break
		}
		lastV, avgV := seriesLastAvg(s.values)
		dot := theme.SeriesAt(i).Render("●")
		stats := fmt.Sprintf("last %s  avg %s",
			catalog.FormatDashboardNumber(lastV, s.unit),
			catalog.FormatDashboardNumber(avgV, s.unit))
		nameMax := width - ansi.StringWidth(stats) - 5
		if nameMax < 6 {
			nameMax = 6
		}
		name := ansi.Truncate(catalog.SafeText(s.name), nameMax, "…")
		out = append(out, fmt.Sprintf(" %s %s  %s", dot, name, theme.Dim.Render(stats)))
	}
	if omitted > 0 {
		out = append(out, theme.Dim.Render(fmt.Sprintf(" … +%d more series (enter to zoom)", omitted)))
	}
	return out
}

func extractTimeseries(records []map[string]any, vs catalog.DashboardVizSettings) []dashSeries {
	var wanted []string
	if vs.ChartSettings != nil && vs.ChartSettings.FieldMapping != nil {
		wanted = append(wanted, vs.ChartSettings.FieldMapping.LeftAxisValues...)
		wanted = append(wanted, vs.ChartSettings.FieldMapping.RightAxisValues...)
	}

	var out []dashSeries
	for _, rec := range records {
		dimLabel := recordDimensionLabel(rec, vs)
		arrFields := numericArrayFields(rec)
		if len(wanted) > 0 {
			var filtered []string
			for _, w := range wanted {
				if _, ok := rec[w]; ok && len(dashFloatSeries(rec[w])) > 0 {
					filtered = append(filtered, w)
				}
			}
			if len(filtered) > 0 {
				arrFields = filtered
			}
		}
		for _, f := range arrFields {
			vals := dashFloatSeries(rec[f])
			if len(vals) == 0 {
				continue
			}
			name := f
			if dimLabel != "" {
				if len(arrFields) == 1 {
					name = dimLabel
				} else {
					name = dimLabel + " · " + f
				}
			}
			out = append(out, dashSeries{
				name:   name,
				values: vals,
				unit:   findUnitOverride(vs.UnitsOverrides, f),
			})
		}
	}
	if vs.ChartSettings != nil && len(vs.ChartSettings.HiddenLegendFields) > 0 {
		hidden := map[string]bool{}
		for _, field := range vs.ChartSettings.HiddenLegendFields {
			hidden[field] = true
		}
		filtered := out[:0]
		for _, item := range out {
			field := item.name
			if separator := strings.LastIndex(field, " · "); separator >= 0 {
				field = field[separator+len(" · "):]
			}
			if !hidden[item.name] && !hidden[field] {
				filtered = append(filtered, item)
			}
		}
		out = filtered
	}
	return out
}

func renderDashboardSeriesGraph(series []dashSeries, width, height int, minV, maxV float64, filled bool) []string {
	bits := make([][]uint8, height)
	owners := make([][]int, height)
	for y := range height {
		bits[y] = make([]uint8, width)
		owners[y] = make([]int, width)
	}
	pixelW, pixelH := width*2, height*4
	valueRange := maxV - minV
	if valueRange <= 0 {
		valueRange = 1
	}
	for i, item := range series {
		points := resampleSeries(item.values, pixelW)
		prevX, prevY := -1, -1
		for x, value := range points {
			if math.IsNaN(value) || math.IsInf(value, 0) {
				prevX, prevY = -1, -1
				continue
			}
			normalized := (value - minV) / valueRange
			y := pixelH - 1 - int(normalized*float64(pixelH-1))
			y = max(0, min(pixelH-1, y))
			if filled {
				for fillY := y; fillY < pixelH; fillY++ {
					setDashboardPixel(bits, owners, x, fillY, i)
				}
			} else {
				if prevX >= 0 {
					drawDashboardLine(bits, owners, prevX, prevY, x, y, i)
				} else {
					setDashboardPixel(bits, owners, x, y, i)
				}
			}
			prevX, prevY = x, y
		}
	}
	out := make([]string, height)
	for y := range height {
		var line strings.Builder
		for x, pixel := range bits[y] {
			glyph := string(rune(0x2800 + int(pixel)))
			if pixel == 0 {
				line.WriteString(glyph)
			} else {
				line.WriteString(theme.SeriesAt(owners[y][x]).Render(glyph))
			}
		}
		out[y] = line.String()
	}
	return out
}

func setDashboardPixel(bits [][]uint8, owners [][]int, x, y, owner int) {
	if len(bits) == 0 || x < 0 || y < 0 || y >= len(bits)*4 || x >= len(bits[0])*2 {
		return
	}
	cellX, subX := x/2, x%2
	cellY, subY := y/4, y%4
	bits[cellY][cellX] |= brailleDotBit(subX, subY)
	owners[cellY][cellX] = owner
}

func drawDashboardLine(bits [][]uint8, owners [][]int, x0, y0, x1, y1, owner int) {
	dx, dy := x1-x0, y1-y0
	if dx < 0 {
		dx = -dx
	}
	if dy < 0 {
		dy = -dy
	}
	sx, sy := -1, -1
	if x0 < x1 {
		sx = 1
	}
	if y0 < y1 {
		sy = 1
	}
	err := dx - dy
	for {
		setDashboardPixel(bits, owners, x0, y0, owner)
		if x0 == x1 && y0 == y1 {
			break
		}
		e2 := 2 * err
		if e2 > -dy {
			err -= dy
			x0 += sx
		}
		if e2 < dx {
			err += dx
			y0 += sy
		}
	}
}

func renderTimeseriesBarTile(st *tileRenderState, width, maxLines int, zoomed bool) []string {
	series := extractTimeseries(st.records, st.entry.Tile.VisualizationSettings)
	if len(series) == 0 {
		return []string{theme.Dim.Render("∅ no timeseries values")}
	}
	maxValue := 0.0
	buckets := 0
	for _, s := range series {
		buckets = max(buckets, len(s.values))
		for _, value := range s.values {
			if !math.IsNaN(value) {
				maxValue = math.Max(maxValue, value)
			}
		}
	}
	if maxValue <= 0 {
		maxValue = 1
	}
	chartH := max(2, min(7, maxLines-2))
	if !zoomed {
		chartH = min(chartH, 4)
	}
	maxBuckets := max(1, (width-2)/max(1, len(series)))
	bucketLimit := min(buckets, maxBuckets)
	seriesValues := make([][]float64, len(series))
	for i := range series {
		seriesValues[i] = resampleSeries(series[i].values, bucketLimit)
	}
	var out []string
	for row := chartH; row > 0; row-- {
		var line strings.Builder
		line.WriteByte(' ')
		for bucket := 0; bucket < bucketLimit; bucket++ {
			for i, values := range seriesValues {
				glyph := " "
				if bucket < len(values) && !math.IsNaN(values[bucket]) &&
					values[bucket]/maxValue*float64(chartH) >= float64(row) {
					glyph = "█"
				}
				line.WriteString(theme.SeriesAt(i).Render(glyph))
			}
			if bucket < bucketLimit-1 {
				line.WriteByte(' ')
			}
		}
		out = append(out, line.String())
	}
	if len(series) > 1 {
		names := make([]string, 0, len(series))
		for _, s := range series {
			names = append(names, catalog.SafeText(s.name))
		}
		out = append(out, dashboardSeriesLegend(names, width))
	}
	if len(st.records) > 0 {
		if start, end := extractTimeframeLabels(st.records[0]); start != "" {
			out = append(out, " "+theme.Dim.Render(start+" → "+end))
		}
	}
	return clampLines(out, maxLines)
}

func renderBandChartTile(st *tileRenderState, width, maxLines int, zoomed bool) []string {
	series := extractTimeseries(st.records, st.entry.Tile.VisualizationSettings)
	low, high, avg := -1, -1, -1
	for i, s := range series {
		name := strings.ToLower(s.name)
		switch {
		case low < 0 && (strings.Contains(name, "low") || strings.Contains(name, "min") || strings.Contains(name, "lo")):
			low = i
		case high < 0 && (strings.Contains(name, "high") || strings.Contains(name, "max") || strings.Contains(name, "hi")):
			high = i
		case avg < 0 && (strings.Contains(name, "avg") || strings.Contains(name, "mean") || strings.Contains(name, "value")):
			avg = i
		}
	}
	if low < 0 || high < 0 {
		return nil
	}
	count := min(len(series[low].values), len(series[high].values))
	if count == 0 {
		return nil
	}
	minValue, maxValue := math.Inf(1), math.Inf(-1)
	for _, idx := range []int{low, high, avg} {
		if idx < 0 {
			continue
		}
		for _, value := range series[idx].values {
			if !math.IsNaN(value) {
				minValue, maxValue = math.Min(minValue, value), math.Max(maxValue, value)
			}
		}
	}
	if maxValue <= minValue {
		maxValue = minValue + 1
	}
	chartW := max(4, min(width-2, count))
	chartH := max(2, min(7, maxLines-2))
	if !zoomed {
		chartH = min(chartH, 4)
	}
	lows := resampleSeries(series[low].values, chartW)
	highs := resampleSeries(series[high].values, chartW)
	avgs := []float64(nil)
	if avg >= 0 {
		avgs = resampleSeries(series[avg].values, chartW)
	}
	var out []string
	for row := chartH - 1; row >= 0; row-- {
		yValue := maxValue - float64(row)/float64(max(1, chartH-1))*(maxValue-minValue)
		var line strings.Builder
		line.WriteByte(' ')
		for col := 0; col < chartW; col++ {
			glyph := " "
			if col < len(lows) && col < len(highs) && !math.IsNaN(lows[col]) && !math.IsNaN(highs[col]) &&
				yValue <= highs[col] && yValue >= lows[col] {
				glyph = "▒"
			}
			if col < len(avgs) && !math.IsNaN(avgs[col]) &&
				math.Abs(yValue-avgs[col]) <= (maxValue-minValue)/float64(max(2, chartH))*0.7 {
				glyph = "█"
			}
			line.WriteString(theme.Chart.Render(glyph))
		}
		out = append(out, line.String())
	}
	out = append(out, " "+theme.Dim.Render(series[low].name+" – "+series[high].name))
	return clampLines(out, maxLines)
}

func recordDimensionLabel(rec map[string]any, vs catalog.DashboardVizSettings) string {
	if vs.DataMapping != nil && len(vs.DataMapping.DisplayedFields) > 0 {
		var parts []string
		for _, f := range vs.DataMapping.DisplayedFields {
			if v, ok := rec[f]; ok && v != nil {
				if _, isArr := v.([]any); !isArr {
					if _, isMap := v.(map[string]any); !isMap {
						if s := catalog.FormatValue(v); s != "" {
							parts = append(parts, s)
						}
					}
				}
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, " / ")
		}
	}
	keys := sortedKeys(rec)
	for _, k := range keys {
		if k == "timeframe" || k == "interval" || k == "timestamp" {
			continue
		}
		if s, ok := rec[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

func extractTimeframeLabels(rec map[string]any) (string, string) {
	tf, ok := rec["timeframe"].(map[string]any)
	if !ok {
		return "", ""
	}
	s := catalog.FormatTime(catalog.Str(tf, "start"))
	e := catalog.FormatTime(catalog.Str(tf, "end"))
	return s, e
}

func resampleSeries(vals []float64, target int) []float64 {
	if len(vals) == 0 || target <= 0 {
		return nil
	}
	if target == 1 {
		return []float64{vals[len(vals)-1]}
	}
	if len(vals) <= target {
		return vals
	}
	out := make([]float64, target)
	step := float64(len(vals)-1) / float64(target-1)
	for i := range target {
		idx := int(math.Round(float64(i) * step))
		if idx >= len(vals) {
			idx = len(vals) - 1
		}
		out[i] = vals[idx]
	}
	return out
}

func seriesLastAvg(vals []float64) (lastV, avgV float64) {
	var sum float64
	var count int
	for _, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		lastV = v
		sum += v
		count++
	}
	if count > 0 {
		avgV = sum / float64(count)
	}
	return lastV, avgV
}

// --- categoricalBarChart / pieChart / donutChart -----------------------------

func renderCategoricalTile(st *tileRenderState, width, maxLines int, zoomed, showPct bool) []string {
	vs := st.entry.Tile.VisualizationSettings
	catCol, valCol := pickCategoryValueCols(st.records)
	if valCol == "" {
		return renderTableTile(st, width, maxLines, zoomed)
	}
	uo := findUnitOverride(vs.UnitsOverrides, valCol)

	type item struct {
		label string
		val   float64
	}
	var items []item
	var maxV, total float64
	for _, rec := range st.records {
		v, ok := dashToFloat(rec[valCol])
		if !ok || math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		lbl := "—"
		if catCol != "" {
			if s := catalog.SafeText(catalog.FormatValue(rec[catCol])); s != "" {
				lbl = s
			}
		}
		items = append(items, item{label: lbl, val: v})
		if v > maxV {
			maxV = v
		}
		if v > 0 {
			total += v
		}
	}
	if len(items) == 0 {
		return []string{theme.Dim.Render("∅ no numeric values")}
	}
	if maxV <= 0 {
		maxV = 1
	}

	limit := maxLines
	if !zoomed && limit > 8 {
		limit = 8
	}
	omitted := 0
	if len(items) > limit {
		if limit > 1 {
			omitted = len(items) - (limit - 1)
			items = items[:limit-1]
		} else {
			omitted = len(items) - limit
			items = items[:limit]
		}
	}

	labelW := width / 3
	if labelW < 10 {
		labelW = 10
	}
	if labelW > 24 {
		labelW = 24
	}
	valW := 10
	if showPct {
		valW = 16
	}
	barW := width - labelW - valW - 4
	if barW < 6 {
		barW = 6
	}
	if barW > 36 {
		barW = 36
	}

	var out []string
	for _, it := range items {
		lbl := ansi.Truncate(it.label, labelW, "…")
		lblPad := lbl + strings.Repeat(" ", max(0, labelW-ansi.StringWidth(lbl)))
		bar := output.RenderGradientBar(math.Max(0, it.val), maxV, barW)
		numStr := catalog.FormatDashboardNumber(it.val, uo)
		if showPct && total > 0 {
			numStr = fmt.Sprintf("%s (%.0f%%)", numStr, (it.val/total)*100)
		}
		if cls, ok := evalFieldThreshold(catCol, it.label, vs.Thresholds); ok {
			lblPad = dashboardClass(cls, lblPad)
		}
		out = append(out, fmt.Sprintf(" %s %s %s", lblPad, bar, theme.Number.Render(numStr)))
	}
	if omitted > 0 {
		out = append(out, theme.Dim.Render(fmt.Sprintf(" … +%d more categories", omitted)))
	}
	return out
}

func pickCategoryValueCols(records []map[string]any) (catCol, valCol string) {
	if len(records) == 0 {
		return "", ""
	}
	rec := records[0]
	for _, k := range sortedKeys(rec) {
		if k == "timeframe" || k == "interval" {
			continue
		}
		if _, isNum := dashToFloat(rec[k]); isNum {
			if valCol == "" {
				valCol = k
			}
		} else if _, isArr := rec[k].([]any); !isArr {
			if _, isMap := rec[k].(map[string]any); !isMap && catCol == "" {
				catCol = k
			}
		}
	}
	return catCol, valCol
}

// --- table / raw / recordList ------------------------------------------------

func renderTableTile(st *tileRenderState, width, maxLines int, zoomed bool) []string {
	vs := st.entry.Tile.VisualizationSettings
	records := sortTableRecords(st.records, vs.Table)
	cols := tableColumnsForTile(records, vs)
	if len(cols) == 0 {
		return []string{theme.Dim.Render("∅ empty record")}
	}
	mdCols := markdownColumns(vs)

	// Cap visible columns in compact card view so each column stays readable.
	maxCols := len(cols)
	if !zoomed {
		capCols := max(1, width/14)
		if maxCols > capCols {
			maxCols = capCols
		}
	}
	cols = cols[:maxCols]
	for len(cols) > 1 && width < 2+len(cols)*6+(len(cols)-1)*2 {
		cols = cols[:len(cols)-1]
	}

	// Compute column widths proportional to content, fitting into width.
	colW := make([]int, len(cols))
	for i, c := range cols {
		colW[i] = ansi.StringWidth(c)
	}
	sampleRows := min(len(records), 20)
	for r := range sampleRows {
		for i, c := range cols {
			cell := formatTableCell(records[r][c], c, vs, mdCols[c])
			if w := ansi.StringWidth(cell); w > colW[i] {
				colW[i] = w
			}
		}
	}
	sepW := (len(cols) - 1) * 2
	avail := width - 2 - sepW
	if avail < len(cols)*4 {
		avail = len(cols) * 4
	}

	// Header line.
	for i, c := range cols {
		if vs.Table != nil && vs.Table.ColumnWidths[c] > 0 {
			colW[i] = vs.Table.ColumnWidths[c]
		}
	}
	fitColumnWidths(colW, avail)
	hdrParts := make([]string, len(cols))
	for i, c := range cols {
		h := ansi.Truncate(strings.ToUpper(catalog.SafeText(c)), colW[i], "…")
		hdrParts[i] = theme.TableHeader.Render(padRight(h, colW[i]))
	}
	out := []string{" " + strings.Join(hdrParts, "  ")}

	rowCap := maxLines - 1
	if zoomed {
		rowCap = len(records)
	}
	omitted := 0
	rows := records
	if len(rows) > rowCap {
		if rowCap > 1 {
			omitted = len(rows) - (rowCap - 1)
			rows = rows[:rowCap-1]
		} else {
			omitted = len(rows) - rowCap
			rows = rows[:rowCap]
		}
	}

	for _, rec := range rows {
		parts := make([]string, len(cols))
		for i, c := range cols {
			rawVal := rec[c]
			cell := formatTableCell(rawVal, c, vs, mdCols[c])
			trunc := padRight(ansi.Truncate(cell, colW[i], "…"), colW[i])
			if cls, ok := evalFieldThreshold(c, rawVal, vs.Thresholds); ok {
				trunc = dashboardClass(cls, trunc)
			} else if cls, ok := evalDashboardColoring(vs.Coloring, c, rawVal); ok {
				trunc = dashboardClass(cls, trunc)
			} else if cls := catalog.SeverityFieldClass(c, cell); cls != "" {
				trunc = dashboardClass(cls, trunc)
			}
			parts[i] = trunc
		}
		out = append(out, " "+strings.Join(parts, "  "))
	}
	if omitted > 0 {
		out = append(out, theme.Dim.Render(fmt.Sprintf(" … +%d more rows (enter to zoom)", omitted)))
	}
	return out
}

func tableColumnsForTile(records []map[string]any, vs catalog.DashboardVizSettings) []string {
	hidden := map[string]bool{}
	if vs.Table != nil {
		for _, h := range vs.Table.HiddenColumns {
			if len(h) > 0 {
				hidden[strings.Join(h, ".")] = true
			}
		}
	}
	present := map[string]bool{}
	for _, rec := range records {
		for k := range rec {
			if !hidden[k] {
				present[k] = true
			}
		}
	}

	var cols []string
	seen := map[string]bool{}
	if vs.Table != nil && len(vs.Table.ColumnOrder) > 0 {
		for _, c := range catalog.ParseTableColumnOrder(vs.Table.ColumnOrder) {
			if present[c] && !seen[c] {
				cols = append(cols, c)
				seen[c] = true
			}
		}
	}
	var rest []string
	for k := range present {
		if !seen[k] {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	return append(cols, rest...)
}

func markdownColumns(vs catalog.DashboardVizSettings) map[string]bool {
	out := map[string]bool{}
	if vs.Table == nil {
		return out
	}
	for _, ov := range vs.Table.ColumnTypeOverrides {
		if strings.EqualFold(ov.Value, "markdown") {
			for _, f := range ov.Fields {
				out[f] = true
			}
		}
	}
	return out
}

func formatTableCell(val any, col string, vs catalog.DashboardVizSettings, isMD bool) string {
	if val == nil {
		return "—"
	}
	if vs.Table != nil && vs.Table.EnableSparklines {
		if values := dashFloatSeries(val); len(values) > 1 {
			return output.RenderColoredSparkline(values, min(12, max(4, len(values))))
		}
	}
	if uo := findUnitOverride(vs.UnitsOverrides, col); uo != nil {
		if f, ok := dashToFloat(val); ok {
			return catalog.FormatDashboardNumber(f, uo)
		}
	}
	if s, ok := val.(string); ok {
		if isTimestamp(s) {
			return catalog.FormatTime(s)
		}
		if isMD {
			s = mdLinkRe.ReplaceAllString(s, "$1")
		}
		return catalog.SafeText(strings.ReplaceAll(s, "\n", " "))
	}
	return catalog.SafeText(catalog.FormatValue(val))
}

func sortTableRecords(records []map[string]any, cfg *catalog.DashboardTableCfg) []map[string]any {
	out := append([]map[string]any(nil), records...)
	if cfg == nil || cfg.SortBy.Field == "" {
		return out
	}
	field := cfg.SortBy.Field
	desc := strings.EqualFold(cfg.SortBy.Direction, "desc") || strings.EqualFold(cfg.SortBy.Direction, "descending")
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i][field], out[j][field]
		if av, ok := dashToFloat(a); ok {
			if bv, ok := dashToFloat(b); ok {
				if desc {
					return av > bv
				}
				return av < bv
			}
		}
		as, bs := strings.ToLower(catalog.FormatValue(a)), strings.ToLower(catalog.FormatValue(b))
		if desc {
			return as > bs
		}
		return as < bs
	})
	return out
}

func fitColumnWidths(colW []int, avail int) {
	sum := 0
	for i, w := range colW {
		if w < 4 {
			colW[i] = 4
		}
		if w > 40 {
			colW[i] = 40
		}
		sum += colW[i]
	}
	for sum > avail {
		maxIdx := 0
		for i := 1; i < len(colW); i++ {
			if colW[i] > colW[maxIdx] {
				maxIdx = i
			}
		}
		if colW[maxIdx] <= 4 {
			break
		}
		colW[maxIdx]--
		sum--
	}
}

func padRight(s string, w int) string {
	sw := ansi.StringWidth(s)
	if sw >= w {
		return s
	}
	return s + strings.Repeat(" ", w-sw)
}

// --- shared helpers ----------------------------------------------------------

func findUnitOverride(overrides []catalog.DashboardUnitOverride, field string) *catalog.DashboardUnitOverride {
	for i := range overrides {
		if overrides[i].Identifier == field {
			return &overrides[i]
		}
	}
	return nil
}

func evalFieldThreshold(field string, val any, thresholds []catalog.DashboardThreshold) (string, bool) {
	for _, th := range thresholds {
		if !th.Enabled() {
			continue
		}
		if th.Field != "" && !strings.EqualFold(th.Field, field) {
			continue
		}
		if cls, ok := catalog.EvalThreshold(val, th.Rules); ok {
			return cls, true
		}
	}
	return "", false
}

func dashboardClass(class, text string) string {
	switch class {
	case "crit", "err", "error":
		class = "error"
	case "info", "accent":
		class = "spark"
	}
	return theme.Class(class, text)
}

func evalDashboardColoring(coloring *catalog.DashboardColoring, field string, val any) (string, bool) {
	if coloring == nil {
		return "", false
	}
	for _, rule := range coloring.ColorRules {
		if rule.Field != "" && !strings.EqualFold(rule.Field, field) {
			continue
		}
		if !dashboardColorRuleMatches(val, rule.Comparator, rule.Value) {
			continue
		}
		color := rule.Color
		if len(rule.CustomColor) > 0 {
			if value, ok := rule.CustomColor["Default"]; ok {
				color = fmt.Sprint(value)
			} else {
				for _, value := range rule.CustomColor {
					color = fmt.Sprint(value)
					break
				}
			}
		}
		return dashboardColorClass(strings.ToLower(color)), true
	}
	return "", false
}

func dashboardColorClass(color string) string {
	switch {
	case strings.Contains(color, "red"):
		return "crit"
	case strings.Contains(color, "orange"), strings.Contains(color, "yellow"):
		return "warn"
	case strings.Contains(color, "green"):
		return "ok"
	case strings.Contains(color, "blue"):
		return "info"
	}
	if match := dashboardHexColorRe.FindStringSubmatch(color); len(match) > 1 {
		rgb, err := strconv.ParseInt(match[1], 16, 32)
		if err == nil {
			r, g, b := int(rgb>>16), int((rgb>>8)&0xff), int(rgb&0xff)
			switch {
			case r > g*3/2 && r > b*3/2:
				return "crit"
			case g > r*3/2 && g > b*3/2:
				return "ok"
			case r > 190 && g > 130 && b < 100:
				return "warn"
			case b > r && b > g:
				return "info"
			default:
				return "accent"
			}
		}
	}
	return "info"
}

func dashboardColorRuleMatches(value any, comparator string, target any) bool {
	if a, ok := dashToFloat(value); ok {
		if b, ok := dashToFloat(target); ok {
			switch strings.TrimSpace(comparator) {
			case ">", "gt":
				return a > b
			case "≥", ">=", "gte":
				return a >= b
			case "<", "lt":
				return a < b
			case "≤", "<=", "lte":
				return a <= b
			case "=", "==", "eq":
				return a == b
			case "≠", "!=", "neq":
				return a != b
			}
		}
	}
	if comparator == "" {
		return target == nil
	}
	a, b := catalog.FormatValue(value), catalog.FormatValue(target)
	switch strings.TrimSpace(comparator) {
	case "=", "==", "eq":
		return a == b
	case "≠", "!=", "neq":
		return a != b
	default:
		return false
	}
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func firstScalarField(rec map[string]any) string {
	// Prefer numeric fields first for singleValue tiles.
	if f := firstNumericField(rec); f != "" {
		return f
	}
	for _, k := range sortedKeys(rec) {
		if k == "timeframe" || k == "interval" {
			continue
		}
		if _, isArr := rec[k].([]any); isArr {
			continue
		}
		if _, isMap := rec[k].(map[string]any); isMap {
			continue
		}
		return k
	}
	return ""
}

func firstNumericField(rec map[string]any) string {
	for _, k := range sortedKeys(rec) {
		if k == "timeframe" || k == "interval" {
			continue
		}
		if _, ok := dashToFloat(rec[k]); ok {
			return k
		}
	}
	return ""
}

func numericArrayFields(rec map[string]any) []string {
	var fields []string
	for _, k := range sortedKeys(rec) {
		if len(dashFloatSeries(rec[k])) > 0 {
			fields = append(fields, k)
		}
	}
	return fields
}

func firstNumericArray(rec map[string]any) []float64 {
	for _, k := range sortedKeys(rec) {
		if arr := dashFloatSeries(rec[k]); len(arr) > 0 {
			return arr
		}
	}
	return nil
}

func dashFloatSeries(v any) []float64 {
	arr, ok := v.([]any)
	if !ok || len(arr) == 0 {
		return nil
	}
	out := make([]float64, 0, len(arr))
	valid := 0
	for _, elem := range arr {
		if elem == nil {
			out = append(out, math.NaN())
			continue
		}
		f, ok := dashToFloat(elem)
		if !ok {
			return nil // non-numeric array (e.g. string tags)
		}
		out = append(out, f)
		valid++
	}
	if valid == 0 {
		return nil
	}
	return out
}

func dashToFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func clampLines(lines []string, maxLines int) []string {
	if len(lines) <= maxLines {
		return lines
	}
	return lines[:maxLines]
}

func clampLinesWithMore(lines []string, maxLines int) []string {
	if len(lines) <= maxLines {
		return lines
	}
	if maxLines <= 1 {
		return lines[:1]
	}
	out := append([]string(nil), lines[:maxLines-1]...)
	out = append(out, theme.Dim.Render(fmt.Sprintf("… +%d more lines (enter to zoom)", len(lines)-maxLines+1)))
	return out
}
