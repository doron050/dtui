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

type dashboardCategory struct {
	label  string
	values []float64
}

func renderCategoricalBarTile(st *tileRenderState, width, maxLines int, zoomed bool) []string {
	categories, fields := dashboardCategories(st)
	if len(categories) == 0 || len(fields) == 0 {
		return renderTableTile(st, width, maxLines, zoomed)
	}
	cfg := st.entry.Tile.VisualizationSettings.ChartSettings
	settings := catalog.DashboardCategoricalChartCfg{}
	if cfg != nil && cfg.CategoricalBarChartSettings != nil {
		settings = *cfg.CategoricalBarChartSettings
	}
	if strings.EqualFold(settings.Layout, "vertical") {
		return renderCategoricalColumns(categories, fields, settings, st.entry.Tile.VisualizationSettings, width, maxLines, zoomed)
	}
	return renderCategoricalBars(categories, fields, settings, st.entry.Tile.VisualizationSettings, width, maxLines, zoomed)
}

func dashboardCategories(st *tileRenderState) ([]dashboardCategory, []string) {
	if len(st.records) == 0 {
		return nil, nil
	}
	vs := st.entry.Tile.VisualizationSettings
	var categories, fields []string
	if vs.ChartSettings != nil && vs.ChartSettings.CategoricalBarChartSettings != nil {
		cfg := vs.ChartSettings.CategoricalBarChartSettings
		categories = append(categories, cfg.CategoryAxis...)
		fields = append(fields, cfg.ValueAxis...)
	}
	first := st.records[0]
	if len(categories) == 0 && vs.DataMapping != nil {
		categories = append(categories, vs.DataMapping.DisplayedFields...)
	}
	if len(categories) == 0 {
		for _, key := range sortedKeys(first) {
			if _, ok := catalog.FloatValue(first[key]); !ok {
				if _, arr := first[key].([]any); !arr {
					if _, obj := first[key].(map[string]any); !obj && key != "timeframe" && key != "interval" {
						categories = append(categories, key)
					}
				}
			}
		}
	}
	if len(fields) == 0 {
		for _, key := range sortedKeys(first) {
			if _, ok := catalog.FloatValue(first[key]); ok {
				fields = append(fields, key)
			}
		}
	}
	items := make([]dashboardCategory, 0, len(st.records))
	for _, rec := range st.records {
		parts := make([]string, 0, len(categories))
		for _, key := range categories {
			if value, ok := rec[key]; ok && value != nil {
				parts = append(parts, catalog.SafeText(catalog.FormatValue(value)))
			}
		}
		if len(parts) == 0 {
			parts = []string{"—"}
		}
		values := make([]float64, len(fields))
		for i, key := range fields {
			values[i], _ = catalog.FloatValue(rec[key])
		}
		items = append(items, dashboardCategory{label: strings.Join(parts, " · "), values: values})
	}
	return items, fields
}

func renderCategoricalBars(items []dashboardCategory, fields []string, cfg catalog.DashboardCategoricalChartCfg, vs catalog.DashboardVizSettings, width, maxLines int, zoomed bool) []string {
	stacked := strings.EqualFold(cfg.GroupMode, "stacked")
	peak := 0.0
	for _, item := range items {
		if stacked {
			sum := 0.0
			for _, value := range item.values {
				sum += math.Max(0, value)
			}
			peak = math.Max(peak, sum)
			continue
		}
		for _, value := range item.values {
			peak = math.Max(peak, math.Max(0, value))
		}
	}
	limit := maxLines
	if len(items) > limit {
		items = items[:max(1, limit-1)]
	}
	labels := make([]string, 0, len(items)*max(1, len(fields)))
	values := make([]string, 0, len(items)*max(1, len(fields)))
	for _, item := range items {
		for i, value := range item.values {
			label := item.label
			if len(item.values) > 1 && !strings.EqualFold(cfg.GroupMode, "stacked") {
				label += " · " + fields[i]
			}
			labels = append(labels, label)
			field := fields[min(i, len(fields)-1)]
			values = append(values, catalog.FormatDashboardNumber(value, findUnitOverride(vs.UnitsOverrides, field)))
		}
		if stacked && len(item.values) > 1 {
			total := 0.0
			for _, value := range item.values {
				total += math.Max(0, value)
			}
			values = append(values, catalog.FormatDashboardNumber(total,
				findUnitOverride(vs.UnitsOverrides, fields[0])))
		}
	}
	if peak == 0 {
		peak = 1
	}
	labelW := dashboardLabelWidth(labels, width)
	valueW := dashboardValueWidth(values, width)
	barW := max(1, width-labelW-valueW-3)
	var out []string
	for _, item := range items {
		label := ansi.Truncate(item.label, labelW, "…")
		total := 0.0
		for _, value := range item.values {
			total += math.Max(0, value)
		}
		if stacked && len(item.values) > 1 {
			line := " " + padRight(label, labelW) + " "
			remaining := dashboardScaledCells(total, peak, barW)
			for i, value := range item.values {
				width := dashboardScaledCells(value, peak, barW)
				width = min(width, remaining)
				remaining -= width
				line += theme.SeriesAt(i).Render(strings.Repeat("█", width))
			}
			line += theme.Dim.Render(strings.Repeat("░", remaining))
			value := catalog.FormatDashboardNumber(total, findUnitOverride(vs.UnitsOverrides, fields[0]))
			line += " " + theme.Number.Render(padRight(ansi.Truncate(value, valueW, "…"), valueW))
			out = append(out, line)
		} else {
			for i, value := range item.values {
				fieldLabel := label
				if len(item.values) > 1 {
					fieldLabel = ansi.Truncate(item.label+" · "+fields[i], labelW, "…")
				}
				bar := theme.SeriesAt(i).Render(padRight(strings.Repeat("█", dashboardScaledCells(value, peak, barW)), barW))
				valueText := catalog.FormatDashboardNumber(value, findUnitOverride(vs.UnitsOverrides, fields[i]))
				line := " " + padRight(fieldLabel, labelW) + " " + bar +
					" " + theme.Number.Render(padRight(ansi.Truncate(valueText, valueW, "…"), valueW))
				out = append(out, line)
			}
		}
	}
	if len(fields) > 1 {
		out = append(out, dashboardSeriesLegend(fields, width))
	}
	if cfg.CategoryAxisLabel != "" {
		out = append([]string{" " + theme.Dim.Render(catalog.SafeText(cfg.CategoryAxisLabel))}, out...)
	}
	if cfg.ValueAxisLabel != "" {
		out = append(out, " "+theme.Dim.Render(catalog.SafeText(cfg.ValueAxisLabel)))
	}
	return clampLines(out, maxLines)
}

func renderCategoricalColumns(items []dashboardCategory, fields []string, cfg catalog.DashboardCategoricalChartCfg, vs catalog.DashboardVizSettings, width, maxLines int, zoomed bool) []string {
	if len(items) == 0 || len(fields) == 0 || maxLines < 1 {
		return nil
	}
	stacked := strings.EqualFold(cfg.GroupMode, "stacked") && len(fields) > 1
	barsPerGroup := len(fields)
	if stacked {
		barsPerGroup = 1
	}
	maxValue := 0.0
	for _, item := range items {
		if stacked {
			sum := 0.0
			for _, value := range item.values {
				sum += math.Max(0, value)
			}
			maxValue = math.Max(maxValue, sum)
		} else {
			for _, value := range item.values {
				maxValue = math.Max(maxValue, math.Max(0, value))
			}
		}
	}
	maxItems := max(1, (width-1)/(barsPerGroup+1))
	if len(items) > maxItems {
		items = items[:maxItems]
	}
	if maxValue == 0 {
		maxValue = 1
	}
	footerLines := 1
	if cfg.CategoryAxisLabel != "" {
		footerLines++
	}
	if cfg.ValueAxisLabel != "" {
		footerLines++
	}
	if len(fields) > 1 {
		footerLines++
	}
	chartH := dashboardChartCanvasHeight(maxLines-footerLines, zoomed)
	groupGaps := max(0, len(items)-1)
	availableBarWidth := max(1, width-1-groupGaps)
	barW := min(12, max(1, availableBarWidth/(len(items)*barsPerGroup)))
	groupWidth := barW * barsPerGroup
	var out []string
	for rowIndex := range chartH {
		var line strings.Builder
		line.WriteString(" ")
		for i, item := range items {
			if stacked {
				total := 0.0
				for _, value := range item.values {
					total += math.Max(0, value)
				}
				height := dashboardScaledCells(total, maxValue, chartH)
				topRow := chartH - height
				valueText := catalog.FormatDashboardNumber(total, findUnitOverride(vs.UnitsOverrides, fields[0]))
				switch {
				case rowIndex == topRow-1 && ansi.StringWidth(valueText) <= groupWidth:
					line.WriteString(theme.Number.Render(dashboardCenterText(valueText, groupWidth)))
				case rowIndex >= topRow:
					position := float64(chartH-1-rowIndex) / float64(chartH) * maxValue
					cumulative := 0.0
					seriesIdx := 0
					for j, value := range item.values {
						cumulative += math.Max(0, value)
						if position < cumulative {
							seriesIdx = j
							break
						}
					}
					line.WriteString(theme.SeriesAt(seriesIdx).Render(strings.Repeat("█", groupWidth)))
				default:
					line.WriteString(strings.Repeat(" ", groupWidth))
				}
			} else {
				for j, value := range item.values {
					height := dashboardScaledCells(value, maxValue, chartH)
					topRow := chartH - height
					valueText := catalog.FormatDashboardNumber(value, findUnitOverride(vs.UnitsOverrides, fields[j]))
					switch {
					case rowIndex == topRow-1 && ansi.StringWidth(valueText) <= barW:
						line.WriteString(theme.Number.Render(dashboardCenterText(valueText, barW)))
					case rowIndex >= topRow:
						line.WriteString(theme.SeriesAt(j).Render(strings.Repeat("█", barW)))
					default:
						line.WriteString(strings.Repeat(" ", barW))
					}
				}
			}
			if i < len(items)-1 {
				line.WriteByte(' ')
			}
		}
		out = append(out, line.String())
	}
	labels := make([]string, len(items))
	for i, item := range items {
		labels[i] = padRight(ansi.Truncate(item.label, groupWidth, "…"), groupWidth)
	}
	out = append(out, " "+strings.Join(labels, " "))
	if cfg.CategoryAxisLabel != "" {
		out = append([]string{" " + theme.Dim.Render(catalog.SafeText(cfg.CategoryAxisLabel))}, out...)
	}
	if len(fields) > 1 {
		out = append(out, dashboardSeriesLegend(fields, width))
	}
	if cfg.ValueAxisLabel != "" {
		out = append(out, " "+theme.Dim.Render(catalog.SafeText(cfg.ValueAxisLabel)))
	}
	return clampLines(out, maxLines)
}

func dashboardCenterText(text string, width int) string {
	text = ansi.Truncate(text, width, "…")
	gap := max(0, width-ansi.StringWidth(text))
	left := gap / 2
	return strings.Repeat(" ", left) + text + strings.Repeat(" ", gap-left)
}

func dashboardSeriesLegend(fields []string, width int) string {
	var parts []string
	for i, field := range fields {
		parts = append(parts, theme.SeriesAt(i).Render("●")+" "+catalog.SafeText(field))
	}
	return ansi.Truncate(" "+strings.Join(parts, "  "), width, "…")
}

type dashboardPieSlice struct {
	label string
	value float64
}

func renderPieTile(st *tileRenderState, width, maxLines int, zoomed, donut bool) []string {
	catCol, valCol := pickCategoryValueCols(st.records)
	if len(st.records) == 0 || valCol == "" {
		return renderTableTile(st, width, maxLines, zoomed)
	}
	items := make([]dashboardPieSlice, 0, len(st.records))
	total := 0.0
	for _, rec := range st.records {
		value, ok := catalog.FloatValue(rec[valCol])
		if !ok || value < 0 {
			continue
		}
		label := "—"
		if catCol != "" {
			label = catalog.SafeText(catalog.FormatValue(rec[catCol]))
		}
		items = append(items, dashboardPieSlice{label: label, value: value})
		total += value
	}
	if len(items) == 0 {
		return []string{theme.Dim.Render("∅ no numeric values")}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].value > items[j].value })
	vs := st.entry.Tile.VisualizationSettings
	cfg := catalog.DashboardCircleChartCfg{}
	if vs.ChartSettings != nil && vs.ChartSettings.CircleChartSettings != nil {
		cfg = *vs.ChartSettings.CircleChartSettings
	}
	if total == 0 {
		totalText := catalog.FormatDashboardNumber(0, findUnitOverride(vs.UnitsOverrides, valCol))
		return clampLines([]string{
			" ◉ " + theme.OverlayTitle.Render("total "+totalText),
			" ⚠ " + theme.Dim.Render("all values are 0"),
		}, maxLines)
	}
	threshold := cfg.GroupingThresholdValue
	if threshold > 0 {
		var kept []dashboardPieSlice
		other := 0.0
		for i, item := range items {
			group := false
			if cfg.GroupingThresholdType == "number-of-slices" {
				group = i >= int(threshold)
			} else if total > 0 {
				group = item.value/total*100 < threshold
			}
			if group {
				other += item.value
			} else {
				kept = append(kept, item)
			}
		}
		if other > 0 {
			kept = append(kept, dashboardPieSlice{label: "Other", value: other})
		}
		items = kept
	}
	barW := max(1, min(80, width-2))
	widths := dashboardPieSliceWidths(items, total, barW)
	var bar strings.Builder
	patterns := []string{"█", "▓", "▒", "░"}
	for i := range items {
		bar.WriteString(theme.SeriesAt(i).Render(strings.Repeat(patterns[i%len(patterns)], widths[i])))
	}
	var out []string
	if donut {
		out = append(out, " ◉ "+theme.OverlayTitle.Render("total "+catalog.FormatDashboardNumber(total, findUnitOverride(vs.UnitsOverrides, valCol))))
	}
	out = append(out, " "+bar.String())
	if vs.Legend == nil || vs.Legend.ShowLegend == nil || *vs.Legend.ShowLegend {
		for i, item := range items {
			label := ansi.Truncate(item.label, max(8, width/2), "…")
			value := catalog.FormatDashboardNumber(item.value, findUnitOverride(vs.UnitsOverrides, valCol))
			pct := item.value / total * 100
			percentage := fmt.Sprintf("%.1f%%", pct)
			if pct >= 10 && math.Round(pct) == pct {
				percentage = fmt.Sprintf("%.0f%%", pct)
			}
			if pct > 0 && pct < 0.1 {
				percentage = "<0.1%"
			}
			detail := fmt.Sprintf("%s (%s)", value, percentage)
			if strings.EqualFold(cfg.ValueType, "absolute") {
				detail = value
			}
			out = append(out, " "+theme.SeriesAt(i).Render("●")+" "+label+"  "+theme.Dim.Render(detail))
		}
	}
	return clampLines(out, maxLines)
}

func dashboardPieSliceWidths(items []dashboardPieSlice, total float64, width int) []int {
	widths := make([]int, len(items))
	if len(items) == 0 || total <= 0 || width <= 0 {
		return widths
	}
	positive := 0
	for _, item := range items {
		if item.value > 0 {
			positive++
		}
	}
	minimum := make([]int, len(items))
	if positive <= width {
		for i, item := range items {
			if item.value > 0 {
				minimum[i] = 1
			}
		}
	}
	exact := make([]float64, len(items))
	assigned := 0
	for i, item := range items {
		exact[i] = item.value / total * float64(width)
		widths[i] = max(minimum[i], int(math.Floor(exact[i])))
		assigned += widths[i]
	}
	for assigned > width {
		candidate := -1
		largestExcess := math.Inf(-1)
		for i := range widths {
			if widths[i] <= minimum[i] {
				continue
			}
			excess := float64(widths[i]) - exact[i]
			if candidate < 0 || excess > largestExcess {
				candidate = i
				largestExcess = excess
			}
		}
		if candidate < 0 {
			break
		}
		widths[candidate]--
		assigned--
	}
	used := make([]bool, len(items))
	for assigned < width {
		candidate := -1
		largestRemainder := math.Inf(-1)
		for i, item := range items {
			if item.value <= 0 || used[i] {
				continue
			}
			remainder := exact[i] - math.Floor(exact[i])
			if candidate < 0 || remainder > largestRemainder {
				candidate = i
				largestRemainder = remainder
			}
		}
		if candidate < 0 {
			break
		}
		widths[candidate]++
		used[candidate] = true
		assigned++
	}
	return widths
}

func renderTopListTile(st *tileRenderState, width, maxLines int, zoomed bool) []string {
	catCol, valCol := pickCategoryValueCols(st.records)
	if valCol == "" {
		return renderTableTile(st, width, maxLines, zoomed)
	}
	type item struct {
		name  string
		value float64
	}
	var items []item
	for _, rec := range st.records {
		value, ok := catalog.FloatValue(rec[valCol])
		if !ok {
			continue
		}
		name := "—"
		if catCol != "" {
			name = catalog.SafeText(catalog.FormatValue(rec[catCol]))
		}
		items = append(items, item{name: name, value: value})
	}
	maxValue := 0.0
	for _, item := range items {
		maxValue = math.Max(maxValue, item.value)
	}
	if maxValue == 0 {
		maxValue = 1
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].value > items[j].value })
	limit := maxLines
	if len(items) > limit {
		items = items[:limit]
	}
	names := make([]string, len(items))
	values := make([]string, len(items))
	for i, item := range items {
		names[i] = item.name
		values[i] = catalog.FormatDashboardNumber(item.value, findUnitOverride(st.entry.Tile.VisualizationSettings.UnitsOverrides, valCol))
	}
	nameW := dashboardLabelWidth(names, width)
	valueW := dashboardValueWidth(values, width)
	rankW := ansi.StringWidth(fmt.Sprintf("%d. ", len(items)))
	barW := max(1, width-nameW-valueW-rankW-3)
	var out []string
	for i, item := range items {
		bar := renderDashboardGradientBar(item.value, maxValue, barW)
		name := padRight(ansi.Truncate(item.name, nameW, "…"), nameW)
		value := padRight(ansi.Truncate(values[i], valueW, "…"), valueW)
		out = append(out, fmt.Sprintf(" %d. %s %s %s", i+1, name, bar, theme.Number.Render(value)))
	}
	return out
}

func renderHoneycombTile(st *tileRenderState, width, maxLines int, zoomed bool) []string {
	vs := st.entry.Tile.VisualizationSettings
	valueField := ""
	fields := []string(nil)
	if vs.Honeycomb != nil {
		valueField = vs.Honeycomb.DataMappings.Value
		fields = append(fields, vs.Honeycomb.DisplayedFields...)
	}
	if vs.DataMapping != nil {
		if valueField == "" {
			valueField = vs.DataMapping.Value
		}
		if len(fields) == 0 {
			fields = append(fields, vs.DataMapping.DisplayedFields...)
		}
	}
	if len(st.records) == 0 {
		return []string{theme.Dim.Render("∅ no cells")}
	}
	if valueField == "" {
		_, valueField = pickCategoryValueCols(st.records)
	}
	minValue, maxValue := math.Inf(1), 0.0
	for _, rec := range st.records {
		if value, ok := catalog.FloatValue(rec[valueField]); ok {
			minValue = math.Min(minValue, value)
			maxValue = math.Max(maxValue, value)
		}
	}
	if math.IsInf(minValue, 1) {
		minValue = 0
	}
	columns := max(1, width/24)
	if zoomed {
		columns = max(1, width/34)
	}
	limit := len(st.records)
	if !zoomed {
		limit = min(limit, maxLines*columns)
	}
	cellW := max(1, (width-1-(columns-1)*2)/columns)
	var out []string
	for start := 0; start < limit; start += columns {
		end := min(limit, start+columns)
		var line strings.Builder
		line.WriteByte(' ')
		for i := start; i < end; i++ {
			rec := st.records[i]
			value, ok := catalog.FloatValue(rec[valueField])
			if !ok {
				value = 0
			}
			labelParts := make([]string, 0, len(fields))
			for _, field := range fields {
				if cell, ok := rec[field]; ok && cell != nil {
					labelParts = append(labelParts, catalog.SafeText(catalog.FormatValue(cell)))
				}
			}
			label := fmt.Sprint(i + 1)
			if len(labelParts) > 0 {
				label = strings.Join(labelParts, " · ")
			}
			ratio := 0.0
			if maxValue > 0 {
				ratio = value / maxValue
			}
			ratio = math.Max(0, math.Min(1, ratio))
			cls, matched := evalFieldThreshold(valueField, value, vs.Thresholds)
			if !matched {
				cls, matched = evalDashboardColoring(vs.Coloring, valueField, value)
			}
			if !matched {
				palette := ""
				if vs.Honeycomb != nil {
					palette = strings.ToLower(vs.Honeycomb.ColorPalette)
				}
				switch {
				case strings.Contains(palette, "red-green") && ratio < .25:
					cls = "crit"
				case strings.Contains(palette, "red-green") && ratio < .65:
					cls = "warn"
				case strings.Contains(palette, "red-green"):
					cls = "ok"
				case ratio >= .75:
					cls = "crit"
				case ratio >= .5:
					cls = "warn"
				default:
					cls = "ok"
				}
			}
			valueText := catalog.FormatDashboardNumber(value, findUnitOverride(vs.UnitsOverrides, valueField))
			markerW := ansi.StringWidth("⬢")
			valueW := min(ansi.StringWidth(valueText), max(1, cellW-markerW-1))
			labelW := max(1, cellW-markerW-1-valueW)
			cell := "⬢" + ansi.Truncate(label, labelW, "…") + " " +
				ansi.Truncate(valueText, valueW, "…")
			line.WriteString(padRight(dashboardClass(cls, cell), cellW))
			if i < end-1 {
				line.WriteString("  ")
			}
		}
		out = append(out, line.String())
	}
	out = append(out, " "+theme.Dim.Render(fmt.Sprintf("%s → %s",
		catalog.FormatDashboardNumber(minValue, findUnitOverride(vs.UnitsOverrides, valueField)),
		catalog.FormatDashboardNumber(maxValue, findUnitOverride(vs.UnitsOverrides, valueField)))))
	return clampLines(out, maxLines)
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
		v, ok := catalog.FloatValue(rec[valCol])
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
		if _, isNum := catalog.FloatValue(rec[k]); isNum {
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
