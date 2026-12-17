package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/dynatrace-oss/dtui/internal/tui/catalog"
)

func TestDashboardGalleryTypeDriftRendersWithoutPanicking(t *testing.T) {
	raw, err := os.ReadFile("testdata/dashboard-gallery.json")
	if err != nil {
		t.Fatal(err)
	}
	var gallery map[string]any
	if err := json.Unmarshal(raw, &gallery); err != nil {
		t.Fatal(err)
	}
	expectedTiles := len(gallery["tiles"].(map[string]any))
	replacements := []struct {
		label string
		value any
	}{
		{label: "integer", value: float64(1)},
		{label: "fractional", value: 216.578125},
		{label: "string", value: "x"},
		{label: "boolean", value: true},
		{label: "null", value: nil},
		{label: "array", value: []any{}},
		{label: "nested-array", value: []any{[]any{"a"}}},
		{label: "object", value: map[string]any{}},
		{label: "nested-object", value: map[string]any{"k": []any{float64(1)}}},
	}
	profiles := []struct {
		name string
		rows []map[string]any
	}{
		{name: "empty"},
		{name: "synthetic", rows: []map[string]any{{
			"value": 1, "count": 1, "name": "synthetic", "service": "synthetic",
			"requests": 1, "errors": 1, "timestamp": "2026-01-01T00:00:00Z",
		}}},
	}
	sizes := []struct {
		width  int
		height int
	}{
		{width: 160, height: 46},
		{width: 52, height: 18},
	}

	for _, replacement := range replacements {
		drifted := dashboardGalleryWithTypeDrift(t, raw, replacement.value)
		doc, err := catalog.ParseDashboardDoc(drifted)
		if err != nil {
			t.Fatalf("%s drift: ParseDashboardDoc: %v", replacement.label, err)
		}
		if len(doc.Tiles) != expectedTiles {
			t.Fatalf("%s drift: tile count = %d, want %d", replacement.label, len(doc.Tiles), expectedTiles)
		}
		for _, profile := range profiles {
			for _, size := range sizes {
				t.Run(fmt.Sprintf("%s/%s/%dx%d", replacement.label, profile.name, size.width, size.height), func(t *testing.T) {
					ds := &dataSource{
						sources: map[string]Source{
							"dashboard-doc": func(_ context.Context, _ catalog.Scope, id string) ([]map[string]any, error) {
								return []map[string]any{{"id": id, "name": "Synthetic drift", "content": string(drifted)}}, nil
							},
						},
						runFn: func(string) ([]map[string]any, error) {
							return profile.rows, nil
						},
					}
					v := newDashboardView(ds, "dashboard-synthetic-drift", "Synthetic drift", nil, catalog.DefaultTimeframe)
					v.Update(bodySizeMsg{width: size.width, height: size.height})
					driveCmd(v, v.Init())
					if v.doc == nil {
						t.Fatalf("dashboard document did not load: %v", v.docErr)
					}
					if len(v.tiles) != expectedTiles {
						t.Fatalf("render tile count = %d, want %d", len(v.tiles), expectedTiles)
					}
					for tileIndex := range v.tiles {
						v.focus = tileIndex
						v.zoomed = true
						driveCmd(v, v.scheduleVisibleTiles(nil))
						_ = v.View(size.width, size.height)
					}
					v.zoomed = false
					_ = v.View(size.width, size.height)
				})
			}
		}
	}
}

func dashboardGalleryWithTypeDrift(t *testing.T, raw []byte, replacement any) []byte {
	t.Helper()
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		t.Fatal(err)
	}
	for _, tileValue := range root["tiles"].(map[string]any) {
		tile := tileValue.(map[string]any)
		for field := range tile {
			tile[field] = replacement
		}
	}
	for id := range root["layouts"].(map[string]any) {
		root["layouts"].(map[string]any)[id] = replacement
	}
	variables := root["variables"].([]any)
	for index := range variables {
		variables[index] = replacement
	}
	root["settings"] = replacement
	drifted, err := json.Marshal(root)
	if err != nil {
		t.Fatal(err)
	}
	return drifted
}
