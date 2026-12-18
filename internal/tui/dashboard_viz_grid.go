package tui

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/dynatrace-oss/dtui/internal/tui/catalog"
	"github.com/dynatrace-oss/dtui/internal/tui/theme"
)

func renderHistogramTile(st *tileRenderState, width, maxLines int, zoomed bool) []string {
	if len(st.records) == 0 {
		return []string{theme.Dim.Render("∅ no buckets")}
	}
	rangeField, valueField := "", ""
	vs := st.entry.Tile.VisualizationSettings
	if vs.Histogram != nil && len(vs.Histogram.DataMappings) > 0 {
		rangeField = vs.Histogram.DataMappings[0].RangeAxis
		valueField = vs.Histogram.DataMappings[0].ValueAxis
	}
	if valueField == "" {
		_, valueField = pickCategoryValueCols(st.records)
	}
	if rangeField == "" {
		for _, key := range sortedKeys(st.records[0]) {
			if _, ok := st.records[0][key].(map[string]any); ok {
				rangeField = key
				break
			}
		}
	}
	type bucket struct {
		label string
		value float64
	}
	var buckets []bucket
	maxValue := 0.0
	for _, rec := range st.records {
		value, ok := catalog.FloatValue(rec[valueField])
		if !ok {
			continue
		}
		label := catalog.SafeText(catalog.FormatValue(rec[rangeField]))
		if bounds, ok := rec[rangeField].(map[string]any); ok {
			label = dashboardRangeLabel(bounds)
		}
		buckets = append(buckets, bucket{label: label, value: value})
		maxValue = math.Max(maxValue, value)
	}
	if len(buckets) == 0 {
		return renderTableTile(st, width, maxLines, zoomed)
	}
	limit := min(len(buckets), max(1, width/4))
	if len(buckets) > limit {
		buckets = buckets[:limit]
	}
	chartH := dashboardChartCanvasHeight(maxLines-2, zoomed)
	if maxValue == 0 {
		maxValue = 1
	}
	barCellW := max(1, min(3, (width-len(buckets))/len(buckets)))
	labelCellW := max(1, min(8, (width-1)/len(buckets)))
	rangeUnit := ""
	compactRanges, commonRangeUnit := false, true
	for _, item := range buckets {
		unit := dashboardRangeUnit(item.label)
		if unit == "" || (rangeUnit != "" && unit != rangeUnit) {
			commonRangeUnit = false
			break
		}
		rangeUnit = unit
		if ansi.StringWidth(item.label) > labelCellW {
			compactRanges = true
		}
	}
	if !commonRangeUnit || rangeUnit == "" {
		compactRanges = false
	}
	var out []string
	for rowIndex := range chartH {
		row := chartH - rowIndex
		var line strings.Builder
		line.WriteByte(' ')
		for i, item := range buckets {
			height := int(math.Round(item.value / maxValue * float64(chartH)))
			if item.value > 0 {
				height = max(1, height)
			}
			glyph := " "
			if height >= row {
				glyph = "█"
			}
			line.WriteString(theme.SeriesAt(0).Render(strings.Repeat(glyph, barCellW)))
			if i < len(buckets)-1 {
				line.WriteByte(' ')
			}
		}
		out = append(out, line.String())
	}
	var labels []string
	for _, item := range buckets {
		label := item.label
		if compactRanges {
			label = strings.ReplaceAll(strings.TrimSuffix(label, rangeUnit), "–", "-")
		}
		labels = append(labels, padRight(ansi.Truncate(label, labelCellW, "…"), labelCellW))
	}
	separator := " "
	if 1+len(labels)*(labelCellW+1) > width {
		separator = ""
	}
	out = append(out, " "+strings.Join(labels, separator))
	axisLabel := valueField
	if compactRanges {
		axisLabel += " · " + rangeUnit + " bins"
	}
	out = append(out, " "+theme.Dim.Render(axisLabel))
	return clampLines(out, maxLines)
}

func dashboardRangeLabel(bounds map[string]any) string {
	start := catalog.SafeText(catalog.FormatValue(bounds["start"]))
	end := catalog.SafeText(catalog.FormatValue(bounds["end"]))
	if start == "" {
		start = "?"
	}
	if end == "" {
		end = "?"
	}
	if a, ok := catalog.FloatValue(bounds["start"]); ok {
		if b, ok := catalog.FloatValue(bounds["end"]); ok && (math.Abs(a) >= 1e6 || math.Abs(b) >= 1e6) {
			start, end = dashboardDurationRangeBound(bounds["start"], a), dashboardDurationRangeBound(bounds["end"], b)
		}
	}
	return dashboardCompactRange(start, end)
}

func dashboardCompactRange(start, end string) string {
	for _, unit := range []string{"µs", "ms", "ns", "s"} {
		if strings.HasSuffix(end, unit) && (start == "0" || strings.HasSuffix(start, unit)) {
			return strings.TrimSuffix(start, unit) + "–" + strings.TrimSuffix(end, unit) + unit
		}
	}
	return start + "–" + end
}

func dashboardRangeUnit(label string) string {
	for _, unit := range []string{"µs", "ms", "ns", "s"} {
		if !strings.HasSuffix(label, unit) {
			continue
		}
		prefix := strings.TrimSuffix(label, unit)
		if strings.Contains(prefix, "µs") || strings.Contains(prefix, "ms") ||
			strings.Contains(prefix, "ns") || (unit == "s" && strings.Contains(prefix, "m")) {
			return ""
		}
		return unit
	}
	return ""
}

func dashboardDurationRangeBound(value any, numeric float64) string {
	if numeric == 0 {
		return "0"
	}
	formatted := catalog.FormatNs(value)
	formatted = strings.ReplaceAll(formatted, ".0ms", "ms")
	formatted = strings.ReplaceAll(formatted, ".00s", "s")
	return formatted
}

func renderHeatmapTile(st *tileRenderState, width, maxLines int, zoomed bool) []string {
	if hasTimeseriesShape(st.records) {
		return renderTimeseriesHeatmap(st, width, maxLines, zoomed)
	}
	if len(st.records) == 0 {
		return []string{theme.Dim.Render("∅ no heatmap cells")}
	}
	vs := st.entry.Tile.VisualizationSettings
	xField, yField, valField := "", "", ""
	if vs.DataMapping != nil {
		xField, yField, valField = vs.DataMapping.X, vs.DataMapping.Y, vs.DataMapping.BucketValue
		if valField == "" {
			valField = vs.DataMapping.Value
		}
	}
	if xField == "" || yField == "" || valField == "" {
		xField, valField = pickCategoryValueCols(st.records)
		for _, key := range sortedKeys(st.records[0]) {
			if key != xField && key != valField {
				if _, ok := catalog.FloatValue(st.records[0][key]); !ok {
					yField = key
					break
				}
			}
		}
	}
	xs, ys := []string{}, []string{}
	xSeen, ySeen := map[string]bool{}, map[string]bool{}
	values := map[string]float64{}
	minValue, maxValue := math.Inf(1), math.Inf(-1)
	for _, rec := range st.records {
		x, y := catalog.SafeText(catalog.FormatValue(rec[xField])), catalog.SafeText(catalog.FormatValue(rec[yField]))
		value, ok := catalog.FloatValue(rec[valField])
		if !ok || x == "" || y == "" {
			continue
		}
		if !xSeen[x] {
			xs = append(xs, x)
			xSeen[x] = true
		}
		if !ySeen[y] {
			ys = append(ys, y)
			ySeen[y] = true
		}
		values[y+"\x00"+x] = value
		minValue = math.Min(minValue, value)
		maxValue = math.Max(maxValue, value)
	}
	if len(xs) == 0 || len(ys) == 0 {
		return renderTableTile(st, width, maxLines, zoomed)
	}
	labelW := min(12, max(4, width/4))
	xLabels := dashboardHeatmapLabels(xs)
	maxColumns := max(1, (width-labelW-1)/2)
	if len(xs) > maxColumns {
		xs, xLabels = dashboardSampleHeatmapColumns(xs, xLabels, maxColumns)
	}
	cellW := max(1, min(8, (width-labelW-1)/len(xs)-1))
	rowLimit := maxLines - 1
	if zoomed {
		rowLimit = min(rowLimit, dashboardZoomChartMaxRows)
	}
	if len(ys) > rowLimit {
		ys = ys[:max(1, rowLimit)]
	}
	shades := []string{" ", "░", "▒", "▓", "█"}
	var out []string
	out = append(out, " "+strings.Repeat(" ", labelW)+" "+dashboardHeatmapLabelRow(xLabels, cellW))
	for _, y := range ys {
		line := " " + padRight(ansi.Truncate(y, labelW, "…"), labelW) + " "
		for _, x := range xs {
			value, ok := values[y+"\x00"+x]
			shade := shades[0]
			if ok {
				ratio := 0.5
				if maxValue > minValue {
					ratio = (value - minValue) / (maxValue - minValue)
				}
				idx := min(len(shades)-1, int(math.Round(ratio*float64(len(shades)-1))))
				if value > 0 {
					idx = max(1, idx)
				}
				shade = shades[idx]
			}
			line += theme.Class("ok", padRight(shade, cellW))
		}
		out = append(out, line)
	}
	return clampLines(out, maxLines)
}

func dashboardHeatmapLabelRow(labels []string, cellW int) string {
	if len(labels) == 0 || cellW <= 0 {
		return ""
	}
	longest := 1
	for _, label := range labels {
		longest = max(longest, ansi.StringWidth(label))
	}
	labelEvery := max(1, (longest+cellW-1)/cellW)
	var line strings.Builder
	for index := 0; index < len(labels); {
		label := ""
		span := 1
		if index%labelEvery == 0 {
			label = labels[index]
			span = max(1, (ansi.StringWidth(label)+cellW-1)/cellW)
		}
		if index+span > len(labels) {
			span = len(labels) - index
			label = ""
		}
		line.WriteString(label)
		line.WriteString(strings.Repeat(" ", max(0, span*cellW-ansi.StringWidth(label))))
		index += span
	}
	return line.String()
}

func renderTimeseriesHeatmap(st *tileRenderState, width, maxLines int, zoomed bool) []string {
	series := extractTimeseries(st.records, st.entry.Tile.VisualizationSettings)
	if len(series) == 0 {
		return []string{theme.Dim.Render("∅ no timeseries values")}
	}
	if maxLines < 1 {
		return nil
	}
	nameW := max(5, min(12, width/4))
	cols := max(1, width-nameW-2)
	startLabel, endLabel := "", ""
	if len(st.records) > 0 {
		startLabel, endLabel = extractTimeframeLabels(st.records[0])
	}
	rows := maxLines
	if startLabel != "" {
		rows--
	}
	if zoomed {
		rows = min(rows, dashboardZoomChartMaxRows)
	}
	if len(series) > rows {
		series = series[:rows]
	}
	minValue, maxValue := math.Inf(1), math.Inf(-1)
	for _, s := range series {
		for _, value := range s.values {
			if !math.IsNaN(value) {
				minValue = math.Min(minValue, value)
				maxValue = math.Max(maxValue, value)
			}
		}
	}
	shades := []string{" ", "░", "▒", "▓", "█"}
	var out []string
	if startLabel != "" {
		out = append(out, theme.Dim.Render(strings.Repeat(" ", nameW+2)+dashboardTimeAxisLabels(startLabel, endLabel, cols)))
	}
	for _, s := range series {
		line := " " + padRight(ansi.Truncate(s.name, nameW, "…"), nameW) + " "
		values := resampleSeries(s.values, cols)
		for _, value := range values {
			if math.IsNaN(value) {
				line += " "
				continue
			}
			ratio := 0.5
			if maxValue > minValue {
				ratio = (value - minValue) / (maxValue - minValue)
			}
			idx := min(len(shades)-1, int(math.Round(ratio*float64(len(shades)-1))))
			if value > 0 {
				idx = max(1, idx)
			}
			line += theme.Class("ok", shades[idx])
		}
		out = append(out, line)
	}
	return clampLines(out, maxLines)
}

func dashboardHeatmapLabels(labels []string) []string {
	times := make([]time.Time, len(labels))
	var minTime, maxTime time.Time
	validCount := 0
	for i, label := range labels {
		parsed, err := time.Parse(time.RFC3339Nano, label)
		if err != nil {
			continue
		}
		times[i] = parsed
		if validCount == 0 || parsed.Before(minTime) {
			minTime = parsed
		}
		if validCount == 0 || parsed.After(maxTime) {
			maxTime = parsed
		}
		validCount++
	}
	if validCount == 0 {
		return labels
	}
	multiDay := maxTime.Sub(minTime) > 24*time.Hour
	formatted := make([]string, len(labels))
	for i, label := range labels {
		switch {
		case times[i].IsZero():
			formatted[i] = label
		case multiDay:
			formatted[i] = times[i].Local().Format("Jan 02 15h")
		default:
			formatted[i] = times[i].Local().Format("15:04")
		}
	}
	return formatted
}

func dashboardSampleHeatmapColumns(keys, labels []string, target int) ([]string, []string) {
	if target <= 0 || len(keys) <= target {
		return keys, labels
	}
	if target == 1 {
		return []string{keys[len(keys)-1]}, []string{labels[len(labels)-1]}
	}
	sampledKeys, sampledLabels := make([]string, target), make([]string, target)
	step := float64(len(keys)-1) / float64(target-1)
	for i := range target {
		index := int(math.Round(float64(i) * step))
		sampledKeys[i], sampledLabels[i] = keys[index], labels[index]
	}
	return sampledKeys, sampledLabels
}

func renderScatterplotTile(st *tileRenderState, width, maxLines int, zoomed bool) []string {
	if len(st.records) == 0 {
		return []string{theme.Dim.Render("∅ no points")}
	}
	if maxLines < 1 {
		return nil
	}
	vs := st.entry.Tile.VisualizationSettings
	xField, yField := "", ""
	if vs.DataMapping != nil {
		xField, yField = vs.DataMapping.X, vs.DataMapping.Y
	}
	if xField == "" || yField == "" {
		var fields []string
		for _, key := range sortedKeys(st.records[0]) {
			if _, ok := catalog.FloatValue(st.records[0][key]); ok {
				fields = append(fields, key)
			}
		}
		if len(fields) >= 2 {
			xField, yField = fields[0], fields[1]
		}
	}
	if xField == "" || yField == "" {
		return renderTableTile(st, width, maxLines, zoomed)
	}
	type point struct{ x, y float64 }
	var points []point
	minX, maxX, minY, maxY := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for _, rec := range st.records {
		x, xok := catalog.FloatValue(rec[xField])
		y, yok := catalog.FloatValue(rec[yField])
		if !xok || !yok || math.IsNaN(x) || math.IsNaN(y) {
			continue
		}
		points = append(points, point{x: x, y: y})
		minX, maxX = math.Min(minX, x), math.Max(maxX, x)
		minY, maxY = math.Min(minY, y), math.Max(maxY, y)
	}
	if len(points) == 0 {
		return []string{theme.Dim.Render("∅ no numeric points")}
	}
	if vs.Axes != nil {
		minY = dashboardAxisMin(vs.Axes.YAxis, minY)
		maxY = dashboardAxisMax(vs.Axes.YAxis, maxY)
		minX = dashboardAxisMin(vs.Axes.XAxis, minX)
		maxX = dashboardAxisMax(vs.Axes.XAxis, maxX)
	}
	if maxX == minX {
		maxX = minX + 1
	}
	if maxY == minY {
		maxY = minY + 1
	}
	xLabel, yLabel := xField, yField
	if vs.Axes != nil {
		if vs.Axes.XAxis != nil && vs.Axes.XAxis.Label != "" {
			xLabel = vs.Axes.XAxis.Label
		}
		if vs.Axes.YAxis != nil && vs.Axes.YAxis.Label != "" {
			yLabel = vs.Axes.YAxis.Label
		}
	}
	yAxisLabels := []string{
		catalog.FormatDashboardAxisNumber(maxY, nil),
		catalog.FormatDashboardAxisNumber((maxY+minY)/2, nil),
		catalog.FormatDashboardAxisNumber(minY, nil),
	}
	yAxisW := max(3, max(ansi.StringWidth(yAxisLabels[0]),
		max(ansi.StringWidth(yAxisLabels[1]), ansi.StringWidth(yAxisLabels[2]))))
	yAxisW = min(yAxisW, max(1, width-2))
	canvasW := max(1, width-yAxisW-1)
	canvasH := dashboardChartCanvasHeight(maxLines-2, zoomed)
	canvas := make([][]string, canvasH)
	for y := range canvas {
		canvas[y] = make([]string, canvasW)
	}
	for _, point := range points {
		cellX := int(math.Round((point.x - minX) / (maxX - minX) * float64(canvasW-1)))
		cellY := int(math.Round((maxY - point.y) / (maxY - minY) * float64(canvasH-1)))
		if cellX < 0 || cellX >= canvasW || cellY < 0 || cellY >= canvasH {
			continue
		}
		marker := theme.SeriesAt(0).Render("•")
		if class, ok := evalFieldThreshold(yField, point.y, vs.Thresholds); ok {
			marker = dashboardClass(class, "•")
		} else if class, ok := evalDashboardColoring(vs.Coloring, yField, point.y); ok {
			marker = dashboardClass(class, "•")
		}
		canvas[cellY][cellX] = marker
	}
	var out []string
	out = append(out, theme.Dim.Render(ansi.Truncate(" "+catalog.SafeText(yLabel), width, "…")))
	for rowIndex, row := range canvas {
		var line strings.Builder
		label := strings.Repeat(" ", yAxisW)
		tick := "│"
		switch {
		case rowIndex == 0:
			label, tick = yAxisLabels[0], "┤"
		case canvasH >= 3 && rowIndex == canvasH/2:
			label, tick = yAxisLabels[1], "┤"
		case rowIndex == canvasH-1:
			label, tick = yAxisLabels[2], "┤"
		}
		line.WriteString(theme.Dim.Render(fmt.Sprintf("%*s%s", yAxisW, label, tick)))
		for _, marker := range row {
			if marker == "" {
				line.WriteByte(' ')
			} else {
				line.WriteString(marker)
			}
		}
		out = append(out, line.String())
	}
	xAxis := fmt.Sprintf(" %s %s → %s", catalog.SafeText(xLabel),
		catalog.FormatDashboardAxisNumber(minX, nil), catalog.FormatDashboardAxisNumber(maxX, nil))
	out = append(out, theme.Dim.Render(ansi.Truncate(xAxis, width, "…")))
	return clampLines(out, maxLines)
}

func brailleDotBit(x, y int) uint8 {
	bits := [4][2]uint8{{1, 8}, {2, 16}, {4, 32}, {64, 128}}
	return bits[y][x]
}

func dashboardAxisMin(axis *catalog.DashboardAxis, fallback float64) float64 {
	if axis != nil && axis.Min != nil && strings.EqualFold(axis.Min.Mode, "custom") {
		if value, ok := catalog.FloatValue(axis.Min.Value); ok {
			return value
		}
	}
	return fallback
}

func dashboardAxisMax(axis *catalog.DashboardAxis, fallback float64) float64 {
	if axis != nil && axis.Max != nil && strings.EqualFold(axis.Max.Mode, "custom") {
		if value, ok := catalog.FloatValue(axis.Max.Value); ok {
			return value
		}
	}
	return fallback
}

func renderTreemapTile(st *tileRenderState, width, maxLines int, zoomed bool) []string {
	_, valueField := pickCategoryValueCols(st.records)
	nodeField := ""
	if st.entry.Tile.VisualizationSettings.DataMapping != nil {
		nodeField = st.entry.Tile.VisualizationSettings.DataMapping.Nodes
	}
	if nodeField == "" {
		nodeField, _ = pickCategoryValueCols(st.records)
	}
	if valueField == "" || nodeField == "" {
		return renderTableTile(st, width, maxLines, zoomed)
	}
	type item struct {
		name  string
		value float64
	}
	var items []item
	total, maxValue := 0.0, 0.0
	for _, rec := range st.records {
		value, ok := catalog.FloatValue(rec[valueField])
		if !ok || value < 0 {
			continue
		}
		name := catalog.SafeText(catalog.FormatValue(rec[nodeField]))
		items = append(items, item{name: name, value: value})
		total += value
		maxValue = math.Max(maxValue, value)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].value > items[j].value })
	if len(items) == 0 {
		return []string{theme.Dim.Render("∅ no treemap nodes")}
	}
	limit := maxLines
	if len(items) > limit {
		items = items[:limit]
	}
	names := make([]string, len(items))
	for i, item := range items {
		names[i] = item.name
	}
	percentW := min(6, max(1, width/3))
	nameW := min(dashboardLabelWidth(names, width), max(1, width-percentW-4))
	barW := max(1, width-nameW-percentW-3)
	var out []string
	for i, item := range items {
		bar := dashboardScaledCells(item.value, maxValue, barW)
		pct := 0.0
		if total > 0 {
			pct = item.value / total * 100
		}
		percentage := padRight(ansi.Truncate(fmt.Sprintf("%5.1f%%", pct), percentW, "…"), percentW)
		out = append(out, fmt.Sprintf(" %s %s %s",
			padRight(ansi.Truncate(item.name, nameW, "…"), nameW),
			theme.SeriesAt(i).Render(strings.Repeat("█", bar)), percentage))
	}
	return out
}
