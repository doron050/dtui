package tui

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/Dynatrace/dtctl/pkg/output"
	"github.com/dynatrace-oss/dtui/internal/tui/catalog"
	"github.com/dynatrace-oss/dtui/internal/tui/theme"
)

func renderMapTableTile(st *tileRenderState, width, maxLines int, _ bool) []string {
	viz := st.entry.Tile.Visualization
	vs := st.entry.Tile.VisualizationSettings
	mapping := dashboardTileMapping(vs)
	if len(st.records) == 0 {
		return []string{" " + theme.Dim.Render("map → table · o opens map"), theme.Dim.Render("∅ no locations")}
	}
	_, valueField := pickCategoryValueCols(st.records)
	barW := max(4, min(14, width/5))
	var out []string
	switch viz {
	case "choropleth":
		countryField := mapping.CountryCode
		if countryField == "" {
			countryField = mapping.Dimension
		}
		if countryField == "" {
			countryField, _ = pickCategoryValueCols(st.records)
		}
		maxValue := 0.0
		for _, rec := range st.records {
			if value, ok := dashToFloat(rec[valueField]); ok {
				maxValue = math.Max(maxValue, value)
			}
		}
		if maxValue == 0 {
			maxValue = 1
		}
		for _, rec := range st.records {
			name := catalog.SafeText(catalog.FormatValue(rec[countryField]))
			value, _ := dashToFloat(rec[valueField])
			bar := output.RenderGradientBar(math.Max(0, value), maxValue, barW)
			out = append(out, fmt.Sprintf(" %-*s %s %s", max(4, width-barW-16),
				ansi.Truncate(name, max(4, width-barW-16), "…"), bar,
				catalog.FormatDashboardNumber(value, findUnitOverride(vs.UnitsOverrides, valueField))))
		}
	case "connectionMap":
		fromFields := []string{mapping.FromLatitude, mapping.FromLongitude}
		toFields := []string{mapping.ToLatitude, mapping.ToLongitude}
		fromName, toName := mapping.Dimension, mapping.CountryCode
		if fromName == "" {
			fromName = firstPresentMapField(st.records, "from", "source", "origin")
			if fromName == "" {
				fromName = fromFields[0]
			}
		}
		if toName == "" {
			toName = firstPresentMapField(st.records, "to", "target", "destination")
			if toName == "" {
				toName = toFields[0]
			}
		}
		for _, rec := range st.records {
			from := dashboardMapLabel(rec, fromName, fromFields)
			to := dashboardMapLabel(rec, toName, toFields)
			value := catalog.SafeText(catalog.FormatValue(rec[valueField]))
			out = append(out, fmt.Sprintf(" %s → %s  %s", from, to, value))
		}
	default:
		nameField := mapping.Dimension
		if nameField == "" {
			nameField, _ = pickCategoryValueCols(st.records)
		}
		latField, lonField := mapping.Latitude, mapping.Longitude
		if latField == "" {
			latField = "latitude"
		}
		if lonField == "" {
			lonField = "longitude"
		}
		for _, rec := range st.records {
			name := catalog.SafeText(catalog.FormatValue(rec[nameField]))
			lat := catalog.SafeText(catalog.FormatValue(rec[latField]))
			lon := catalog.SafeText(catalog.FormatValue(rec[lonField]))
			value := catalog.SafeText(catalog.FormatValue(rec[valueField]))
			if viz == "bubbleMap" && mapping.Radius != "" {
				value += " · r=" + catalog.SafeText(catalog.FormatValue(rec[mapping.Radius]))
			}
			out = append(out, fmt.Sprintf(" %s  %s, %s  %s", name, lat, lon, value))
		}
	}
	out = append([]string{" " + theme.Badge.Render("map → table · o opens map")}, out...)
	for i, line := range out {
		out[i] = ansi.Truncate(line, width, "…")
	}
	return clampLines(out, maxLines)
}

func dashboardTileMapping(vs catalog.DashboardVizSettings) catalog.DashboardDataMapping {
	var mapping catalog.DashboardDataMapping
	if vs.DataMapping != nil {
		mapping = *vs.DataMapping
	}
	if vs.MapView != nil {
		raw := vs.MapView
		if nested, ok := raw["dataMapping"].(map[string]any); ok {
			raw = nested
		}
		if encoded, err := json.Marshal(raw); err == nil {
			var parsed catalog.DashboardDataMapping
			if json.Unmarshal(encoded, &parsed) == nil {
				mapping = parsed
			}
		}
	}
	return mapping
}

func firstPresentMapField(records []map[string]any, candidates ...string) string {
	if len(records) == 0 {
		return ""
	}
	for _, candidate := range candidates {
		if _, ok := records[0][candidate]; ok {
			return candidate
		}
	}
	return ""
}

func dashboardMapLabel(rec map[string]any, name string, coordinateFields []string) string {
	if value, ok := rec[name]; ok && value != nil {
		return catalog.SafeText(catalog.FormatValue(value))
	}
	values := make([]string, 0, len(coordinateFields))
	for _, field := range coordinateFields {
		if value, ok := rec[field]; ok && value != nil {
			values = append(values, catalog.SafeText(catalog.FormatValue(value)))
		}
	}
	return strings.Join(values, ",")
}

func renderRawTile(st *tileRenderState, width, maxLines int, zoomed bool) []string {
	raw, err := json.MarshalIndent(st.records, "", "  ")
	if err != nil {
		return renderTableTile(st, width, maxLines, zoomed)
	}
	lines := strings.Split(catalog.SafeText(string(raw)), "\n")
	var out []string
	for _, line := range lines {
		if ansi.StringWidth(line) <= width-2 {
			out = append(out, " "+line)
		} else {
			for _, wrapped := range strings.Split(wrap(line, width-2), "\n") {
				out = append(out, " "+wrapped)
			}
		}
	}
	return clampLinesWithMore(out, maxLines)
}

func renderRecordCardsTile(st *tileRenderState, width, maxLines int, zoomed bool) []string {
	if len(st.records) == 0 {
		return []string{theme.Dim.Render("∅ no records")}
	}
	limit := len(st.records)
	if !zoomed {
		limit = min(limit, max(1, maxLines/3))
	}
	var out []string
	for i, rec := range st.records[:limit] {
		out = append(out, " "+theme.Badge.Render(fmt.Sprintf("record %d/%d", i+1, len(st.records))))
		keys := sortedKeys(rec)
		for _, key := range keys {
			if key == "timeframe" {
				continue
			}
			value := catalog.SafeText(catalog.FormatValue(rec[key]))
			line := " " + theme.FactLabel.Render(catalog.SafeText(key)) + "  " + value
			if ansi.StringWidth(line) > width-1 {
				line = ansi.Truncate(line, width-1, "…")
			}
			out = append(out, line)
		}
		if i < limit-1 {
			out = append(out, " "+theme.Track.Render(strings.Repeat("─", max(1, width-3))))
		}
	}
	if limit < len(st.records) {
		out = append(out, theme.Dim.Render(fmt.Sprintf(" … +%d more records (enter to zoom)", len(st.records)-limit)))
	}
	return clampLinesWithMore(out, maxLines)
}
