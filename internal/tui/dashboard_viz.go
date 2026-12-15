package tui

import (
	"fmt"
	"math"
	"math/bits"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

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
	entry            catalog.DashboardTileEntry
	dql              string // resolved DQL after variable substitution
	records          []map[string]any
	loading          bool
	err              error
	notices          int
	mdCache          string
	mdWidth          int
	hasLoaded        bool
	segments         []exec.FilterSegmentRef
	showSegmentBadge bool
	timeframeLabel   string
	timeframeBadge   string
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
	cls, styledValue := evalDashboardColoring(vs.Coloring, field, val)
	if !styledValue {
		cls, styledValue = evalFieldThreshold(field, val, vs.Thresholds)
	}
	if styledValue {
		styled = dashboardValueClass(cls, text, cfg)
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
	if maxLines >= 2 && showSparkline && cfg != nil && cfg.Trend != nil && cfg.Trend.IsVisible && len(arr) > 1 {
		first, last, ok := dashboardSeriesFirstLast(arr)
		if ok {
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
	label := field
	showLabel := true
	if vs.Label != nil {
		if vs.Label.Label != "" {
			label = vs.Label.Label
		}
		if vs.Label.ShowLabel != nil {
			showLabel = *vs.Label.ShowLabel
		}
	}
	valueLine := " " + valLine
	if showLabel && label != "" {
		valueLine += "  " + theme.Dim.Render(catalog.SafeText(label))
	}
	out := []string{valueLine}
	if gauge {
		out = append(out, " "+theme.Dim.Render("◜"+strings.Repeat("─", max(1, barW-2))+"◝"))
	}
	out = append(out, " "+renderDashboardGradientBar(val-minVal, maxVal-minVal, barW))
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
	if viz == "areaChart" {
		minV = 0
		maxV = dashboardStackedAreaMax(series)
		if maxV <= 0 {
			maxV = 1
		}
	} else if maxV == minV {
		maxV = minV + 1
	}

	// Plot primary series on braille canvas (and overlay up to 3 series).
	var canvas []string
	if viz == "areaChart" {
		canvas = renderDashboardStackedAreaGraph(series, chartW, chartH)
	} else {
		canvas = renderDashboardSeriesGraph(series, chartW, chartH, minV, maxV, false)
	}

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
		mapping := vs.ChartSettings.FieldMapping
		wanted = append(wanted, mapping.LeftAxisValues...)
		wanted = append(wanted, mapping.RightAxisValues...)
		wanted = append(wanted, mapping.Lower, mapping.Upper, mapping.LowerField, mapping.UpperField)
	}
	if vs.ChartSettings != nil && vs.ChartSettings.BandChartSettings != nil {
		wanted = append(wanted, vs.ChartSettings.BandChartSettings.Lower, vs.ChartSettings.BandChartSettings.Upper)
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

func dashboardStackedAreaMax(series []dashSeries) float64 {
	count := 0
	for _, item := range series {
		count = max(count, len(item.values))
	}
	maxValue := 0.0
	for i := range count {
		total := 0.0
		for _, item := range series {
			if i < len(item.values) && !math.IsNaN(item.values[i]) && !math.IsInf(item.values[i], 0) {
				total += math.Max(0, item.values[i])
			}
		}
		maxValue = math.Max(maxValue, total)
	}
	return maxValue
}

func renderDashboardStackedAreaGraph(series []dashSeries, width, height int) []string {
	if width <= 0 || height <= 0 || len(series) == 0 {
		return nil
	}
	pixelW, pixelH := width*2, height*4
	values := make([][]float64, len(series))
	for i, item := range series {
		values[i] = resampleSeries(item.values, pixelW)
	}
	maxValue := dashboardStackedAreaMax(func() []dashSeries {
		stacked := make([]dashSeries, len(values))
		for i := range values {
			stacked[i].values = values[i]
		}
		return stacked
	}())
	if maxValue <= 0 {
		maxValue = 1
	}
	seriesBits := make([][][]uint8, len(series))
	for i := range series {
		seriesBits[i] = make([][]uint8, height)
		for y := range height {
			seriesBits[i][y] = make([]uint8, width)
		}
	}
	for x := 0; x < pixelW; x++ {
		cumulative := 0.0
		for i, item := range values {
			if x >= len(item) || math.IsNaN(item[x]) || math.IsInf(item[x], 0) {
				continue
			}
			value := math.Max(0, item[x])
			if value > 0 {
				top := pixelH - 1 - int(math.Round((cumulative+value)/maxValue*float64(pixelH-1)))
				bottom := pixelH - 1 - int(math.Round(cumulative/maxValue*float64(pixelH-1)))
				for y := top; y <= bottom; y++ {
					cellX, subX := x/2, x%2
					cellY, subY := y/4, y%4
					seriesBits[i][cellY][cellX] |= brailleDotBit(subX, subY)
				}
			}
			cumulative += value
		}
	}
	out := make([]string, height)
	for y := range height {
		var line strings.Builder
		for x := range seriesBits[0][y] {
			var pixel uint8
			owner, ownerPixels := 0, 0
			for i := range seriesBits {
				seriesPixel := seriesBits[i][y][x]
				pixel |= seriesPixel
				if count := bits.OnesCount8(seriesPixel); count > ownerPixels {
					owner, ownerPixels = i, count
				}
			}
			glyph := string(rune(0x2800 + int(pixel)))
			if pixel == 0 {
				line.WriteString(glyph)
			} else {
				line.WriteString(theme.SeriesAt(owner).Render(glyph))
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
	maxBuckets := max(1, (width-1)/(len(series)+1))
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
					int(math.Floor(math.Max(0, values[bucket])/maxValue*float64(chartH))) >= row {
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
	vs := st.entry.Tile.VisualizationSettings
	var lowerField, upperField string
	var averageFields []string
	if vs.ChartSettings != nil {
		if cfg := vs.ChartSettings.BandChartSettings; cfg != nil {
			lowerField, upperField = cfg.Lower, cfg.Upper
		}
		if mapping := vs.ChartSettings.FieldMapping; mapping != nil {
			averageFields = mapping.LeftAxisValues
			if lowerField == "" {
				lowerField = mapping.Lower
				if lowerField == "" {
					lowerField = mapping.LowerField
				}
			}
			if upperField == "" {
				upperField = mapping.Upper
				if upperField == "" {
					upperField = mapping.UpperField
				}
			}
		}
	}
	for i, item := range series {
		field := dashboardSeriesField(item.name)
		if lowerField != "" && strings.EqualFold(field, lowerField) {
			low = i
		}
		if upperField != "" && strings.EqualFold(field, upperField) {
			high = i
		}
		for _, candidate := range averageFields {
			if strings.EqualFold(field, candidate) {
				avg = i
			}
		}
	}
	for i, item := range series {
		field := dashboardSeriesField(item.name)
		if low < 0 && dashboardBandBoundName(field, true) {
			low = i
		}
		if high < 0 && dashboardBandBoundName(field, false) {
			high = i
		}
		if avg < 0 && dashboardAverageSeriesName(field) {
			avg = i
		}
	}
	if avg < 0 {
		for i := range series {
			if i != low && i != high {
				avg = i
				break
			}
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
	yAxisW := min(9, max(1, width-6))
	chartW := max(1, width-yAxisW-2)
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
	unitSeries := low
	if avg >= 0 {
		unitSeries = avg
	}
	topLabel := fmt.Sprintf("%*s", yAxisW, ansi.Truncate(catalog.FormatDashboardNumber(maxValue, series[unitSeries].unit), yAxisW, "…"))
	bottomLabel := fmt.Sprintf("%*s", yAxisW, ansi.Truncate(catalog.FormatDashboardNumber(minValue, series[unitSeries].unit), yAxisW, "…"))
	var out []string
	for row := 0; row < chartH; row++ {
		yValue := maxValue - float64(row)/float64(max(1, chartH-1))*(maxValue-minValue)
		var line strings.Builder
		line.WriteByte(' ')
		axisLabel, tick := strings.Repeat(" ", yAxisW), "│"
		if row == 0 {
			axisLabel, tick = topLabel, "┤"
		} else if row == chartH-1 {
			axisLabel, tick = bottomLabel, "┤"
		}
		line.WriteString(theme.Dim.Render(axisLabel + tick))
		for col := 0; col < chartW; col++ {
			glyph := " "
			if col < len(lows) && col < len(highs) && !math.IsNaN(lows[col]) && !math.IsNaN(highs[col]) {
				lower, upper := math.Min(lows[col], highs[col]), math.Max(lows[col], highs[col])
				if yValue <= upper && yValue >= lower {
					glyph = "▒"
				}
				if col < len(avgs) && !math.IsNaN(avgs[col]) &&
					avgs[col] >= lower && avgs[col] <= upper &&
					row == int(math.Round((maxValue-avgs[col])/math.Max(1e-12, maxValue-minValue)*float64(chartH-1))) {
					glyph = "█"
				}
			}
			switch {
			case glyph == "█" && avg >= 0:
				line.WriteString(theme.SeriesAt(avg).Render(glyph))
			case glyph == "▒":
				line.WriteString(theme.SeriesAt(low).Render(glyph))
			default:
				line.WriteString(glyph)
			}
		}
		out = append(out, line.String())
	}
	legend := series[low].name + " – " + series[high].name
	if avg >= 0 {
		legend += " · " + series[avg].name
	}
	out = append(out, " "+theme.Dim.Render(legend))
	return clampLines(out, maxLines)
}

func dashboardSeriesField(name string) string {
	if separator := strings.LastIndex(name, " · "); separator >= 0 {
		return name[separator+len(" · "):]
	}
	return name
}

func dashboardBandBoundName(name string, lower bool) bool {
	tokens := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return r == '_' || r == '.' || r == '-' || r == ' '
	})
	for _, token := range tokens {
		if lower {
			switch token {
			case "lo", "low", "lower", "min", "minimum":
				return true
			}
		} else {
			switch token {
			case "hi", "high", "upper", "max", "maximum":
				return true
			}
		}
	}
	return false
}

func dashboardAverageSeriesName(name string) bool {
	tokens := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return r == '_' || r == '.' || r == '-' || r == ' '
	})
	for _, token := range tokens {
		switch token {
		case "avg", "average", "mean", "value":
			return true
		}
	}
	return false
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
	return dashboardTimeframeAxisLabels(catalog.Str(tf, "start"), catalog.Str(tf, "end"))
}

func dashboardTimeframeAxisLabels(start, end string) (string, string) {
	startTime, startErr := time.Parse(time.RFC3339Nano, start)
	endTime, endErr := time.Parse(time.RFC3339Nano, end)
	if startErr != nil || endErr != nil {
		return start, end
	}
	startTime, endTime = startTime.Local(), endTime.Local()
	showDate := endTime.Sub(startTime) > 24*time.Hour ||
		startTime.Year() != endTime.Year() || startTime.YearDay() != endTime.YearDay()
	if showDate {
		return startTime.Format("Jan 02 15:04"), endTime.Format("Jan 02 15:04")
	}
	return startTime.Format("15:04"), endTime.Format("15:04")
}

func resampleSeries(vals []float64, target int) []float64 {
	if len(vals) == 0 || target <= 0 {
		return nil
	}
	if target == 1 {
		return []float64{vals[len(vals)-1]}
	}
	if len(vals) == 1 {
		out := make([]float64, target)
		for i := range out {
			out[i] = vals[0]
		}
		return out
	}
	out := make([]float64, target)
	step := float64(len(vals)-1) / float64(target-1)
	for i := range target {
		position := math.Min(float64(i)*step, float64(len(vals)-1))
		lower := int(math.Floor(position))
		upper := min(int(math.Ceil(position)), len(vals)-1)
		if lower == upper {
			out[i] = vals[lower]
			continue
		}
		if math.IsNaN(vals[lower]) || math.IsNaN(vals[upper]) ||
			math.IsInf(vals[lower], 0) || math.IsInf(vals[upper], 0) {
			out[i] = math.NaN()
			continue
		}
		fraction := position - float64(lower)
		out[i] = vals[lower] + (vals[upper]-vals[lower])*fraction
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

func dashboardSeriesFirstLast(vals []float64) (first, last float64, ok bool) {
	for _, value := range vals {
		if !math.IsNaN(value) && !math.IsInf(value, 0) {
			first, ok = value, true
			break
		}
	}
	if !ok {
		return 0, 0, false
	}
	for i := len(vals) - 1; i >= 0; i-- {
		if !math.IsNaN(vals[i]) && !math.IsInf(vals[i], 0) {
			return first, vals[i], true
		}
	}
	return 0, 0, false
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
		bar := renderDashboardGradientBar(it.val, maxV, barW)
		numStr := catalog.FormatDashboardNumber(it.val, uo)
		if showPct && total > 0 {
			numStr = fmt.Sprintf("%s (%.0f%%)", numStr, (it.val/total)*100)
		}
		if cls, ok := evalFieldThreshold(catCol, it.label, vs.Thresholds); ok {
			lblPad = dashboardClass(cls, lblPad)
		}
		out = append(out, fmt.Sprintf(" %s %s %s", lblPad, bar, theme.Number.Render(padRight(ansi.Truncate(numStr, valW, "…"), valW))))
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
	if zoomed {
		fitTableZoomColumnWidths(colW, avail)
	} else {
		fitColumnWidths(colW, avail)
	}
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
	sort.Slice(rest, func(i, j int) bool {
		iNumeric := dashboardTableNumericField(records, rest[i])
		jNumeric := dashboardTableNumericField(records, rest[j])
		if iNumeric != jNumeric {
			return !iNumeric
		}
		return rest[i] < rest[j]
	})
	return append(cols, rest...)
}

func dashboardTableNumericField(records []map[string]any, field string) bool {
	for _, record := range records {
		if _, ok := dashToFloat(record[field]); ok {
			return true
		}
		if values := dashFloatSeries(record[field]); len(values) > 0 {
			return true
		}
	}
	return false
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
	if dashboardDurationField(col) {
		if _, ok := dashToFloat(val); ok {
			return catalog.FormatNs(val)
		}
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

func dashboardDurationField(field string) bool {
	field = strings.ToLower(strings.TrimSpace(field))
	return field == "duration" || strings.HasSuffix(field, ".duration") ||
		strings.HasSuffix(field, "_duration")
}

func dashboardRecordValue(field string, value any) string {
	if dashboardDurationField(field) {
		if _, ok := dashToFloat(value); ok {
			return catalog.SafeText(catalog.FormatNs(value))
		}
	}
	return catalog.SafeText(catalog.FormatValue(value))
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

func fitTableZoomColumnWidths(colW []int, avail int) {
	if len(colW) == 0 {
		return
	}
	if len(colW) == 1 {
		colW[0] = max(4, avail)
		return
	}
	last := len(colW) - 1
	fitColumnWidths(colW[:last], avail-4)
	used := 0
	for _, width := range colW[:last] {
		used += width
	}
	colW[last] = max(4, avail-used)
}

func padRight(s string, w int) string {
	sw := ansi.StringWidth(s)
	if sw >= w {
		return s
	}
	return s + strings.Repeat(" ", w-sw)
}

func dashboardScaledCells(value, maxValue float64, width int) int {
	if width <= 0 || value <= 0 || maxValue <= 0 {
		return 0
	}
	cells := int(math.Round(value / maxValue * float64(width)))
	if cells == 0 {
		cells = 1
	}
	return min(width, cells)
}

func renderDashboardGradientBar(value, maxValue float64, width int) string {
	if width <= 0 {
		return ""
	}
	if maxValue <= 0 {
		maxValue = 1
	}
	return output.RenderGradientBar(float64(dashboardScaledCells(value, maxValue, width)), float64(width), width)
}

func dashboardLabelWidth(labels []string, width int) int {
	longest := 1
	for _, label := range labels {
		longest = max(longest, ansi.StringWidth(label))
	}
	return min(longest, max(1, width*2/5))
}

func dashboardValueWidth(values []string, width int) int {
	longest := 1
	for _, value := range values {
		longest = max(longest, ansi.StringWidth(value))
	}
	return min(longest, max(1, min(10, width/3)))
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

func dashboardValueClass(class, text string, cfg *catalog.DashboardSingleValueCfg) string {
	if cfg == nil || !strings.EqualFold(cfg.ColorThresholdTarget, "background") {
		return dashboardClass(class, text)
	}
	style := theme.Badge.Foreground(theme.Ink)
	switch strings.ToLower(class) {
	case "crit", "err", "error":
		style = style.Background(theme.Red)
	case "warn":
		style = style.Background(theme.Yellow)
	case "ok":
		style = style.Background(theme.Green)
	default:
		style = style.Background(theme.Accent)
	}
	return style.Render(text)
}

func evalDashboardColoring(coloring *catalog.DashboardColoring, field string, val any) (string, bool) {
	if coloring == nil {
		return "", false
	}
	var class string
	matched := false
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
		class = dashboardColorClass(strings.ToLower(color))
		matched = true
	}
	return class, matched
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
	if fields := numericArrayFields(rec); len(fields) > 0 {
		return fields[0]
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

func dashboardCompactTimeframeBadge(spec *catalog.DashboardTileTimeframe, tf catalog.Timeframe) string {
	if spec == nil {
		return ""
	}
	from := strings.TrimSpace(spec.From)
	if from == "" {
		return ""
	}
	if _, err := time.Parse(time.RFC3339, from); err != nil {
		lower := strings.ToLower(from)
		switch {
		case strings.HasPrefix(lower, "now()"):
			from = from[len("now()"):]
		case strings.HasPrefix(lower, "now"):
			from = from[len("now"):]
		}
		if from == "" {
			return "now"
		}
		return from
	}
	duration := tf.Dur.Round(time.Second)
	if duration <= 0 {
		return "custom"
	}
	hours := int64(duration / time.Hour)
	if hours > 0 {
		remainder := duration % time.Hour
		if remainder == 0 {
			return fmt.Sprintf("%dh", hours)
		}
		minutes := int64(math.Round(float64(remainder) / float64(time.Minute)))
		if minutes >= 60 {
			hours++
			minutes = 0
		}
		if minutes > 0 {
			return fmt.Sprintf("%dh%dm", hours, minutes)
		}
		return fmt.Sprintf("%dh", hours)
	}
	minutes := int64(duration / time.Minute)
	if minutes > 0 {
		if duration%time.Minute == 0 {
			return fmt.Sprintf("%dm", minutes)
		}
		seconds := int64(math.Round(float64(duration%time.Minute) / float64(time.Second)))
		if seconds >= 60 {
			minutes++
			seconds = 0
		}
		if seconds > 0 {
			return fmt.Sprintf("%dm%ds", minutes, seconds)
		}
		return fmt.Sprintf("%dm", minutes)
	}
	seconds := int64(math.Ceil(duration.Seconds()))
	if seconds < 1 {
		seconds = 1
	}
	return fmt.Sprintf("%ds", seconds)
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
