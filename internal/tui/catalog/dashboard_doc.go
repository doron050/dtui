package catalog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

// DashboardWildcardToken is the sentinel Dynatrace persists in a variable's
// defaultValue to mean "all options selected" without colliding with a literal
// "*" option value.
const DashboardWildcardToken = "3420b2ac-f1cf-4b24-b62d-61ba1ba8ed05*"

// DashboardGridCols is the width of a Dynatrace dashboard layout grid.
const DashboardGridCols = 24

const DashboardDocSupportedVersion = 21
const dashboardDocMinimumSupportedVersion = 19

// DashboardDoc is the parsed JSON body of a Dynatrace dashboard document
// (document API, type=="dashboard").
type DashboardDoc struct {
	Version     int                        `json:"version"`
	Variables   []DashboardVariable        `json:"variables"`
	Tiles       map[string]DashboardTile   `json:"tiles"`
	Layouts     map[string]DashboardLayout `json:"layouts"`
	Settings    DashboardSettings          `json:"settings"`
	BaseQueries []DashboardBaseQuery       `json:"baseQueries,omitempty"`
	Content     DashboardDocContent        `json:"content,omitempty"`
}

func (d *DashboardDoc) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw == nil {
		return fmt.Errorf("dashboard document must be a JSON object")
	}
	*d = DashboardDoc{}

	if value, ok := raw["version"]; ok {
		var version float64
		if err := json.Unmarshal(value, &version); err == nil {
			d.Version = int(math.Round(version))
		}
	}
	if value, ok := raw["variables"]; ok {
		if !dashboardJSONNull(value) && !dashboardJSONShape(value, '[') {
			return fmt.Errorf("variables must be a JSON array")
		}
		if !dashboardJSONNull(value) {
			var entries []json.RawMessage
			if err := json.Unmarshal(value, &entries); err != nil {
				return err
			}
			d.Variables = make([]DashboardVariable, 0, len(entries))
			for _, entry := range entries {
				if !dashboardJSONShape(entry, '{') {
					continue
				}
				var variable DashboardVariable
				if err := json.Unmarshal(entry, &variable); err != nil {
					return err
				}
				d.Variables = append(d.Variables, variable)
			}
		}
	}
	if value, ok := raw["tiles"]; ok {
		if !dashboardJSONNull(value) && !dashboardJSONShape(value, '{') {
			return fmt.Errorf("tiles must be a JSON object")
		}
		if !dashboardJSONNull(value) {
			var entries map[string]json.RawMessage
			if err := json.Unmarshal(value, &entries); err != nil {
				return err
			}
			d.Tiles = make(map[string]DashboardTile, len(entries))
			for id, entry := range entries {
				if !dashboardJSONShape(entry, '{') {
					continue
				}
				var tile DashboardTile
				if err := json.Unmarshal(entry, &tile); err != nil {
					return err
				}
				d.Tiles[id] = tile
			}
		}
	}
	if value, ok := raw["layouts"]; ok {
		if !dashboardJSONNull(value) && !dashboardJSONShape(value, '{') {
			return fmt.Errorf("layouts must be a JSON object")
		}
		if !dashboardJSONNull(value) {
			var entries map[string]json.RawMessage
			if err := json.Unmarshal(value, &entries); err != nil {
				return err
			}
			d.Layouts = make(map[string]DashboardLayout, len(entries))
			for id, entry := range entries {
				if !dashboardJSONShape(entry, '{') {
					continue
				}
				var layout DashboardLayout
				if err := json.Unmarshal(entry, &layout); err != nil {
					return err
				}
				d.Layouts[id] = layout
			}
		}
	}
	if value, ok := raw["settings"]; ok {
		if err := json.Unmarshal(value, &d.Settings); err != nil {
			return err
		}
	}
	if value, ok := raw["baseQueries"]; ok {
		if err := json.Unmarshal(value, &d.BaseQueries); err != nil {
			return err
		}
	}
	if value, ok := raw["content"]; ok {
		if err := json.Unmarshal(value, &d.Content); err != nil {
			return err
		}
	}
	return nil
}

func dashboardJSONShape(data []byte, first byte) bool {
	trimmed := bytes.TrimSpace(data)
	return len(trimmed) > 0 && trimmed[0] == first
}

func dashboardJSONNull(data []byte) bool {
	return bytes.Equal(bytes.TrimSpace(data), []byte("null"))
}

type DashboardDocContent struct {
	BaseQueries []DashboardBaseQuery `json:"baseQueries,omitempty"`
}

func (c *DashboardDocContent) UnmarshalJSON(data []byte) error {
	type plain DashboardDocContent
	decodeLenient(data, (*plain)(c))
	return nil
}

// DashboardSettings carries optional dashboard-level settings.
type DashboardSettings struct {
	DefaultTimeframe *DashboardDefaultTimeframe `json:"defaultTimeframe,omitempty"`
	DefaultSegments  DashboardSegmentsConfig    `json:"defaultSegments,omitempty"`
}

func (s *DashboardSettings) UnmarshalJSON(data []byte) error {
	type plain DashboardSettings
	decodeLenient(data, (*plain)(s))
	return nil
}

// DashboardTile is one tile on a dashboard ("data", "markdown", "code", "slo").
type DashboardTile struct {
	Type                  string                   `json:"type"`
	Title                 string                   `json:"title"`
	Description           string                   `json:"description,omitempty"`
	Content               string                   `json:"content,omitempty"`       // markdown tile
	Query                 string                   `json:"query,omitempty"`         // data tile
	Input                 string                   `json:"input,omitempty"`         // code / slo tile
	Visualization         string                   `json:"visualization,omitempty"` // data / code tile
	VisualizationSettings DashboardVizSettings     `json:"visualizationSettings,omitempty"`
	QuerySettings         DashboardQuerySettings   `json:"querySettings,omitempty"`
	Timeframe             *DashboardTileTimeframe  `json:"timeframe,omitempty"`
	Segments              DashboardTileSegments    `json:"segments,omitempty"`
	SingleValue           *DashboardSingleValueCfg `json:"singleValue,omitempty"`
	BaseQueryKey          string                   `json:"baseQueryKey,omitempty"`
}

func (t *DashboardTile) UnmarshalJSON(data []byte) error {
	type plain DashboardTile
	decodeLenient(data, (*plain)(t))
	return nil
}

func decodeLenient(data []byte, dst any) {
	target := reflect.ValueOf(dst)
	if target.Kind() != reflect.Ptr || target.IsNil() {
		return
	}
	target = target.Elem()
	if target.Kind() != reflect.Struct || !target.CanSet() {
		return
	}
	target.Set(reflect.Zero(target.Type()))

	var values map[string]json.RawMessage
	if err := json.Unmarshal(data, &values); err != nil || values == nil || len(values) == 0 {
		return
	}
	structType := target.Type()
	for index := 0; index < structType.NumField(); index++ {
		field := structType.Field(index)
		if field.PkgPath != "" {
			continue
		}
		tag, tagged := field.Tag.Lookup("json")
		name := field.Name
		if tagged {
			name, _, _ = strings.Cut(tag, ",")
			if name == "-" {
				continue
			}
			if name == "" {
				name = field.Name
			}
		}
		raw, ok := values[name]
		if !ok {
			continue
		}
		decoded := reflect.New(field.Type)
		if err := json.Unmarshal(raw, decoded.Interface()); err == nil {
			target.Field(index).Set(decoded.Elem())
		}
	}
}

// DashboardSegmentsConfig carries the optional dashboard-level segment set.
type DashboardSegmentsConfig struct {
	Enabled bool
	Value   []DashboardSegmentRef
}

func (s *DashboardSegmentsConfig) UnmarshalJSON(data []byte) error {
	var raw struct {
		Enabled bool                  `json:"enabled"`
		Value   []DashboardSegmentRef `json:"value"`
	}
	if json.Unmarshal(data, &raw) == nil {
		s.Enabled, s.Value = raw.Enabled, raw.Value
	}
	return nil
}

// DashboardTileSegments carries a tile-level segment selection.
type DashboardTileSegments struct {
	Enabled bool
	Value   []DashboardSegmentRef
}

func (s *DashboardTileSegments) UnmarshalJSON(data []byte) error {
	var raw struct {
		Values  []DashboardSegmentRef `json:"tileSegments"`
		Enabled bool                  `json:"tileSegmentsEnabled"`
	}
	if json.Unmarshal(data, &raw) == nil {
		s.Enabled, s.Value = raw.Enabled, raw.Values
	}
	return nil
}

// DashboardSegmentRef is a tolerant representation of a query filter segment.
type DashboardSegmentRef struct {
	ID        string
	Variables []DashboardSegmentVariable
}

func (s *DashboardSegmentRef) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID        string          `json:"id"`
		Variables json.RawMessage `json:"variables"`
	}
	if json.Unmarshal(data, &raw) != nil {
		return nil
	}
	s.ID = raw.ID
	var variables []DashboardSegmentVariable
	if json.Unmarshal(raw.Variables, &variables) == nil {
		s.Variables = variables
	}
	return nil
}

// DashboardSegmentVariable represents one binding in a dashboard segment.
type DashboardSegmentVariable struct {
	Name   string
	Values []string
}

func (v *DashboardSegmentVariable) UnmarshalJSON(data []byte) error {
	var raw struct {
		Name   string          `json:"name"`
		Values json.RawMessage `json:"values"`
	}
	if json.Unmarshal(data, &raw) != nil {
		return nil
	}
	v.Name = raw.Name
	if json.Unmarshal(raw.Values, &v.Values) != nil {
		var value string
		if json.Unmarshal(raw.Values, &value) == nil && value != "" {
			v.Values = []string{value}
		}
	}
	if v.Name == "" || len(v.Values) == 0 {
		*v = DashboardSegmentVariable{}
	}
	return nil
}

// DashboardSegmentsForTile resolves the tile selection override. The global
// session selection is always retained; an enabled tile selection takes
// precedence over dashboard defaults, including when the tile set is empty.
func DashboardSegmentsForTile(tile DashboardTile, settings DashboardSettings, global []DashboardSegmentRef) []DashboardSegmentRef {
	out := append([]DashboardSegmentRef(nil), global...)
	selected := settings.DefaultSegments
	if tile.Segments.Enabled {
		selected = DashboardSegmentsConfig{Enabled: true, Value: tile.Segments.Value}
	}
	if selected.Enabled {
		out = append(out, selected.Value...)
	}
	return out
}

// DashboardBaseQuery is a reusable query referenced by data tiles.
type DashboardBaseQuery struct {
	Key   string `json:"key"`
	Name  string `json:"name,omitempty"`
	Query string `json:"query"`
}

// DashboardQuerySettings holds per-tile DQL execution limits.
type DashboardQuerySettings struct {
	MaxResultRecords       int64   `json:"maxResultRecords,omitempty"`
	DefaultScanLimitGbytes float64 `json:"defaultScanLimitGbytes,omitempty"`
	DefaultSamplingRatio   float64 `json:"defaultSamplingRatio,omitempty"`
	EnableSampling         bool    `json:"enableSampling,omitempty"`
}

// DashboardVizSettings captures the subset of visualizationSettings used by
// terminal renderers.
type DashboardVizSettings struct {
	AutoSelectVisualization bool                      `json:"autoSelectVisualization,omitempty"`
	SingleValue             *DashboardSingleValueCfg  `json:"singleValue,omitempty"`
	ChartSettings           *DashboardChartCfg        `json:"chartSettings,omitempty"`
	Table                   *DashboardTableCfg        `json:"table,omitempty"`
	Thresholds              []DashboardThreshold      `json:"thresholds,omitempty"`
	UnitsOverrides          []DashboardUnitOverride   `json:"unitsOverrides,omitempty"`
	DataMapping             *DashboardDataMapping     `json:"dataMapping,omitempty"`
	Coloring                *DashboardColoring        `json:"coloring,omitempty"`
	ValueBoundaries         *DashboardValueBoundaries `json:"valueBoundaries,omitempty"`
	Label                   *DashboardLabel           `json:"label,omitempty"`
	Legend                  *DashboardLegend          `json:"legend,omitempty"`
	Honeycomb               *DashboardHoneycomb       `json:"honeycomb,omitempty"`
	Histogram               *DashboardHistogram       `json:"histogram,omitempty"`
	Axes                    *DashboardAxes            `json:"axes,omitempty"`
	MapView                 map[string]any            `json:"mapView,omitempty"`
	IconRules               []map[string]any          `json:"iconRules,omitempty"`
	MapShape                any                       `json:"mapShape,omitempty"`
	Emoji                   string                    `json:"emoji,omitempty"`
	Tooltip                 any                       `json:"tooltip,omitempty"`
	Icon                    string                    `json:"icon,omitempty"`
	ColorModeType           string                    `json:"colorModeType,omitempty"`
}

// DashboardSingleValueCfg configures a singleValue tile.
type DashboardSingleValueCfg struct {
	ShowLabel            *bool                       `json:"showLabel,omitempty"`
	Label                string                      `json:"label,omitempty"`
	RecordField          string                      `json:"recordField,omitempty"`
	Autoscale            bool                        `json:"autoscale,omitempty"`
	Alignment            string                      `json:"alignment,omitempty"`
	ColorThresholdTarget string                      `json:"colorThresholdTarget,omitempty"`
	PrefixIcon           string                      `json:"prefixIcon,omitempty"`
	Trend                *DashboardTrend             `json:"trend,omitempty"`
	SparklineSettings    *DashboardSparklineSettings `json:"sparklineSettings,omitempty"`
}

// DashboardChartCfg configures lineChart/areaChart/barChart/categoricalBarChart.
type DashboardChartCfg struct {
	FieldMapping                *DashboardChartFieldMapping   `json:"fieldMapping,omitempty"`
	BandChartSettings           *DashboardBandChartSettings   `json:"bandChartSettings,omitempty"`
	CircleChartSettings         *DashboardCircleChartCfg      `json:"circleChartSettings,omitempty"`
	CategoricalBarChartSettings *DashboardCategoricalChartCfg `json:"categoricalBarChartSettings,omitempty"`
	HiddenLegendFields          []string                      `json:"hiddenLegendFields,omitempty"`
	GapPolicy                   string                        `json:"gapPolicy,omitempty"`
}

type DashboardBandChartSettings struct {
	Lower string `json:"lower,omitempty"`
	Upper string `json:"upper,omitempty"`
}

type DashboardCircleChartCfg struct {
	GroupingThresholdType  string  `json:"groupingThresholdType,omitempty"`
	GroupingThresholdValue float64 `json:"groupingThresholdValue,omitempty"`
	ValueType              string  `json:"valueType,omitempty"`
}

type DashboardCategoricalChartCfg struct {
	CategoryAxis      DashboardStringList `json:"categoryAxis,omitempty"`
	ValueAxis         DashboardStringList `json:"valueAxis,omitempty"`
	Layout            string              `json:"layout,omitempty"`
	GroupMode         string              `json:"groupMode,omitempty"`
	CategoryAxisLabel string              `json:"categoryAxisLabel,omitempty"`
	ValueAxisLabel    string              `json:"valueAxisLabel,omitempty"`
}

// DashboardStringList accepts either a single field name or a list of names.
type DashboardStringList []string

func (s *DashboardStringList) UnmarshalJSON(data []byte) error {
	var list []string
	if json.Unmarshal(data, &list) == nil {
		*s = list
		return nil
	}
	var single string
	if json.Unmarshal(data, &single) == nil && single != "" {
		*s = []string{single}
	}
	return nil
}

type DashboardTrend struct {
	TrendType string `json:"trendType,omitempty"`
	IsVisible bool   `json:"isVisible,omitempty"`
}

type DashboardSparklineSettings struct {
	IsVisible *bool `json:"isVisible,omitempty"`
}

// DashboardChartFieldMapping names the value and timestamp fields for a chart.
type DashboardChartFieldMapping struct {
	LeftAxisValues  []string `json:"leftAxisValues,omitempty"`
	RightAxisValues []string `json:"rightAxisValues,omitempty"`
	Timestamp       string   `json:"timestamp,omitempty"`
	Lower           string   `json:"lower,omitempty"`
	Upper           string   `json:"upper,omitempty"`
	LowerField      string   `json:"lowerField,omitempty"`
	UpperField      string   `json:"upperField,omitempty"`
}

// DashboardDataMapping holds displayedFields for charts/tables.
type DashboardDataMapping struct {
	DisplayedFields []string `json:"displayedFields,omitempty"`
	Value           string   `json:"value,omitempty"`
	MinDataField    string   `json:"minDataField,omitempty"`
	MaxDataField    string   `json:"maxDataField,omitempty"`
	BucketValue     string   `json:"bucketValue,omitempty"`
	X               string   `json:"-"`
	Y               string   `json:"-"`
	CountryCode     string   `json:"countryCode,omitempty"`
	Dimension       string   `json:"dimension,omitempty"`
	Nodes           string   `json:"nodes,omitempty"`
	Latitude        string   `json:"latitude,omitempty"`
	Longitude       string   `json:"longitude,omitempty"`
	Radius          string   `json:"radius,omitempty"`
	Latitudes       string   `json:"latitudes,omitempty"`
	Longitudes      string   `json:"longitudes,omitempty"`
	FromLatitude    string   `json:"fromLatitude,omitempty"`
	FromLongitude   string   `json:"fromLongitude,omitempty"`
	ToLatitude      string   `json:"toLatitude,omitempty"`
	ToLongitude     string   `json:"toLongitude,omitempty"`
}

func (m *DashboardDataMapping) UnmarshalJSON(data []byte) error {
	type plain DashboardDataMapping
	var decoded plain
	decodeLenient(data, &decoded)
	*m = DashboardDataMapping(decoded)
	var axes struct {
		X     string `json:"x"`
		Y     string `json:"y"`
		XAxis string `json:"xAxis"`
		YAxis string `json:"yAxis"`
	}
	decodeLenient(data, &axes)
	m.X = axes.XAxis
	if m.X == "" {
		m.X = axes.X
	}
	m.Y = axes.YAxis
	if m.Y == "" {
		m.Y = axes.Y
	}
	return nil
}

type DashboardBound struct {
	Mode  string `json:"mode,omitempty"`
	Value any    `json:"value,omitempty"`
}

type DashboardValueBoundaries struct {
	Min *DashboardBound `json:"min,omitempty"`
	Max *DashboardBound `json:"max,omitempty"`
}

func (b *DashboardValueBoundaries) UnmarshalJSON(data []byte) error {
	type plain DashboardValueBoundaries
	decodeLenient(data, (*plain)(b))
	var values map[string]json.RawMessage
	if json.Unmarshal(data, &values) != nil || values == nil {
		return nil
	}
	if value, ok := values["min"]; ok && dashboardJSONAuto(value) {
		b.Min = nil
	}
	if value, ok := values["max"]; ok && dashboardJSONAuto(value) {
		b.Max = nil
	}
	return nil
}

func dashboardJSONAuto(data []byte) bool {
	var value string
	return json.Unmarshal(data, &value) == nil && strings.EqualFold(value, "auto")
}

type DashboardLabel struct {
	Label     string `json:"label,omitempty"`
	ShowLabel *bool  `json:"showLabel,omitempty"`
}

type DashboardLegend struct {
	ShowLegend *bool `json:"showLegend,omitempty"`
	Ratio      int   `json:"ratio,omitempty"`
}

type DashboardHoneycomb struct {
	DataMappings    DashboardDataMapping `json:"dataMappings,omitempty"`
	DisplayedFields []string             `json:"displayedFields,omitempty"`
	ColorPalette    string               `json:"colorPalette,omitempty"`
	Shape           string               `json:"shape,omitempty"`
}

type DashboardHistogramMapping struct {
	ValueAxis string `json:"valueAxis,omitempty"`
	RangeAxis string `json:"rangeAxis,omitempty"`
}

type DashboardHistogram struct {
	DataMappings    []DashboardHistogramMapping `json:"dataMappings,omitempty"`
	Variant         string                      `json:"variant,omitempty"`
	DisplayedFields []string                    `json:"displayedFields,omitempty"`
}

type DashboardAxis struct {
	Label string          `json:"label,omitempty"`
	Min   *DashboardBound `json:"min,omitempty"`
	Max   *DashboardBound `json:"max,omitempty"`
}

type DashboardAxes struct {
	XAxis *DashboardAxis `json:"xAxis,omitempty"`
	YAxis *DashboardAxis `json:"yAxis,omitempty"`
}

type DashboardColoring struct {
	ColorRules []DashboardColorRule `json:"colorRules,omitempty"`
}

type DashboardColorRule struct {
	ColorMode   string
	Comparator  string
	CustomColor map[string]any
	Color       string
	Field       string
	Value       any
}

func (r *DashboardColorRule) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if json.Unmarshal(data, &raw) != nil {
		return nil
	}
	decode := func(key string, dst any) {
		if value, ok := raw[key]; ok {
			_ = json.Unmarshal(value, dst)
		}
	}
	decode("colorMode", &r.ColorMode)
	decode("comparator", &r.Comparator)
	decode("field", &r.Field)
	decode("value", &r.Value)
	decode("color", &r.Color)
	if value, ok := raw["customColor"]; ok {
		_ = json.Unmarshal(value, &r.CustomColor)
	}
	return nil
}

// DashboardTableCfg configures table tiles.
type DashboardTableCfg struct {
	RowDensity          string                     `json:"rowDensity,omitempty"`
	EnableSparklines    bool                       `json:"enableSparklines,omitempty"`
	HiddenColumns       DashboardColumnPaths       `json:"hiddenColumns,omitempty"`
	ColumnTypeOverrides []DashboardColTypeOverride `json:"columnTypeOverrides,omitempty"`
	ColumnOrder         []string                   `json:"columnOrder,omitempty"`
	SortBy              DashboardSortSpec          `json:"sortBy,omitempty"`
}

type DashboardColumnPaths [][]string

func (paths *DashboardColumnPaths) UnmarshalJSON(data []byte) error {
	*paths = nil
	var entries []json.RawMessage
	if json.Unmarshal(data, &entries) != nil {
		return nil
	}
	decoded := make(DashboardColumnPaths, 0, len(entries))
	for _, entry := range entries {
		trimmed := bytes.TrimSpace(entry)
		if len(trimmed) == 0 {
			continue
		}
		if trimmed[0] == '"' {
			var column string
			if json.Unmarshal(entry, &column) == nil {
				decoded = append(decoded, []string{column})
			}
			continue
		}
		if trimmed[0] != '[' {
			continue
		}
		var rawPath []json.RawMessage
		if json.Unmarshal(entry, &rawPath) != nil {
			continue
		}
		path := make([]string, 0, len(rawPath))
		valid := true
		for _, part := range rawPath {
			part = bytes.TrimSpace(part)
			if len(part) == 0 || part[0] != '"' {
				valid = false
				break
			}
			var column string
			if json.Unmarshal(part, &column) != nil {
				valid = false
				break
			}
			path = append(path, column)
		}
		if valid {
			decoded = append(decoded, path)
		}
	}
	*paths = decoded
	return nil
}

func (t *DashboardTableCfg) UnmarshalJSON(data []byte) error {
	type plain DashboardTableCfg
	decodeLenient(data, (*plain)(t))
	var values map[string]json.RawMessage
	if json.Unmarshal(data, &values) != nil || values == nil {
		return nil
	}
	if value, ok := values["columnOrder"]; ok {
		var order DashboardStringList
		_ = json.Unmarshal(value, &order)
		t.ColumnOrder = append([]string(nil), order...)
	}
	if value, ok := values["sortBy"]; ok {
		_ = json.Unmarshal(value, &t.SortBy)
	}
	return nil
}

type DashboardSortSpec struct {
	Field     string `json:"field,omitempty"`
	Direction string `json:"direction,omitempty"`
}

func (s *DashboardSortSpec) UnmarshalJSON(data []byte) error {
	var raw struct {
		Field     string `json:"field"`
		Direction string `json:"direction"`
		Column    string `json:"column"`
		Order     string `json:"order"`
	}
	if json.Unmarshal(data, &raw) == nil {
		s.Field, s.Direction = raw.Field, raw.Direction
		if s.Field == "" {
			s.Field = raw.Column
		}
		if s.Direction == "" {
			s.Direction = raw.Order
		}
		return nil
	}
	var values []DashboardSortSpec
	if json.Unmarshal(data, &values) == nil && len(values) > 0 {
		*s = values[0]
	}
	return nil
}

// DashboardColTypeOverride overrides rendering of specific table columns.
type DashboardColTypeOverride struct {
	Fields []string `json:"fields,omitempty"`
	Value  string   `json:"value,omitempty"` // e.g. "markdown"
}

// DashboardThreshold groups color rules for one field.
type DashboardThreshold struct {
	Field     string                   `json:"field"`
	IsEnabled *bool                    `json:"isEnabled,omitempty"`
	Rules     []DashboardThresholdRule `json:"rules,omitempty"`
}

// Enabled reports whether the threshold is active (nil defaults to true).
func (t DashboardThreshold) Enabled() bool {
	return t.IsEnabled == nil || *t.IsEnabled
}

// DashboardThresholdRule is a single comparator rule in a threshold.
type DashboardThresholdRule struct {
	Color      DashboardColorSpec `json:"color,omitempty"`
	Comparator string             `json:"comparator"`
	Label      string             `json:"label,omitempty"`
	Value      any                `json:"value"`
}

type DashboardColorSpec map[string]string

func (color *DashboardColorSpec) UnmarshalJSON(data []byte) error {
	*color = nil
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil
	}
	if trimmed[0] == '"' {
		var value string
		if json.Unmarshal(trimmed, &value) == nil && value != "" {
			*color = DashboardColorSpec{"Default": value}
		}
		return nil
	}
	var values map[string]json.RawMessage
	if json.Unmarshal(trimmed, &values) != nil || values == nil {
		return nil
	}
	decoded := make(DashboardColorSpec)
	for key, raw := range values {
		value := bytes.TrimSpace(raw)
		if len(value) == 0 || value[0] != '"' {
			continue
		}
		var text string
		if json.Unmarshal(value, &text) == nil {
			decoded[key] = text
		}
	}
	if len(decoded) > 0 {
		*color = decoded
	}
	return nil
}

// DashboardUnitOverride formats a field with an explicit unit and precision.
type DashboardUnitOverride struct {
	Identifier   string `json:"identifier"`
	UnitCategory string `json:"unitCategory,omitempty"`
	BaseUnit     string `json:"baseUnit,omitempty"`
	DisplayUnit  string `json:"displayUnit,omitempty"`
	Decimals     *int   `json:"decimals,omitempty"`
	Suffix       string `json:"suffix,omitempty"`
}

// DashboardLayout places a tile on the 24-column dashboard grid.
type DashboardLayout struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

func (l *DashboardLayout) UnmarshalJSON(data []byte) error {
	*l = DashboardLayout{}
	var values map[string]json.RawMessage
	if json.Unmarshal(data, &values) != nil || values == nil {
		return nil
	}
	decode := func(key string) int {
		var value float64
		if json.Unmarshal(values[key], &value) != nil {
			return 0
		}
		return int(math.Round(value))
	}
	l.X = decode("x")
	l.Y = decode("y")
	l.W = decode("w")
	l.H = decode("h")
	return nil
}

func (q *DashboardBaseQuery) UnmarshalJSON(data []byte) error {
	type plain DashboardBaseQuery
	decodeLenient(data, (*plain)(q))
	return nil
}

func (s *DashboardQuerySettings) UnmarshalJSON(data []byte) error {
	type plain DashboardQuerySettings
	decodeLenient(data, (*plain)(s))
	return nil
}

func (s *DashboardVizSettings) UnmarshalJSON(data []byte) error {
	type plain DashboardVizSettings
	decodeLenient(data, (*plain)(s))
	return nil
}

func (s *DashboardSingleValueCfg) UnmarshalJSON(data []byte) error {
	type plain DashboardSingleValueCfg
	decodeLenient(data, (*plain)(s))
	return nil
}

func (s *DashboardChartCfg) UnmarshalJSON(data []byte) error {
	type plain DashboardChartCfg
	decodeLenient(data, (*plain)(s))
	return nil
}

func (s *DashboardBandChartSettings) UnmarshalJSON(data []byte) error {
	type plain DashboardBandChartSettings
	decodeLenient(data, (*plain)(s))
	return nil
}

func (s *DashboardCircleChartCfg) UnmarshalJSON(data []byte) error {
	type plain DashboardCircleChartCfg
	decodeLenient(data, (*plain)(s))
	return nil
}

func (s *DashboardCategoricalChartCfg) UnmarshalJSON(data []byte) error {
	type plain DashboardCategoricalChartCfg
	decodeLenient(data, (*plain)(s))
	return nil
}

func (s *DashboardTrend) UnmarshalJSON(data []byte) error {
	type plain DashboardTrend
	decodeLenient(data, (*plain)(s))
	return nil
}

func (s *DashboardSparklineSettings) UnmarshalJSON(data []byte) error {
	type plain DashboardSparklineSettings
	decodeLenient(data, (*plain)(s))
	return nil
}

func (m *DashboardChartFieldMapping) UnmarshalJSON(data []byte) error {
	type plain DashboardChartFieldMapping
	decodeLenient(data, (*plain)(m))
	return nil
}

func (b *DashboardBound) UnmarshalJSON(data []byte) error {
	type plain DashboardBound
	decodeLenient(data, (*plain)(b))
	return nil
}

func (l *DashboardLabel) UnmarshalJSON(data []byte) error {
	type plain DashboardLabel
	decodeLenient(data, (*plain)(l))
	return nil
}

func (l *DashboardLegend) UnmarshalJSON(data []byte) error {
	type plain DashboardLegend
	decodeLenient(data, (*plain)(l))
	return nil
}

func (h *DashboardHoneycomb) UnmarshalJSON(data []byte) error {
	type plain DashboardHoneycomb
	decodeLenient(data, (*plain)(h))
	return nil
}

func (m *DashboardHistogramMapping) UnmarshalJSON(data []byte) error {
	type plain DashboardHistogramMapping
	decodeLenient(data, (*plain)(m))
	return nil
}

func (h *DashboardHistogram) UnmarshalJSON(data []byte) error {
	type plain DashboardHistogram
	decodeLenient(data, (*plain)(h))
	return nil
}

func (a *DashboardAxis) UnmarshalJSON(data []byte) error {
	type plain DashboardAxis
	decodeLenient(data, (*plain)(a))
	return nil
}

func (a *DashboardAxes) UnmarshalJSON(data []byte) error {
	type plain DashboardAxes
	decodeLenient(data, (*plain)(a))
	return nil
}

func (c *DashboardColoring) UnmarshalJSON(data []byte) error {
	type plain DashboardColoring
	decodeLenient(data, (*plain)(c))
	return nil
}

func (o *DashboardColTypeOverride) UnmarshalJSON(data []byte) error {
	type plain DashboardColTypeOverride
	decodeLenient(data, (*plain)(o))
	return nil
}

func (t *DashboardThreshold) UnmarshalJSON(data []byte) error {
	type plain DashboardThreshold
	decodeLenient(data, (*plain)(t))
	return nil
}

func (r *DashboardThresholdRule) UnmarshalJSON(data []byte) error {
	type plain DashboardThresholdRule
	decodeLenient(data, (*plain)(r))
	return nil
}

func (u *DashboardUnitOverride) UnmarshalJSON(data []byte) error {
	type plain DashboardUnitOverride
	decodeLenient(data, (*plain)(u))
	return nil
}

// DashboardTileEntry pairs a tile with its ID and layout coordinates.
type DashboardTileEntry struct {
	ID     string
	Tile   DashboardTile
	Layout DashboardLayout
}

// ParseDashboardDoc decodes a raw dashboard document JSON payload.
func ParseDashboardDoc(raw []byte) (*DashboardDoc, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, fmt.Errorf("empty dashboard document")
	}
	var doc DashboardDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse dashboard JSON: %w", err)
	}
	if doc.Tiles == nil {
		doc.Tiles = map[string]DashboardTile{}
	}
	if doc.Layouts == nil {
		doc.Layouts = map[string]DashboardLayout{}
	}
	return &doc, nil
}

// DashboardDocVersionSupported reports whether a document version has been
// observed and supported by the viewer.
func DashboardDocVersionSupported(version int) bool {
	return version >= dashboardDocMinimumSupportedVersion && version <= DashboardDocSupportedVersion
}

// OrderedTiles returns all tiles sorted in natural reading order: top-to-bottom
// (y asc), left-to-right (x asc), then tile ID (numeric-aware).
func (d *DashboardDoc) OrderedTiles() []DashboardTileEntry {
	entries := make([]DashboardTileEntry, 0, len(d.Tiles))
	for id, tile := range d.Tiles {
		layout, ok := d.Layouts[id]
		if !ok {
			layout = DashboardLayout{X: 0, Y: math.MaxInt32, W: DashboardGridCols, H: 6}
		}
		if layout.W <= 0 {
			layout.W = DashboardGridCols
		}
		entries = append(entries, DashboardTileEntry{ID: id, Tile: tile, Layout: layout})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Layout.Y != entries[j].Layout.Y {
			return entries[i].Layout.Y < entries[j].Layout.Y
		}
		if entries[i].Layout.X != entries[j].Layout.X {
			return entries[i].Layout.X < entries[j].Layout.X
		}
		return compareTileID(entries[i].ID, entries[j].ID)
	})
	return entries
}

// QueryForTile returns a tile's executable DQL, composing a referenced base
// query only when the tile query is a continuation pipeline.
func (d *DashboardDoc) QueryForTile(tile DashboardTile) string {
	query := tile.Query
	if tile.BaseQueryKey == "" || !strings.HasPrefix(strings.TrimSpace(query), "|") {
		return query
	}
	bases := append(append([]DashboardBaseQuery(nil), d.BaseQueries...), d.Content.BaseQueries...)
	for _, base := range bases {
		if base.Key == tile.BaseQueryKey && strings.TrimSpace(base.Query) != "" {
			return strings.TrimSpace(base.Query) + "\n" + strings.TrimSpace(query)
		}
	}
	return query
}

func compareTileID(a, b string) bool {
	na, erra := strconv.Atoi(a)
	nb, errb := strconv.Atoi(b)
	if erra == nil && errb == nil {
		return na < nb
	}
	return a < b
}

// LayoutRows groups OrderedTiles into horizontal rows of tiles that share the
// same Y coordinate and do not overlap horizontally within the 24-column grid.
func (d *DashboardDoc) LayoutRows() [][]DashboardTileEntry {
	ordered := d.OrderedTiles()
	if len(ordered) == 0 {
		return nil
	}
	var rows [][]DashboardTileEntry
	var cur []DashboardTileEntry
	curY := 0
	curRight := 0
	for _, e := range ordered {
		sameBand := len(cur) > 0 && e.Layout.Y == curY && e.Layout.X >= curRight && e.Layout.X+e.Layout.W <= DashboardGridCols
		if sameBand {
			cur = append(cur, e)
			curRight = e.Layout.X + e.Layout.W
		} else {
			if len(cur) > 0 {
				rows = append(rows, cur)
			}
			cur = []DashboardTileEntry{e}
			curY = e.Layout.Y
			curRight = e.Layout.X + e.Layout.W
		}
	}
	if len(cur) > 0 {
		rows = append(rows, cur)
	}
	return rows
}
