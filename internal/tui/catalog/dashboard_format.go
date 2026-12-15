package catalog

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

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
