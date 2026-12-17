package catalog

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// DashboardVariable defines one dashboard filter variable ($Key in DQL).
type DashboardVariable struct {
	Version      int            `json:"version"`
	Key          string         `json:"key"`
	DecodeErr    string         `json:"-"`
	Skip         bool           `json:"-"`
	Type         string         `json:"type"` // "query", "text", "csv", "code"
	Visible      *bool          `json:"visible,omitempty"`
	Editable     *bool          `json:"editable,omitempty"`
	Input        string         `json:"input"`
	Multiple     *bool          `json:"multiple,omitempty"`
	DefaultValue DashboardValue `json:"defaultValue,omitempty"`
}

func (v *DashboardVariable) UnmarshalJSON(data []byte) error {
	*v = DashboardVariable{}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(data, &values); err != nil {
		return err
	}
	if values == nil {
		v.Skip = true
		return nil
	}
	key, ok := values["key"]
	if !ok || decodeDashboardString(key, "key", &v.Key) != nil || v.Key == "" {
		v.Skip = true
		return nil
	}
	for _, field := range []struct {
		name string
		dst  *string
	}{
		{name: "type", dst: &v.Type},
		{name: "input", dst: &v.Input},
	} {
		if raw, ok := values[field.name]; ok {
			if err := decodeDashboardString(raw, field.name, field.dst); err != nil {
				v.setDecodeErr(err)
			}
		}
	}
	if raw, ok := values["multiple"]; ok {
		var multiple bool
		if err := decodeDashboardBool(raw, "multiple", &multiple); err != nil {
			v.setDecodeErr(err)
		} else {
			v.Multiple = &multiple
		}
	}
	if raw, ok := values["defaultValue"]; ok {
		if err := json.Unmarshal(raw, &v.DefaultValue); err != nil {
			v.setDecodeErr(fmt.Errorf("defaultValue: invalid value"))
		}
	}
	if raw, ok := values["version"]; ok {
		decodeLenientInto(raw, reflect.ValueOf(&v.Version).Elem(), "version", nil)
	}
	if raw, ok := values["visible"]; ok {
		decodeLenientInto(raw, reflect.ValueOf(&v.Visible).Elem(), "visible", nil)
	}
	if raw, ok := values["editable"]; ok {
		decodeLenientInto(raw, reflect.ValueOf(&v.Editable).Elem(), "editable", nil)
	}
	return nil
}

func (v *DashboardVariable) setDecodeErr(err error) {
	if v.DecodeErr == "" && err != nil {
		v.DecodeErr = err.Error()
	}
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

// CyclicVariables returns query variable keys that belong to a dependency cycle.
func CyclicVariables(vars []DashboardVariable) map[string]bool {
	known := make(map[string]bool, len(vars))
	deps := make(map[string][]string, len(vars))
	for _, v := range vars {
		known[v.Key] = true
	}
	for _, v := range vars {
		if v.Type == "query" {
			deps[v.Key] = VariableDeps(v.Input, known)
		}
	}

	state := make(map[string]uint8, len(vars))
	stack := make([]string, 0, len(vars))
	stackIndex := make(map[string]int, len(vars))
	cyclic := make(map[string]bool)
	var visit func(string)
	visit = func(key string) {
		state[key] = 1
		stackIndex[key] = len(stack)
		stack = append(stack, key)
		for _, dep := range deps[key] {
			switch state[dep] {
			case 0:
				visit(dep)
			case 1:
				for _, cycleKey := range stack[stackIndex[dep]:] {
					cyclic[cycleKey] = true
				}
			}
		}
		stack = stack[:len(stack)-1]
		delete(stackIndex, key)
		state[key] = 2
	}
	for _, v := range vars {
		if state[v.Key] == 0 {
			visit(v.Key)
		}
	}
	return cyclic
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
