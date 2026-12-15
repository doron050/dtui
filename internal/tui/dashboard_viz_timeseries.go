package tui

import (
	"fmt"
	"math"
	"math/bits"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/dynatrace-oss/dtui/internal/tui/catalog"
	"github.com/dynatrace-oss/dtui/internal/tui/theme"
)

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
	filterByAxis := false
	if vs.ChartSettings != nil && vs.ChartSettings.FieldMapping != nil {
		mapping := vs.ChartSettings.FieldMapping
		wanted = append(wanted, mapping.LeftAxisValues...)
		wanted = append(wanted, mapping.RightAxisValues...)
		wanted = append(wanted, mapping.Lower, mapping.Upper, mapping.LowerField, mapping.UpperField)
		filterByAxis = len(mapping.LeftAxisValues) > 0 || len(mapping.RightAxisValues) > 0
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
			if len(filtered) > 0 && filterByAxis {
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
				for offset := range pixelH - y {
					fillY := y + offset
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
	steps := max(dx, dy) + 1
	for range steps {
		setDashboardPixel(bits, owners, x0, y0, owner)
		if x0 == x1 && y0 == y1 {
			return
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
	for rowIndex := range chartH {
		row := chartH - rowIndex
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
	for row := range chartH {
		yValue := math.FMA(-float64(row)/float64(max(1, chartH-1)), maxValue-minValue, maxValue)
		var line strings.Builder
		line.WriteByte(' ')
		axisLabel, tick := strings.Repeat(" ", yAxisW), "│"
		if row == 0 {
			axisLabel, tick = topLabel, "┤"
		} else if row == chartH-1 {
			axisLabel, tick = bottomLabel, "┤"
		}
		line.WriteString(theme.Dim.Render(axisLabel + tick))
		for col := range chartW {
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
		out[i] = math.FMA(fraction, vals[upper]-vals[lower], vals[lower])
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
	for offset := range len(vals) {
		i := len(vals) - 1 - offset
		if !math.IsNaN(vals[i]) && !math.IsInf(vals[i], 0) {
			return first, vals[i], true
		}
	}
	return 0, 0, false
}
