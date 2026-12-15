package tui

import (
	"fmt"
	"math"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/Dynatrace/dtctl/pkg/output"
	"github.com/dynatrace-oss/dtui/internal/tui/catalog"
	"github.com/dynatrace-oss/dtui/internal/tui/theme"
)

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
		for offset := range len(valueSeries) {
			i := len(valueSeries) - 1 - offset
			if !math.IsNaN(valueSeries[i]) {
				val = valueSeries[i]
				break
			}
		}
	}
	uo := findUnitOverride(vs.UnitsOverrides, field)

	var text string
	if f, ok := catalog.FloatValue(val); ok {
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
				arr = resampleDashboardSparkline(arr, sparkW)
				arr = stabilizeDashboardSparkline(arr)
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

func resampleDashboardSparkline(values []float64, target int) []float64 {
	if len(values) == 0 || target <= 0 || len(values) == target {
		return values
	}
	if target == 1 {
		return []float64{values[len(values)-1]}
	}

	result := make([]float64, target)
	ratio := float64(len(values)-1) / float64(target-1)
	for i := range target {
		position := float64(i) * ratio
		lower := int(position)
		upper := lower + 1
		if upper >= len(values) {
			result[i] = values[len(values)-1]
			continue
		}

		lowerValue, upperValue := values[lower], values[upper]
		switch {
		case math.IsNaN(lowerValue):
			result[i] = upperValue
		case math.IsNaN(upperValue):
			result[i] = lowerValue
		default:
			fraction := position - float64(lower)
			result[i] = math.FMA(fraction, upperValue-lowerValue, lowerValue)
		}
	}
	return result
}

func stabilizeDashboardSparkline(values []float64) []float64 {
	if len(values) == 0 {
		return values
	}
	minValue, maxValue := values[0], values[0]
	for _, value := range values {
		if value < minValue {
			minValue = value
		}
		if value > maxValue {
			maxValue = value
		}
	}
	valueRange := maxValue - minValue
	if math.IsNaN(valueRange) || math.IsInf(valueRange, 0) || valueRange == 0 {
		return values
	}

	levels := float64(len(output.SparkCharsBlock) - 1)
	result := append([]float64(nil), values...)
	for i, value := range values {
		level := (value - minValue) / valueRange * levels
		nearest := math.Round(level)
		if math.IsNaN(level) || math.IsInf(level, 0) || math.Abs(level-nearest) > 1e-12 {
			continue
		}
		switch {
		case nearest <= 0:
			result[i] = minValue
		case nearest >= levels:
			result[i] = maxValue
		default:
			result[i] = minValue + (nearest+0.5)/levels*valueRange
		}
	}
	return result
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
	val, _ := catalog.FloatValue(rec[field])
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
		if value, ok := catalog.FloatValue(bound.Value); ok {
			return value
		}
	}
	if strings.EqualFold(bound.Mode, "data-field") && mapping != nil {
		field := mapping.MaxDataField
		if isMin {
			field = mapping.MinDataField
		}
		if value, ok := catalog.FloatValue(rec[field]); ok {
			return value
		}
	}
	return fallback
}
