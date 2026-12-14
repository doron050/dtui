package tui

import (
	"context"
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/Dynatrace/dtctl/pkg/exec"

	"github.com/dynatrace-oss/dtui/internal/tui/catalog"
)

func dashboardGalleryApp(t *testing.T) *app {
	t.Helper()
	raw, err := os.ReadFile("testdata/dashboard-gallery.json")
	if err != nil {
		t.Fatal(err)
	}
	a := testApp(t, "dashboards")
	a.opts.Environment = "https://synthetic.example.invalid"
	a.ds.sources = map[string]Source{
		"dashboard-doc": func(_ context.Context, _ catalog.Scope, id string) ([]map[string]any, error) {
			return []map[string]any{{"id": id, "name": "Synthetic gallery", "content": string(raw)}}, nil
		},
	}
	a.ds.runFn = dashboardGalleryRun
	seedRows(t, a, []map[string]any{{
		"id": "dashboard-synthetic-001", "name": "Synthetic gallery", "type": "dashboard", "shared": false,
	}})
	return a
}

func pressGallery(a *app, msg tea.KeyMsg) {
	_, cmd := a.Update(msg)
	driveGalleryAppCmd(a, cmd)
}

func TestDashboardGallerySnapshots(t *testing.T) {
	pinSnapshotClock(t)
	a := dashboardGalleryApp(t)
	v := openGalleryInApp(t, a)

	assertSnapshots(t, "dashboard-gallery-grid-top", a)
	pressGallery(a, key("G"))
	assertSnapshots(t, "dashboard-gallery-grid-end", a)

	v.focus = 1
	pressGallery(a, key("enter"))
	assertSnapshots(t, "dashboard-gallery-zoom", a)
	pressGallery(a, key("esc"))
	pressGallery(a, key("v"))
	assertSnapshots(t, "dashboard-gallery-picker", a)
	pressGallery(a, key("esc"))

	v.focus = 1
	pressGallery(a, tea.KeyMsg{Type: tea.KeyCtrlQ})
	assertSnapshots(t, "dashboard-gallery-dql", a)

	gallery := dashboardGalleryView(t)
	for i, entry := range gallery.doc.OrderedTiles() {
		if dashboardGallerySlugs[i] == "loading" {
			gallery.tiles[i].loading = true
			gallery.tiles[i].hasLoaded = false
		}
		gallery.focus = i
		gallery.zoomed = true
		gallery.zoomScroll = 0
		assertSnapshot(t, "dashboard-tile-"+dashboardGallerySlugs[i]+"-zoom-100x30",
			ansi.Strip(gallery.View(100, 30)))
		gallery.zoomed = false
		layout := entry.Layout
		if layout.W <= 0 {
			layout.W = 24
		}
		cardW := max(1, layout.W*160/24)
		assertSnapshot(t, "dashboard-tile-"+dashboardGallerySlugs[i]+"-grid-160x50",
			ansi.Strip(gallery.renderTileCard(i, cardW, false)))
	}
}

func TestDashboardGalleryModelFlowAndReadOnlyBrowserHandoff(t *testing.T) {
	pinSnapshotClock(t)
	a := dashboardGalleryApp(t)
	var queries []string
	a.ds.runFn = func(dql string) ([]map[string]any, error) {
		queries = append(queries, dql)
		return dashboardGalleryRun(dql)
	}
	v := openGalleryInApp(t, a)
	pressGallery(a, key("l"))
	if v.focus != 1 {
		t.Fatalf("l focus = %d, want 1", v.focus)
	}
	pressGallery(a, key("j"))
	if v.focus != 2 {
		t.Fatalf("j focus = %d, want 2", v.focus)
	}
	pressGallery(a, key("k"))
	pressGallery(a, key("h"))
	if v.focus != 0 {
		t.Fatalf("k/h focus = %d, want 0", v.focus)
	}
	pressGallery(a, key("enter"))
	if !v.zoomed {
		t.Fatal("enter did not zoom the focused tile")
	}
	pressGallery(a, key("esc"))
	if v.zoomed {
		t.Fatal("escape did not return from zoom")
	}
	tileQuery := func() string {
		for i := len(queries) - 1; i >= 0; i-- {
			if strings.Contains(queries[i], "tile == \"variable-modifiers\"") {
				return queries[i]
			}
		}
		return ""
	}
	initial := tileQuery()
	for _, want := range []string{
		`service == "checkout"`,
		`array("synthetic", "staging")`,
		`"""timeout"""`,
		"`service.name`",
		"| limit 10",
	} {
		if !strings.Contains(initial, want) {
			t.Errorf("initial tile query missing %q:\n%s", want, initial)
		}
	}
	from, to := catalog.TimeframeBounds(v.tf, catalog.Now())
	for _, want := range []string{from, to} {
		if !strings.Contains(initial, want) {
			t.Errorf("initial tile query missing timeframe bound %q:\n%s", want, initial)
		}
	}

	selectVariable := func(name string) *dashVarState {
		vars := v.editableVisibleVars()
		idx := -1
		for i, state := range vars {
			if state.def.Key == name {
				idx = i
				break
			}
		}
		if idx < 0 {
			t.Fatalf("editable variable %q not found", name)
		}
		pressGallery(a, key("v"))
		for i := 0; i < idx; i++ {
			pressGallery(a, key("j"))
		}
		pressGallery(a, key("enter"))
		return vars[idx]
	}

	selectVariable("Service")
	pressGallery(a, key("j"))
	pressGallery(a, key("enter"))
	if got := tileQuery(); !strings.Contains(got, `service == "payments"`) {
		t.Errorf("query variable change was not substituted:\n%s", got)
	}

	selectVariable("Environment")
	pressGallery(a, key("a"))
	pressGallery(a, key("j"))
	pressGallery(a, key(" "))
	pressGallery(a, key("enter"))
	if got := tileQuery(); !strings.Contains(got, `array("staging")`) {
		t.Errorf("multi-value CSV variable change was not substituted:\n%s", got)
	}

	beforeTimeframe := len(queries)
	pressGallery(a, key("t"))
	pressGallery(a, key("1"))
	if a.tf.Label != "30m" {
		t.Fatalf("global timeframe = %q, want 30m", a.tf.Label)
	}
	if len(queries) <= beforeTimeframe {
		t.Fatal("global timeframe change did not re-query dashboard tiles")
	}
	afterTimeframe := tileQuery()
	from, to = catalog.TimeframeBounds(a.tf, catalog.Now())
	for _, want := range []string{from, to} {
		if !strings.Contains(afterTimeframe, want) {
			t.Errorf("global timeframe query missing %q:\n%s", want, afterTimeframe)
		}
	}

	var opened []string
	a.opts.OpenURL = func(url string) error {
		opened = append(opened, url)
		return nil
	}
	pressGallery(a, key("o"))
	if len(opened) != 1 || !strings.Contains(opened[0], "/ui/apps/dynatrace.dashboards/dashboard/dashboard-synthetic-001") {
		t.Fatalf("browser handoff URLs = %v", opened)
	}
	for _, forbidden := range []string{"delete", "update", "edit"} {
		if strings.Contains(strings.ToLower(opened[0]), forbidden) {
			t.Errorf("browser handoff contains mutation route %q: %s", forbidden, opened[0])
		}
	}
	pressGallery(a, key("esc"))
	if _, ok := a.top().(*tableView); !ok {
		t.Fatalf("escape returned to %T, want dashboard list", a.top())
	}
}

func TestDashboardCtrlQCarriesTileSegments(t *testing.T) {
	a := dashboardGalleryApp(t)
	a.ds.segments = []exec.FilterSegmentRef{{ID: "segment-synthetic-global"}}
	v := openGalleryInApp(t, a)
	v.focus = mustTileIndex(t, v.doc, "43")
	segments := append([]exec.FilterSegmentRef(nil), v.tiles[v.focus].segments...)
	if len(segments) != 2 || segments[0].ID != "segment-synthetic-global" ||
		segments[1].ID != "segment-synthetic-tile" {
		t.Fatalf("tile segments = %+v, want global + tile override", segments)
	}

	pressGallery(a, tea.KeyMsg{Type: tea.KeyCtrlQ})
	qv, ok := a.top().(*queryView)
	if !ok {
		t.Fatalf("ctrl+q opened %T, want queryView", a.top())
	}
	if !qv.segmentsSet || len(qv.results.queryOptions.segments) != 2 {
		t.Fatalf("query view segment options = %+v", qv.results.queryOptions)
	}
	pressGallery(a, key("enter"))
	if got := qv.DQL(); !strings.Contains(got, `tile == "segments-override"`) || strings.Contains(got, "-S ") {
		t.Errorf("revealed DQL = %q, want raw tile DQL", got)
	}
	echo := qv.Echo()
	if !strings.Contains(echo, "-S segment-synthetic-global") ||
		!strings.Contains(echo, "-S segment-synthetic-tile") {
		t.Errorf("revealed query echo omits tile segments: %q", echo)
	}
}
