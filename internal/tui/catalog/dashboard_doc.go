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
		if err := json.Unmarshal(value, &version); err == nil && !math.IsNaN(version) && !math.IsInf(version, 0) {
			rounded := math.Round(version)
			maxInt := int(^uint(0) >> 1)
			minInt := -maxInt - 1
			if rounded >= float64(minInt) && rounded < float64(maxInt) {
				d.Version = int(rounded)
			}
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
				if !variable.Skip {
					d.Variables = append(d.Variables, variable)
				}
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
		settings, err := decodeDashboardSettings(value)
		if err != nil {
			return err
		}
		d.Settings = settings
	}
	if value, ok := raw["baseQueries"]; ok {
		baseQueries, err := decodeDashboardBaseQueries(value, "baseQueries")
		if err != nil {
			return err
		}
		d.BaseQueries = baseQueries
	}
	if value, ok := raw["content"]; ok {
		content, err := decodeDashboardDocContent(value)
		if err != nil {
			return err
		}
		d.Content = content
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

func dashboardJSONKind(data []byte) string {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return "invalid"
	}
	switch trimmed[0] {
	case '{':
		return "object"
	case '[':
		return "array"
	case '"':
		return "string"
	case 't', 'f':
		return "boolean"
	case 'n':
		return "null"
	default:
		return "number"
	}
}

func dashboardWantError(path, want string, raw json.RawMessage) error {
	return fmt.Errorf("%s: want %s, got %s", path, want, dashboardJSONKind(raw))
}

func dashboardMissingError(path string) error {
	return fmt.Errorf("%s: missing", path)
}

func decodeDashboardString(raw json.RawMessage, path string, dst *string) error {
	if dashboardJSONKind(raw) != "string" {
		return dashboardWantError(path, "string", raw)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return dashboardWantError(path, "string", raw)
	}
	return nil
}

func decodeDashboardBool(raw json.RawMessage, path string, dst *bool) error {
	if dashboardJSONKind(raw) != "boolean" {
		return dashboardWantError(path, "boolean", raw)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return dashboardWantError(path, "boolean", raw)
	}
	return nil
}

func decodeDashboardFloat(raw json.RawMessage, path string, dst *float64) error {
	if dashboardJSONKind(raw) != "number" {
		return dashboardWantError(path, "number", raw)
	}
	if err := json.Unmarshal(raw, dst); err != nil || math.IsNaN(*dst) || math.IsInf(*dst, 0) {
		return dashboardWantError(path, "number", raw)
	}
	return nil
}

func decodeDashboardInt64(raw json.RawMessage, path string, dst *int64) error {
	var value float64
	if err := decodeDashboardFloat(raw, path, &value); err != nil {
		return fmt.Errorf("%s: want integer, got %s", path, dashboardJSONKind(raw))
	}
	if math.Trunc(value) != value || value < -math.Exp2(63) || value >= math.Exp2(63) {
		return fmt.Errorf("%s: want integer, got number", path)
	}
	*dst = int64(value)
	return nil
}

func decodeDashboardSettings(raw json.RawMessage) (DashboardSettings, error) {
	var settings DashboardSettings
	if dashboardJSONKind(raw) != "object" {
		return settings, dashboardWantError("settings", "object", raw)
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil {
		return settings, err
	}
	if value, ok := values["defaultTimeframe"]; ok {
		var timeframe DashboardDefaultTimeframe
		if err := decodeDashboardDefaultTimeframe(value, "settings.defaultTimeframe", &timeframe); err != nil {
			return settings, err
		}
		settings.DefaultTimeframe = &timeframe
	}
	if value, ok := values["defaultSegments"]; ok {
		if err := decodeDashboardSegmentsConfig(value, "settings.defaultSegments", &settings.DefaultSegments); err != nil {
			return settings, err
		}
	}
	return settings, nil
}

func decodeDashboardDefaultTimeframe(raw json.RawMessage, path string, dst *DashboardDefaultTimeframe) error {
	if dashboardJSONKind(raw) != "object" {
		return dashboardWantError(path, "object", raw)
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil {
		return err
	}
	if enabledRaw, ok := values["enabled"]; ok {
		if err := decodeDashboardBool(enabledRaw, path+".enabled", &dst.Enabled); err != nil {
			return err
		}
	} else if _, hasFrom := values["from"]; hasFrom {
		dst.Enabled = true
		if err := decodeDashboardTimeframeSpec(raw, path, &dst.Value); err != nil {
			return err
		}
		return validateDashboardTimeframe(dst.Value, path)
	} else if _, hasTo := values["to"]; hasTo {
		dst.Enabled = true
		if err := decodeDashboardTimeframeSpec(raw, path, &dst.Value); err != nil {
			return err
		}
		return validateDashboardTimeframe(dst.Value, path)
	} else {
		return dashboardMissingError(path + ".enabled")
	}
	if !dst.Enabled {
		return nil
	}
	value, ok := values["value"]
	if !ok {
		return dashboardMissingError(path + ".value")
	}
	if err := decodeDashboardTimeframeSpec(value, path+".value", &dst.Value); err != nil {
		return err
	}
	return validateDashboardTimeframe(dst.Value, path+".value")
}

func decodeDashboardTimeframeSpec(raw json.RawMessage, path string, dst *DashboardTimeframeSpec) error {
	if dashboardJSONKind(raw) != "object" {
		return dashboardWantError(path, "object", raw)
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil {
		return err
	}
	if value, ok := values["from"]; ok {
		if err := decodeDashboardString(value, path+".from", &dst.From); err != nil {
			return err
		}
	}
	if value, ok := values["to"]; ok {
		if err := decodeDashboardString(value, path+".to", &dst.To); err != nil {
			return err
		}
	}
	return nil
}

func validateDashboardTimeframe(spec DashboardTimeframeSpec, path string) error {
	if _, ok := ParseDashboardTimeframe(spec.From, spec.To, Now()); !ok {
		return fmt.Errorf("%s: invalid timeframe", path)
	}
	return nil
}

func decodeDashboardSegmentsConfig(raw json.RawMessage, path string, dst *DashboardSegmentsConfig) error {
	if dashboardJSONKind(raw) != "object" {
		return dashboardWantError(path, "object", raw)
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil {
		return err
	}
	enabledRaw, ok := values["enabled"]
	if !ok {
		return dashboardMissingError(path + ".enabled")
	}
	if err := decodeDashboardBool(enabledRaw, path+".enabled", &dst.Enabled); err != nil {
		return err
	}
	if !dst.Enabled {
		return nil
	}
	value, ok := values["value"]
	if !ok {
		return nil
	}
	segments, err := decodeDashboardSegmentRefs(value, path+".value")
	if err != nil {
		return err
	}
	dst.Value = segments
	return nil
}

func decodeDashboardTileSegments(raw json.RawMessage, path string, dst *DashboardTileSegments) error {
	if dashboardJSONKind(raw) != "object" {
		return dashboardWantError(path, "object", raw)
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil {
		return err
	}
	enabledRaw, hasEnabled := values["tileSegmentsEnabled"]
	if hasEnabled {
		if err := decodeDashboardBool(enabledRaw, path+".tileSegmentsEnabled", &dst.Enabled); err != nil {
			return err
		}
	} else {
		_, dst.Enabled = values["tileSegments"]
	}
	if !dst.Enabled {
		return nil
	}
	payload, ok := values["tileSegments"]
	if !ok {
		return nil
	}
	segments, err := decodeDashboardSegmentRefs(payload, path+".tileSegments")
	if err != nil {
		return err
	}
	dst.Value = segments
	return nil
}

func decodeDashboardSegmentRefs(raw json.RawMessage, path string) ([]DashboardSegmentRef, error) {
	if dashboardJSONKind(raw) != "array" {
		return nil, dashboardWantError(path, "array", raw)
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, err
	}
	segments := make([]DashboardSegmentRef, 0, len(entries))
	for i, entry := range entries {
		segmentPath := fmt.Sprintf("%s[%d]", path, i)
		var segment DashboardSegmentRef
		if err := decodeDashboardSegmentRef(entry, segmentPath, &segment); err != nil {
			return nil, err
		}
		segments = append(segments, segment)
	}
	return segments, nil
}

func decodeDashboardSegmentRef(raw json.RawMessage, path string, dst *DashboardSegmentRef) error {
	if dashboardJSONKind(raw) != "object" {
		return dashboardWantError(path, "object", raw)
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil {
		return err
	}
	id, ok := values["id"]
	if !ok {
		return dashboardMissingError(path + ".id")
	}
	if err := decodeDashboardString(id, path+".id", &dst.ID); err != nil {
		return err
	}
	if dst.ID == "" {
		return dashboardMissingError(path + ".id")
	}
	if variables, ok := values["variables"]; ok {
		if dashboardJSONKind(variables) != "array" {
			return dashboardWantError(path+".variables", "array", variables)
		}
		var entries []json.RawMessage
		if err := json.Unmarshal(variables, &entries); err != nil {
			return err
		}
		dst.Variables = make([]DashboardSegmentVariable, 0, len(entries))
		for i, entry := range entries {
			variablePath := fmt.Sprintf("%s.variables[%d]", path, i)
			variable, err := decodeDashboardSegmentVariable(entry, variablePath)
			if err != nil {
				return err
			}
			dst.Variables = append(dst.Variables, variable)
		}
	}
	return nil
}

func decodeDashboardSegmentVariable(raw json.RawMessage, path string) (DashboardSegmentVariable, error) {
	var variable DashboardSegmentVariable
	if dashboardJSONKind(raw) != "object" {
		return variable, dashboardWantError(path, "object", raw)
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil {
		return variable, err
	}
	name, ok := values["name"]
	if !ok {
		return variable, dashboardMissingError(path + ".name")
	}
	if err := decodeDashboardString(name, path+".name", &variable.Name); err != nil {
		return variable, err
	}
	if variable.Name == "" {
		return variable, dashboardMissingError(path + ".name")
	}
	valuesRaw, ok := values["values"]
	if !ok {
		return variable, dashboardMissingError(path + ".values")
	}
	switch dashboardJSONKind(valuesRaw) {
	case "string":
		var value string
		if err := decodeDashboardString(valuesRaw, path+".values", &value); err != nil {
			return variable, err
		}
		if value != "" {
			variable.Values = []string{value}
		}
	case "array":
		var entries []json.RawMessage
		if err := json.Unmarshal(valuesRaw, &entries); err != nil {
			return variable, err
		}
		variable.Values = make([]string, 0, len(entries))
		for i, entry := range entries {
			var value string
			if err := decodeDashboardString(entry, fmt.Sprintf("%s.values[%d]", path, i), &value); err != nil {
				return variable, err
			}
			variable.Values = append(variable.Values, value)
		}
	default:
		return variable, dashboardWantError(path+".values", "string or array", valuesRaw)
	}
	return variable, nil
}

func decodeDashboardQuerySettings(raw json.RawMessage, dst *DashboardQuerySettings) error {
	if dashboardJSONKind(raw) != "object" {
		return dashboardWantError("querySettings", "object", raw)
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil {
		return err
	}
	if value, ok := values["maxResultRecords"]; ok {
		if err := decodeDashboardInt64(value, "querySettings.maxResultRecords", &dst.MaxResultRecords); err != nil {
			return err
		}
	}
	if value, ok := values["defaultScanLimitGbytes"]; ok {
		if err := decodeDashboardFloat(value, "querySettings.defaultScanLimitGbytes", &dst.DefaultScanLimitGbytes); err != nil {
			return err
		}
	}
	return nil
}

func decodeDashboardTileTimeframe(raw json.RawMessage, path string, dst *DashboardTileTimeframe) error {
	if dashboardJSONKind(raw) != "object" {
		return dashboardWantError(path, "object", raw)
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil {
		return err
	}
	enabled := false
	hasEnabled := false
	if enabledRaw, ok := values["tileTimeframeEnabled"]; ok {
		hasEnabled = true
		if err := decodeDashboardBool(enabledRaw, path+".tileTimeframeEnabled", &enabled); err != nil {
			return err
		}
	}
	if !enabled && hasEnabled {
		return nil
	}
	if payload, ok := values["tileTimeframe"]; ok {
		if !hasEnabled {
			return nil
		}
		var spec DashboardTimeframeSpec
		if err := decodeDashboardTimeframeSpec(payload, path+".tileTimeframe", &spec); err != nil {
			return err
		}
		if err := validateDashboardTimeframe(spec, path+".tileTimeframe"); err != nil {
			return err
		}
		dst.From = spec.From
		dst.To = spec.To
		dst.Enabled = true
		return nil
	}
	if _, hasFrom := values["from"]; hasFrom {
		if err := decodeDashboardString(values["from"], path+".from", &dst.From); err != nil {
			return err
		}
	}
	if _, hasTo := values["to"]; hasTo {
		if err := decodeDashboardString(values["to"], path+".to", &dst.To); err != nil {
			return err
		}
	}
	dst.Enabled = dst.From != "" || dst.To != ""
	if enabled && !dst.Enabled {
		return dashboardMissingError(path + ".tileTimeframe")
	}
	if dst.Enabled {
		if err := validateDashboardTimeframe(DashboardTimeframeSpec{From: dst.From, To: dst.To}, path); err != nil {
			return err
		}
	}
	return nil
}

var dashboardJSONUnmarshalerType = reflect.TypeOf((*json.Unmarshaler)(nil)).Elem()

func decodeLenientInto(raw json.RawMessage, dst reflect.Value, path string, drops *[]string) {
	if !dst.IsValid() || !dst.CanSet() {
		return
	}
	decoded := reflect.New(dst.Type())
	if err := json.Unmarshal(raw, decoded.Interface()); err == nil {
		dst.Set(decoded.Elem())
		return
	}

	dst.Set(reflect.Zero(dst.Type()))
	targetType := dst.Type()
	structType := targetType
	pointer := false
	if targetType.Kind() == reflect.Pointer {
		structType = targetType.Elem()
		pointer = true
	}
	if structType.Kind() == reflect.Struct && !dashboardHasJSONUnmarshaler(targetType) {
		var fields map[string]json.RawMessage
		if dashboardJSONKind(raw) != "object" || json.Unmarshal(raw, &fields) != nil || fields == nil {
			recordDashboardSettingDrop(drops, path)
			return
		}
		value := reflect.New(structType).Elem()
		for index := 0; index < structType.NumField(); index++ {
			field := structType.Field(index)
			if field.PkgPath != "" {
				continue
			}
			tag, ok := field.Tag.Lookup("json")
			if !ok {
				continue
			}
			name, _, _ := strings.Cut(tag, ",")
			if name == "-" {
				continue
			}
			if name == "" {
				name = field.Name
			}
			fieldRaw, ok := fields[name]
			if !ok {
				continue
			}
			decodeLenientInto(fieldRaw, value.Field(index), joinDashboardPath(path, name), drops)
		}
		if pointer {
			dst.Set(value.Addr())
		} else {
			dst.Set(value)
		}
		return
	}
	if targetType.Kind() == reflect.Slice && !dashboardHasJSONUnmarshaler(targetType) {
		elementType := targetType.Elem()
		elementStruct := elementType
		if elementStruct.Kind() == reflect.Pointer {
			elementStruct = elementStruct.Elem()
		}
		if elementStruct.Kind() == reflect.Struct && !dashboardHasJSONUnmarshaler(elementType) {
			var elements []json.RawMessage
			if dashboardJSONKind(raw) != "array" || json.Unmarshal(raw, &elements) != nil {
				recordDashboardSettingDrop(drops, path)
				return
			}
			result := reflect.MakeSlice(targetType, 0, len(elements))
			for index, element := range elements {
				elementPath := fmt.Sprintf("%s[%d]", path, index)
				if dashboardJSONKind(element) != "object" {
					recordDashboardSettingDrop(drops, elementPath)
					continue
				}
				value := reflect.New(elementType).Elem()
				decodeLenientInto(element, value, elementPath, drops)
				result = reflect.Append(result, value)
			}
			dst.Set(result)
			return
		}
	}
	if err := json.Unmarshal(raw, decoded.Interface()); err != nil {
		recordDashboardSettingDrop(drops, path)
		return
	}
	dst.Set(decoded.Elem())
}

func dashboardHasJSONUnmarshaler(t reflect.Type) bool {
	if t.Implements(dashboardJSONUnmarshalerType) {
		return true
	}
	return t.Kind() != reflect.Pointer && reflect.PointerTo(t).Implements(dashboardJSONUnmarshalerType)
}

func joinDashboardPath(parent, child string) string {
	if parent == "" {
		return child
	}
	return parent + "." + child
}

func recordDashboardSettingDrop(drops *[]string, path string) {
	if drops != nil && path != "" {
		*drops = append(*drops, path)
	}
}

func decodeDashboardBaseQueries(raw json.RawMessage, path string) ([]DashboardBaseQuery, error) {
	if dashboardJSONKind(raw) != "array" {
		return nil, dashboardWantError(path, "array", raw)
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, err
	}
	queries := make([]DashboardBaseQuery, 0, len(entries))
	for i, entry := range entries {
		entryPath := fmt.Sprintf("%s[%d]", path, i)
		if dashboardJSONKind(entry) != "object" {
			return nil, dashboardWantError(entryPath, "object", entry)
		}
		var values map[string]json.RawMessage
		if err := json.Unmarshal(entry, &values); err != nil {
			return nil, err
		}
		var query DashboardBaseQuery
		for _, field := range []struct {
			name string
			dst  *string
		}{
			{name: "key", dst: &query.Key},
			{name: "query", dst: &query.Query},
		} {
			value, ok := values[field.name]
			if !ok {
				return nil, dashboardMissingError(entryPath + "." + field.name)
			}
			if err := decodeDashboardString(value, entryPath+"."+field.name, field.dst); err != nil {
				return nil, err
			}
		}
		queries = append(queries, query)
	}
	return queries, nil
}

func decodeDashboardDocContent(raw json.RawMessage) (DashboardDocContent, error) {
	var content DashboardDocContent
	if dashboardJSONNull(raw) {
		return content, nil
	}
	if dashboardJSONKind(raw) != "object" {
		return content, dashboardWantError("content", "object", raw)
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil {
		return content, err
	}
	if baseQueries, ok := values["baseQueries"]; ok {
		queries, err := decodeDashboardBaseQueries(baseQueries, "content.baseQueries")
		if err != nil {
			return content, err
		}
		content.BaseQueries = queries
	}
	return content, nil
}

type DashboardDocContent struct {
	BaseQueries []DashboardBaseQuery `json:"baseQueries,omitempty"`
}

// DashboardSettings carries optional dashboard-level settings.
type DashboardSettings struct {
	DefaultTimeframe *DashboardDefaultTimeframe `json:"defaultTimeframe,omitempty"`
	DefaultSegments  DashboardSegmentsConfig    `json:"defaultSegments,omitempty"`
}

func (s *DashboardSettings) UnmarshalJSON(data []byte) error {
	settings, err := decodeDashboardSettings(data)
	*s = settings
	return err
}

// DashboardTile is one tile on a dashboard ("data", "markdown", "code", "slo").
type DashboardTile struct {
	Type                  string                   `json:"type"`
	DecodeErr             string                   `json:"-"`
	SettingDrops          []string                 `json:"-"`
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
	*t = DashboardTile{}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(data, &values); err != nil || values == nil {
		return err
	}
	for _, field := range []struct {
		name string
		dst  *string
	}{
		{name: "type", dst: &t.Type},
		{name: "query", dst: &t.Query},
		{name: "input", dst: &t.Input},
		{name: "baseQueryKey", dst: &t.BaseQueryKey},
	} {
		if raw, ok := values[field.name]; ok {
			if err := decodeDashboardString(raw, field.name, field.dst); err != nil {
				t.setDecodeErr(err)
			}
		}
	}
	if raw, ok := values["querySettings"]; ok {
		if err := decodeDashboardQuerySettings(raw, &t.QuerySettings); err != nil {
			t.setDecodeErr(err)
		}
	}
	if raw, ok := values["timeframe"]; ok {
		var timeframe DashboardTileTimeframe
		if err := decodeDashboardTileTimeframe(raw, "timeframe", &timeframe); err != nil {
			t.setDecodeErr(err)
		} else {
			t.Timeframe = &timeframe
		}
	}
	if raw, ok := values["segments"]; ok {
		var segments DashboardTileSegments
		if err := decodeDashboardTileSegments(raw, "segments", &segments); err != nil {
			t.setDecodeErr(err)
		} else {
			t.Segments = segments
		}
	}
	for _, field := range []struct {
		name string
		dst  reflect.Value
	}{
		{name: "title", dst: reflect.ValueOf(&t.Title).Elem()},
		{name: "description", dst: reflect.ValueOf(&t.Description).Elem()},
		{name: "content", dst: reflect.ValueOf(&t.Content).Elem()},
		{name: "visualization", dst: reflect.ValueOf(&t.Visualization).Elem()},
		{name: "visualizationSettings", dst: reflect.ValueOf(&t.VisualizationSettings).Elem()},
		{name: "singleValue", dst: reflect.ValueOf(&t.SingleValue).Elem()},
	} {
		if raw, ok := values[field.name]; ok {
			decodeLenientInto(raw, field.dst, field.name, &t.SettingDrops)
		}
	}
	return nil
}

func (t *DashboardTile) setDecodeErr(err error) {
	if t.DecodeErr == "" && err != nil {
		t.DecodeErr = err.Error()
	}
}

// DashboardSegmentsConfig carries the optional dashboard-level segment set.
type DashboardSegmentsConfig struct {
	Enabled bool
	Value   []DashboardSegmentRef
}

func (s *DashboardSegmentsConfig) UnmarshalJSON(data []byte) error {
	*s = DashboardSegmentsConfig{}
	return decodeDashboardSegmentsConfig(data, "defaultSegments", s)
}

// DashboardTileSegments carries a tile-level segment selection.
type DashboardTileSegments struct {
	Enabled bool
	Value   []DashboardSegmentRef
}

func (s *DashboardTileSegments) UnmarshalJSON(data []byte) error {
	*s = DashboardTileSegments{}
	return decodeDashboardTileSegments(data, "segments", s)
}

// DashboardSegmentRef is a tolerant representation of a query filter segment.
type DashboardSegmentRef struct {
	ID        string
	Variables []DashboardSegmentVariable
}

func (s *DashboardSegmentRef) UnmarshalJSON(data []byte) error {
	*s = DashboardSegmentRef{}
	return decodeDashboardSegmentRef(data, "segment", s)
}

// DashboardSegmentVariable represents one binding in a dashboard segment.
type DashboardSegmentVariable struct {
	Name   string
	Values []string
}

func (v *DashboardSegmentVariable) UnmarshalJSON(data []byte) error {
	*v = DashboardSegmentVariable{}
	decoded, err := decodeDashboardSegmentVariable(data, "segment.variables")
	if err != nil {
		return err
	}
	*v = decoded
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
	Query string `json:"query"`
}

// DashboardQuerySettings holds per-tile DQL execution limits.
type DashboardQuerySettings struct {
	MaxResultRecords       int64   `json:"maxResultRecords,omitempty"`
	DefaultScanLimitGbytes float64 `json:"defaultScanLimitGbytes,omitempty"`
}

// DashboardVizSettings captures the subset of visualizationSettings used by
// terminal renderers.
type DashboardVizSettings struct {
	SingleValue     *DashboardSingleValueCfg  `json:"singleValue,omitempty"`
	ChartSettings   *DashboardChartCfg        `json:"chartSettings,omitempty"`
	Table           *DashboardTableCfg        `json:"table,omitempty"`
	Thresholds      []DashboardThreshold      `json:"thresholds,omitempty"`
	UnitsOverrides  []DashboardUnitOverride   `json:"unitsOverrides,omitempty"`
	DataMapping     *DashboardDataMapping     `json:"dataMapping,omitempty"`
	Coloring        *DashboardColoring        `json:"coloring,omitempty"`
	ValueBoundaries *DashboardValueBoundaries `json:"valueBoundaries,omitempty"`
	Label           *DashboardLabel           `json:"label,omitempty"`
	Legend          *DashboardLegend          `json:"legend,omitempty"`
	Honeycomb       *DashboardHoneycomb       `json:"honeycomb,omitempty"`
	Histogram       *DashboardHistogram       `json:"histogram,omitempty"`
	Axes            *DashboardAxes            `json:"axes,omitempty"`
	MapView         map[string]any            `json:"mapView,omitempty"`
}

// DashboardSingleValueCfg configures a singleValue tile.
type DashboardSingleValueCfg struct {
	ShowLabel            *bool                       `json:"showLabel,omitempty"`
	Label                string                      `json:"label,omitempty"`
	RecordField          string                      `json:"recordField,omitempty"`
	Autoscale            bool                        `json:"autoscale,omitempty"`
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
	decodeLenientInto(data, reflect.ValueOf(&decoded).Elem(), "dataMapping", nil)
	*m = DashboardDataMapping(decoded)
	var axes struct {
		X     string `json:"x"`
		Y     string `json:"y"`
		XAxis string `json:"xAxis"`
		YAxis string `json:"yAxis"`
	}
	decodeLenientInto(data, reflect.ValueOf(&axes).Elem(), "dataMapping", nil)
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
	decodeLenientInto(data, reflect.ValueOf((*plain)(b)).Elem(), "valueBoundaries", nil)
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
	EnableSparklines    bool                       `json:"enableSparklines,omitempty"`
	HiddenColumns       DashboardColumnPaths       `json:"hiddenColumns,omitempty"`
	ColumnTypeOverrides []DashboardColTypeOverride `json:"columnTypeOverrides,omitempty"`
	ColumnOrder         []string                   `json:"columnOrder,omitempty"`
	SortBy              DashboardSortSpec          `json:"sortBy,omitempty"`
}

func (t *DashboardTableCfg) UnmarshalJSON(data []byte) error {
	type plain DashboardTableCfg
	var decoded plain
	decodeLenientInto(data, reflect.ValueOf(&decoded).Elem(), "table", nil)
	*t = DashboardTableCfg(decoded)
	var values map[string]json.RawMessage
	if json.Unmarshal(data, &values) != nil || values == nil {
		return nil
	}
	if value, ok := values["columnOrder"]; ok {
		var order DashboardStringList
		if json.Unmarshal(value, &order) == nil {
			t.ColumnOrder = append([]string(nil), order...)
		}
	}
	if value, ok := values["sortBy"]; ok {
		_ = json.Unmarshal(value, &t.SortBy)
	}
	return nil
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
	if dashboardJSONKind(data) != "object" || json.Unmarshal(data, &values) != nil || values == nil {
		return nil
	}
	decode := func(key string) int {
		raw, ok := values[key]
		if !ok || dashboardJSONKind(raw) != "number" {
			return 0
		}
		var value float64
		if json.Unmarshal(raw, &value) != nil || math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value) > 10000 {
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
		layout = normalizeDashboardLayout(layout)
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

func normalizeDashboardLayout(layout DashboardLayout) DashboardLayout {
	layout.X = max(0, min(DashboardGridCols-1, layout.X))
	if layout.W <= 0 {
		layout.W = DashboardGridCols
	}
	layout.W = max(1, min(DashboardGridCols-layout.X, layout.W))
	if layout.Y < 0 {
		layout.Y = 0
	}
	if layout.H <= 0 {
		layout.H = 6
	}
	return layout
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
