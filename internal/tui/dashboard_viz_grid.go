package tui

import (
	"fmt"
	"math"
	"sort"
	"strings"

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
		value, ok := dashToFloat(rec[valueField])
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
	limit := maxLines
	if !zoomed {
		limit = min(limit, 8)
	}
	if len(buckets) > limit {
		buckets = buckets[:limit]
	}
	chartH := max(2, min(6, maxLines-2))
	if !zoomed {
		chartH = min(chartH, 4)
	}
	if maxValue == 0 {
		maxValue = 1
	}
	cellW := max(1, min(4, (width-2)/len(buckets)))
	var out []string
	for row := chartH; row > 0; row-- {
		var line strings.Builder
		line.WriteByte(' ')
		for i, item := range buckets {
			height := int(math.Round(item.value / maxValue * float64(chartH)))
			glyph := " "
			if height >= row {
				glyph = "█"
			}
			line.WriteString(theme.SeriesAt(0).Render(strings.Repeat(glyph, cellW)))
			if i < len(buckets)-1 {
				line.WriteByte(' ')
			}
		}
		out = append(out, line.String())
	}
	var labels []string
	for _, item := range buckets {
		labels = append(labels, ansi.Truncate(item.label, cellW, "…"))
	}
	out = append(out, " "+strings.Join(labels, " "))
	out = append(out, " "+theme.Dim.Render("range "+rangeField+" · "+valueField))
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
	if a, ok := dashToFloat(bounds["start"]); ok {
		if b, ok := dashToFloat(bounds["end"]); ok && (math.Abs(a) > 1e6 || math.Abs(b) > 1e6) {
			start, end = catalog.FormatNs(a), catalog.FormatNs(b)
		}
	}
	return start + "–" + end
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
				if _, ok := dashToFloat(st.records[0][key]); !ok {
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
		value, ok := dashToFloat(rec[valField])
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
	cellW := max(1, min(5, (width-10)/len(xs)))
	labelW := max(4, min(12, width-len(xs)*(cellW+1)-2))
	rowLimit := maxLines - 1
	if len(ys) > rowLimit {
		ys = ys[:max(1, rowLimit)]
	}
	shades := []string{" ", "░", "▒", "▓", "█"}
	var out []string
	xlabels := make([]string, len(xs))
	for i, x := range xs {
		xlabels[i] = padRight(ansi.Truncate(x, cellW, "…"), cellW)
	}
	out = append(out, " "+strings.Repeat(" ", labelW)+" "+strings.Join(xlabels, " "))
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
				shade = shades[idx]
			}
			line += theme.Class("ok", padRight(shade, cellW))
		}
		out = append(out, line)
	}
	return clampLines(out, maxLines)
}

func renderTimeseriesHeatmap(st *tileRenderState, width, maxLines int, zoomed bool) []string {
	series := extractTimeseries(st.records, st.entry.Tile.VisualizationSettings)
	if len(series) == 0 {
		return []string{theme.Dim.Render("∅ no timeseries values")}
	}
	cols := max(1, min(width-12, len(series[0].values)))
	rows := maxLines - 1
	if !zoomed {
		rows = min(rows, 6)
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
	for _, s := range series {
		nameW := max(5, min(12, width-cols-3))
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
			line += theme.Class("ok", shades[idx])
		}
		out = append(out, line)
	}
	return clampLines(out, maxLines)
}

func renderScatterplotTile(st *tileRenderState, width, maxLines int, zoomed bool) []string {
	if len(st.records) == 0 {
		return []string{theme.Dim.Render("∅ no points")}
	}
	vs := st.entry.Tile.VisualizationSettings
	xField, yField := "", ""
	if vs.DataMapping != nil {
		xField, yField = vs.DataMapping.X, vs.DataMapping.Y
	}
	if xField == "" || yField == "" {
		var fields []string
		for _, key := range sortedKeys(st.records[0]) {
			if _, ok := dashToFloat(st.records[0][key]); ok {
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
		x, xok := dashToFloat(rec[xField])
		y, yok := dashToFloat(rec[yField])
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
	canvasW := max(4, width-14)
	canvasH := max(2, min(10, maxLines-2))
	pixelsW, pixelsH := canvasW*2, canvasH*4
	canvas := make([][]uint8, canvasH)
	for y := range canvas {
		canvas[y] = make([]uint8, canvasW)
	}
	for _, point := range points {
		px := int(math.Round((point.x - minX) / (maxX - minX) * float64(pixelsW-1)))
		py := int(math.Round((maxY - point.y) / (maxY - minY) * float64(pixelsH-1)))
		cellX, subX := px/2, px%2
		cellY, subY := py/4, py%4
		if cellX >= 0 && cellX < canvasW && cellY >= 0 && cellY < canvasH {
			canvas[cellY][cellX] |= brailleDotBit(subX, subY)
		}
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
	var out []string
	out = append(out, " "+theme.Dim.Render(fmt.Sprintf("%s %s → %s", yLabel,
		catalog.FormatDashboardNumber(minY, nil), catalog.FormatDashboardNumber(maxY, nil))))
	for _, row := range canvas {
		var line strings.Builder
		line.WriteString(" ")
		for _, bits := range row {
			line.WriteRune(rune(0x2800 + int(bits)))
		}
		out = append(out, theme.Chart.Render(line.String()))
	}
	out = append(out, " "+theme.Dim.Render(fmt.Sprintf("%s %s → %s", xLabel,
		catalog.FormatDashboardNumber(minX, nil), catalog.FormatDashboardNumber(maxX, nil))))
	return clampLines(out, maxLines)
}

func brailleDotBit(x, y int) uint8 {
	bits := [4][2]uint8{{1, 8}, {2, 16}, {4, 32}, {64, 128}}
	return bits[y][x]
}

func dashboardAxisMin(axis *catalog.DashboardAxis, fallback float64) float64 {
	if axis != nil && axis.Min != nil && strings.EqualFold(axis.Min.Mode, "custom") {
		if value, ok := dashToFloat(axis.Min.Value); ok {
			return value
		}
	}
	return fallback
}

func dashboardAxisMax(axis *catalog.DashboardAxis, fallback float64) float64 {
	if axis != nil && axis.Max != nil && strings.EqualFold(axis.Max.Mode, "custom") {
		if value, ok := dashToFloat(axis.Max.Value); ok {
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
		value, ok := dashToFloat(rec[valueField])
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
	if !zoomed {
		limit = min(limit, 8)
	}
	if len(items) > limit {
		items = items[:limit]
	}
	barW := max(4, min(width/2, 30))
	nameW := max(4, width-barW-12)
	var out []string
	for i, item := range items {
		bar := int(math.Round(item.value / maxValue * float64(barW)))
		pct := 0.0
		if total > 0 {
			pct = item.value / total * 100
		}
		out = append(out, fmt.Sprintf(" %-*s %s %4.0f%%", nameW,
			ansi.Truncate(item.name, nameW, "…"), theme.SeriesAt(i).Render(strings.Repeat("█", bar)), pct))
	}
	return out
}
