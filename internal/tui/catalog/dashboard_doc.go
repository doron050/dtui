package catalog

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// DashboardWildcardToken is the sentinel Dynatrace persists in a variable's
// defaultValue to mean "all options selected" without colliding with a literal
// "*" option value.
const DashboardWildcardToken = "3420b2ac-f1cf-4b24-b62d-61ba1ba8ed05*"

// DashboardGridCols is the width of a Dynatrace dashboard layout grid.
const DashboardGridCols = 24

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

type DashboardDocContent struct {
	BaseQueries []DashboardBaseQuery `json:"baseQueries,omitempty"`
}

// DashboardSettings carries optional dashboard-level settings.
type DashboardSettings struct {
	DefaultTimeframe *DashboardDefaultTimeframe `json:"defaultTimeframe,omitempty"`
	DefaultSegments  DashboardSegmentsConfig    `json:"defaultSegments,omitempty"`
}

// DashboardDefaultTimeframe is the dashboard's optional default time window.
type DashboardDefaultTimeframe struct {
	Enabled bool                   `json:"enabled"`
	Value   DashboardTimeframeSpec `json:"value"`
}

// DashboardTimeframeSpec holds raw from/to strings ("now()-7d", RFC3339, …).
type DashboardTimeframeSpec struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// DashboardVariable defines one dashboard filter variable ($Key in DQL).
type DashboardVariable struct {
	Version      int            `json:"version"`
	Key          string         `json:"key"`
	Type         string         `json:"type"` // "query", "text", "csv", "code"
	Visible      *bool          `json:"visible,omitempty"`
	Editable     *bool          `json:"editable,omitempty"`
	Input        string         `json:"input"`
	Multiple     *bool          `json:"multiple,omitempty"`
	DefaultValue DashboardValue `json:"defaultValue,omitempty"`
}

// IsVisible reports whether the variable should be shown in the variables bar.
func (v DashboardVariable) IsVisible() bool {
	return v.Visible == nil || *v.Visible
}

// IsEditable reports whether the user may edit the variable.
func (v DashboardVariable) IsEditable() bool {
	return v.Editable == nil || *v.Editable
}

// IsMultiple reports whether the variable allows selecting multiple values.
func (v DashboardVariable) IsMultiple() bool {
	return v.Multiple != nil && *v.Multiple
}

// DashboardValue unmarshals a variable defaultValue that Dynatrace encodes as
// a single string, a string array, or null.
type DashboardValue []string

// UnmarshalJSON accepts a JSON string, array of strings, or null.
func (v *DashboardValue) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*v = nil
		return nil
	}
	if strings.HasPrefix(trimmed, "[") {
		var arr []string
		if err := json.Unmarshal(data, &arr); err != nil {
			// Tolerate arrays containing numbers/booleans.
			var raw []any
			if err2 := json.Unmarshal(data, &raw); err2 != nil {
				return err
			}
			arr = make([]string, 0, len(raw))
			for _, elem := range raw {
				if elem != nil {
					arr = append(arr, fmt.Sprintf("%v", elem))
				}
			}
		}
		*v = arr
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		var anyVal any
		if err2 := json.Unmarshal(data, &anyVal); err2 != nil {
			return err
		}
		if anyVal != nil {
			*v = []string{fmt.Sprintf("%v", anyVal)}
		}
		return nil
	}
	*v = []string{s}
	return nil
}

// IsWildcard reports whether the value slice holds Dynatrace's "all selected"
// wildcard sentinel.
func (v DashboardValue) IsWildcard() bool {
	return len(v) == 1 && v[0] == DashboardWildcardToken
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

// DashboardTileTimeframe accepts both the wrapped current format and legacy
// flat from/to values. A wrapped override is active only when explicitly enabled.
type DashboardTileTimeframe struct {
	From    string
	To      string
	Enabled bool
}

// UnmarshalJSON tolerates malformed values and the two persisted timeframe shapes.
func (t *DashboardTileTimeframe) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil || raw == nil {
		return nil
	}
	if wrapped, ok := raw["tileTimeframe"]; ok {
		var bounds DashboardTimeframeSpec
		if json.Unmarshal(wrapped, &bounds) == nil {
			t.From, t.To = bounds.From, bounds.To
		}
		var enabled bool
		if json.Unmarshal(raw["tileTimeframeEnabled"], &enabled) == nil {
			t.Enabled = enabled
		}
		return nil
	}
	var bounds DashboardTimeframeSpec
	if json.Unmarshal(data, &bounds) == nil {
		t.From, t.To, t.Enabled = bounds.From, bounds.To, bounds.From != "" || bounds.To != ""
	}
	return nil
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
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*m = DashboardDataMapping(decoded)
	var axes struct {
		X     string `json:"x"`
		Y     string `json:"y"`
		XAxis string `json:"xAxis"`
		YAxis string `json:"yAxis"`
	}
	if err := json.Unmarshal(data, &axes); err != nil {
		return err
	}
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
	HiddenColumns       [][]string                 `json:"hiddenColumns,omitempty"`
	LineWrapIDs         []string                   `json:"lineWrapIds,omitempty"`
	ColumnWidths        map[string]int             `json:"columnWidths,omitempty"`
	ColumnTypeOverrides []DashboardColTypeOverride `json:"columnTypeOverrides,omitempty"`
	ColumnOrder         []string                   `json:"columnOrder,omitempty"`
	SortBy              DashboardSortSpec          `json:"sortBy,omitempty"`
}

func (t *DashboardTableCfg) UnmarshalJSON(data []byte) error {
	type plain DashboardTableCfg
	var raw struct {
		*plain
		ColumnOrder DashboardStringList `json:"columnOrder"`
		SortBy      json.RawMessage     `json:"sortBy"`
	}
	raw.plain = (*plain)(t)
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	t.ColumnOrder = append([]string(nil), raw.ColumnOrder...)
	if len(raw.SortBy) > 0 {
		_ = json.Unmarshal(raw.SortBy, &t.SortBy)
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
	Color      map[string]string `json:"color,omitempty"`
	Comparator string            `json:"comparator"`
	Label      string            `json:"label,omitempty"`
	Value      any               `json:"value"`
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

// --- Timeframe helpers -------------------------------------------------------

var dashRelTimeRe = regexp.MustCompile(`^(?:(?:now\(\)|now))?([+-]?[0-9]+\s*[smhdwMy])?(?:@([hdwMy]))?$`)

// ParseDashboardTimeframe parses dashboard time expressions such as now()-7d,
// -1d@d, @d, or RFC3339 timestamps. Snapping is always performed in UTC.
func ParseDashboardTimeframe(from, to string, now time.Time) (Timeframe, bool) {
	from = strings.TrimSpace(from)
	to = strings.TrimSpace(to)
	if from == "" {
		return Timeframe{}, false
	}
	now = now.UTC()
	start, ok := parseDashboardInstant(from, now)
	if !ok {
		return Timeframe{}, false
	}
	toNow := to == "" || strings.EqualFold(to, "now") || strings.EqualFold(to, "now()")
	var end time.Time
	if !toNow {
		end, ok = parseDashboardInstant(to, now)
		if !ok {
			return Timeframe{}, false
		}
	}
	if toNow {
		if m := dashRelTimeRe.FindStringSubmatch(from); m != nil && m[1] != "" && m[2] == "" {
			offset := strings.ReplaceAll(m[1], " ", "")
			if strings.HasPrefix(offset, "-") {
				n, _ := strconv.Atoi(offset[1 : len(offset)-1])
				unit := offset[len(offset)-1:]
				switch unit {
				case "s", "m", "h", "d", "w":
					label := strconv.Itoa(n) + unit
					dur := dashboardDuration(n, unit)
					return Timeframe{Label: label, Dur: dur}, true
				}
			}
		}
	}
	return AbsoluteTimeframe(start, end, now), true
}

func parseDashboardInstant(expr string, now time.Time) (time.Time, bool) {
	if parsed, err := time.Parse(time.RFC3339, expr); err == nil {
		return parsed.UTC(), true
	}
	m := dashRelTimeRe.FindStringSubmatch(expr)
	if m == nil {
		return time.Time{}, false
	}
	out := now.UTC()
	offset := strings.ReplaceAll(m[1], " ", "")
	if offset != "" {
		sign := 1
		if offset[0] == '-' {
			sign = -1
			offset = offset[1:]
		} else if offset[0] == '+' {
			offset = offset[1:]
		}
		n, err := strconv.Atoi(offset[:len(offset)-1])
		if err != nil {
			return time.Time{}, false
		}
		unit := offset[len(offset)-1:]
		switch unit {
		case "s":
			out = out.Add(time.Duration(sign*n) * time.Second)
		case "m":
			out = out.Add(time.Duration(sign*n) * time.Minute)
		case "h":
			out = out.Add(time.Duration(sign*n) * time.Hour)
		case "d":
			out = out.AddDate(0, 0, sign*n)
		case "w":
			out = out.AddDate(0, 0, sign*n*7)
		case "M":
			out = out.AddDate(0, sign*n, 0)
		case "y":
			out = out.AddDate(sign*n, 0, 0)
		default:
			return time.Time{}, false
		}
	}
	if m[2] != "" {
		switch m[2] {
		case "h":
			out = time.Date(out.Year(), out.Month(), out.Day(), out.Hour(), 0, 0, 0, time.UTC)
		case "d":
			out = time.Date(out.Year(), out.Month(), out.Day(), 0, 0, 0, 0, time.UTC)
		case "w":
			day := (int(out.Weekday()) + 6) % 7
			out = time.Date(out.Year(), out.Month(), out.Day()-day, 0, 0, 0, 0, time.UTC)
		case "M":
			out = time.Date(out.Year(), out.Month(), 1, 0, 0, 0, 0, time.UTC)
		case "y":
			out = time.Date(out.Year(), time.January, 1, 0, 0, 0, 0, time.UTC)
		}
	}
	return out, true
}

func dashboardDuration(n int, unit string) time.Duration {
	switch unit {
	case "s":
		return time.Duration(n) * time.Second
	case "m":
		return time.Duration(n) * time.Minute
	case "h":
		return time.Duration(n) * time.Hour
	case "d":
		return time.Duration(n) * 24 * time.Hour
	case "w":
		return time.Duration(n) * 7 * 24 * time.Hour
	default:
		return 0
	}
}

// TimeframeBounds returns RFC3339 start and end timestamps suitable for
// DQLExecuteOptions.DefaultTimeframeStart / DefaultTimeframeEnd.
func TimeframeBounds(tf Timeframe, now time.Time) (start, end string) {
	now = now.UTC()
	if tf.Absolute() {
		start = tf.From.UTC().Format(time.RFC3339)
		if tf.To.IsZero() {
			end = now.Format(time.RFC3339)
		} else {
			end = tf.To.UTC().Format(time.RFC3339)
		}
		return start, end
	}
	dur := tf.Dur
	if dur <= 0 {
		dur = DefaultTimeframe.Dur
	}
	return now.Add(-dur).Format(time.RFC3339), now.Format(time.RFC3339)
}

// --- Variable dependency resolution & DQL substitution -----------------------

// DashboardVarValue is the current resolved value of one dashboard variable.
type DashboardVarValue struct {
	Values   []string
	Multiple bool
}

var varRefRe = regexp.MustCompile(`\$([A-Za-z_][A-Za-z0-9_]*)(?::(noquote|backtick|triplequote))?`)

// VariableDeps returns the distinct variable keys referenced by dql that exist
// in knownKeys.
func VariableDeps(dql string, knownKeys map[string]bool) []string {
	matches := varRefRe.FindAllStringSubmatch(dql, -1)
	seen := map[string]bool{}
	var deps []string
	for _, m := range matches {
		k := m[1]
		if knownKeys[k] && !seen[k] {
			seen[k] = true
			deps = append(deps, k)
		}
	}
	return deps
}

// SortVariablesByDeps orders variables so any variable referenced by another
// variable's input query is resolved first. Cycles fall back to document order.
func SortVariablesByDeps(vars []DashboardVariable) []DashboardVariable {
	if len(vars) <= 1 {
		return append([]DashboardVariable(nil), vars...)
	}
	known := make(map[string]bool, len(vars))
	byKey := make(map[string]DashboardVariable, len(vars))
	orderIdx := make(map[string]int, len(vars))
	for i, v := range vars {
		known[v.Key] = true
		byKey[v.Key] = v
		orderIdx[v.Key] = i
	}
	inDeg := make(map[string]int, len(vars))
	dependents := make(map[string][]string, len(vars))
	for _, v := range vars {
		if v.Type != "query" {
			continue
		}
		for _, dep := range VariableDeps(v.Input, known) {
			if dep == v.Key {
				continue
			}
			inDeg[v.Key]++
			dependents[dep] = append(dependents[dep], v.Key)
		}
	}
	var ready []string
	for _, v := range vars {
		if inDeg[v.Key] == 0 {
			ready = append(ready, v.Key)
		}
	}
	out := make([]DashboardVariable, 0, len(vars))
	placed := make(map[string]bool, len(vars))
	for len(ready) > 0 {
		sort.Slice(ready, func(i, j int) bool { return orderIdx[ready[i]] < orderIdx[ready[j]] })
		k := ready[0]
		ready = ready[1:]
		out = append(out, byKey[k])
		placed[k] = true
		for _, child := range dependents[k] {
			inDeg[child]--
			if inDeg[child] == 0 {
				ready = append(ready, child)
			}
		}
	}
	// Append any remaining cyclic variables in original order.
	for _, v := range vars {
		if !placed[v.Key] {
			out = append(out, v)
		}
	}
	return out
}

// ParseCSVOptions splits a CSV variable's input into trimmed non-empty options.
func ParseCSVOptions(input string) []string {
	parts := strings.Split(input, ",")
	seen := map[string]bool{}
	var out []string
	for _, p := range parts {
		s := strings.TrimSpace(p)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// ExtractVariableOptions extracts distinct option strings from a query
// variable's DQL result records. Handles both standard single-column rows and
// rows containing an array column (e.g. summarize + fieldsAdd values = ...).
func ExtractVariableOptions(records []map[string]any) []string {
	if len(records) == 0 {
		return nil
	}
	col := pickVariableColumn(records[0])
	if col == "" {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		out = append(out, s)
	}
	for _, rec := range records {
		v, ok := rec[col]
		if !ok || v == nil {
			continue
		}
		switch typed := v.(type) {
		case []any:
			for _, elem := range typed {
				if elem != nil {
					add(FormatValue(elem))
				}
			}
		case []string:
			for _, elem := range typed {
				add(elem)
			}
		default:
			add(FormatValue(v))
		}
	}
	return out
}

func pickVariableColumn(rec map[string]any) string {
	if len(rec) == 0 {
		return ""
	}
	if len(rec) == 1 {
		for k := range rec {
			return k
		}
	}
	for _, pref := range []string{"values", "value", "v", "name"} {
		if _, ok := rec[pref]; ok {
			return pref
		}
	}
	keys := make([]string, 0, len(rec))
	for k := range rec {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys[0]
}

// WithTimeframeVars returns a shallow copy of vars augmented with Dynatrace's
// built-in $dt_timeframe_from and $dt_timeframe_to variables (RFC3339 UTC).
func WithTimeframeVars(vars map[string]DashboardVarValue, start, end string) map[string]DashboardVarValue {
	out := make(map[string]DashboardVarValue, len(vars)+2)
	for k, v := range vars {
		out[k] = v
	}
	if start != "" {
		out["dt_timeframe_from"] = DashboardVarValue{Values: []string{start}}
	}
	if end != "" {
		out["dt_timeframe_to"] = DashboardVarValue{Values: []string{end}}
	}
	return out
}

// SubstituteVariables replaces $Key and $Key:modifier references in dql with
// their resolved DQL literals. Unknown $names are left untouched.
func SubstituteVariables(dql string, vars map[string]DashboardVarValue) string {
	if len(vars) == 0 || !strings.Contains(dql, "$") {
		return dql
	}
	return varRefRe.ReplaceAllStringFunc(dql, func(match string) string {
		sub := varRefRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		val, ok := vars[sub[1]]
		if !ok {
			return match
		}
		mod := ""
		if len(sub) >= 3 {
			mod = sub[2]
		}
		return formatVarLiteral(val, mod)
	})
}

func formatVarLiteral(v DashboardVarValue, mod string) string {
	if len(v.Values) == 0 {
		if v.Multiple {
			return "null"
		}
		return formatSingleVar("", mod)
	}
	if !v.Multiple {
		return formatSingleVar(v.Values[0], mod)
	}
	parts := make([]string, len(v.Values))
	for i, s := range v.Values {
		parts[i] = formatSingleVar(s, mod)
	}
	return strings.Join(parts, ", ")
}

func formatSingleVar(s, mod string) string {
	switch mod {
	case "noquote":
		return s
	case "backtick":
		return "`" + strings.ReplaceAll(s, "`", "\\`") + "`"
	case "triplequote":
		return `"""` + strings.ReplaceAll(s, `"""`, `\"\"\"`) + `"""`
	default:
		return strconv.Quote(s)
	}
}

// --- Visualization formatting helpers ----------------------------------------

// ParseTableColumnOrder extracts plain column names from Dynatrace's
// JSON-array-string columnOrder entries (e.g. `["Time"]` -> `Time`).
func ParseTableColumnOrder(raw []string) []string {
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		var arr []string
		if err := json.Unmarshal([]byte(entry), &arr); err == nil && len(arr) > 0 {
			out = append(out, strings.Join(arr, "."))
			continue
		}
		if entry != "" {
			out = append(out, entry)
		}
	}
	return out
}

// FormatDashboardNumber formats a numeric value using an optional Dynatrace
// unitsOverride entry.
func FormatDashboardNumber(val float64, uo *DashboardUnitOverride) string {
	if math.IsNaN(val) || math.IsInf(val, 0) {
		return "—"
	}
	if uo != nil {
		switch strings.ToLower(uo.BaseUnit) {
		case "nanosecond":
			return FormatNs(val)
		case "microsecond":
			return FormatNs(val * 1e3)
		case "millisecond":
			return FormatNs(val * 1e6)
		case "second":
			return FormatNs(val * 1e9)
		case "byte":
			return FormatBytes(int64(math.Round(val)))
		case "kibibyte", "kilobyte":
			return FormatBytes(int64(math.Round(val * 1024)))
		case "mebibyte", "megabyte":
			return FormatBytes(int64(math.Round(val * 1024 * 1024)))
		case "gibibyte", "gigabyte":
			return FormatBytes(int64(math.Round(val * 1024 * 1024 * 1024)))
		case "percent":
			dec := 1
			if uo.Decimals != nil && *uo.Decimals >= 0 {
				dec = *uo.Decimals
			}
			return strconv.FormatFloat(val, 'f', dec, 64) + "%"
		}
		if uo.Decimals != nil && *uo.Decimals >= 0 {
			s := strconv.FormatFloat(val, 'f', *uo.Decimals, 64)
			if uo.Suffix != "" {
				return s + " " + uo.Suffix
			}
			return s
		}
		if uo.Suffix != "" {
			return FormatValue(val) + " " + uo.Suffix
		}
	}
	if val == math.Trunc(val) && math.Abs(val) < 1e15 {
		return strconv.FormatInt(int64(val), 10)
	}
	return FormatValue(val)
}

// EvalThreshold evaluates a list of Dynatrace threshold rules against val and
// returns a theme class ("crit", "err", "warn", "ok", "accent") when a rule
// matches.
func EvalThreshold(val any, rules []DashboardThresholdRule) (string, bool) {
	if val == nil || len(rules) == 0 {
		return "", false
	}
	numVal, isNum := toFloat(val)
	strVal := strings.TrimSpace(FormatValue(val))
	for _, r := range rules {
		if matchThresholdRule(numVal, isNum, strVal, r) {
			return thresholdClass(r.Color["Default"]), true
		}
	}
	return "", false
}

func matchThresholdRule(numVal float64, isNum bool, strVal string, r DashboardThresholdRule) bool {
	rNum, rIsNum := toFloat(r.Value)
	if isNum && rIsNum {
		switch r.Comparator {
		case "=", "==":
			return numVal == rNum
		case "!=":
			return numVal != rNum
		case ">":
			return numVal > rNum
		case ">=", "≥":
			return numVal >= rNum
		case "<":
			return numVal < rNum
		case "<=", "≤":
			return numVal <= rNum
		}
		return false
	}
	rStr := strings.TrimSpace(FormatValue(r.Value))
	switch r.Comparator {
	case "=", "==":
		return strings.EqualFold(strVal, rStr)
	case "!=":
		return !strings.EqualFold(strVal, rStr)
	}
	return false
}

func thresholdClass(colorSpec string) string {
	low := strings.ToLower(colorSpec)
	switch {
	case strings.Contains(low, "emergency"), strings.Contains(low, "critical"), strings.Contains(low, "#9033a3"):
		return "crit"
	case strings.Contains(low, "high"), strings.Contains(low, "error"), strings.Contains(low, "red"),
		strings.Contains(low, "#cd3741"), strings.Contains(low, "#ae132d"), strings.Contains(low, "#c62238"):
		return "err"
	case strings.Contains(low, "medium"), strings.Contains(low, "warn"), strings.Contains(low, "orange"),
		strings.Contains(low, "yellow"), strings.Contains(low, "#d56b1a"), strings.Contains(low, "#fd8232"):
		return "warn"
	case strings.Contains(low, "green"), strings.Contains(low, "ok"), strings.Contains(low, "good"),
		strings.Contains(low, "#2a7453"), strings.Contains(low, "#4ea32a"):
		return "ok"
	default:
		return "accent"
	}
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	default:
		return 0, false
	}
}
