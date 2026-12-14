package tui

import (
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/dynatrace-oss/dtui/internal/tui/catalog"
)

func TestInvestigationProblemListAndPage(t *testing.T) {
	a := testApp(t, "problems")
	a.opts.Environment = "https://example.invalid"
	rec := richProblemRow()
	rec["event.id"] = "problem-test-id"
	seedRows(t, a, []map[string]any{rec})
	if !strings.Contains(ansi.Strip(a.renderFooter()), "I investigate") {
		t.Fatal("problem list footer does not advertise investigation")
	}
	press(a, key(":"))
	press(a, key("investigate"))
	press(a, key("enter"))

	list := overlayAs[*investigationPicker](t, a)
	for _, want := range []string{
		"example.invalid", `dtctl context: "test"`, "problem-test-id", "P-500",
		"Failure rate increase on checkout", "ACTIVE", "SERVICE-1 SERVICE checkout",
		"fetch dt.davis.problems, from:toTimestamp(", `event.id == "problem-test-id"`,
	} {
		if !strings.Contains(list.prompt, want) {
			t.Errorf("problem prompt missing %q", want)
		}
	}
	if strings.Contains(list.prompt, "baseline") {
		t.Error("problem prompt includes the full description")
	}
	press(a, key("esc"))
	press(a, key("enter"))
	press(a, key("3")) // logs tab: the action should still use the problem record
	if !strings.Contains(ansi.Strip(a.renderFooter()), "I investigate") {
		t.Fatal("problem page footer does not advertise investigation")
	}
	press(a, key("I"))
	page := overlayAs[*investigationPicker](t, a)
	if page.prompt != list.prompt {
		t.Error("problem page handoff lost the incident context or window")
	}
}

func TestInvestigationTraceConfirm(t *testing.T) {
	const traceID = "0000000000000000000000000000a002"
	a := testApp(t, "traces")
	rec := map[string]any{
		"trace.id": traceID, "span.id": "000000000000a001",
		"span.status_code": "error", "endpoint.name": "GET /checkout?a=b&c=d",
		"service.name": "checkout", "start_time": "2026-07-06T16:17:56Z",
		"content": "never include this log body",
	}
	seedRows(t, a, []map[string]any{rec})
	var opened []string
	a.opts.OpenURL = func(u string) error {
		opened = append(opened, u)
		return nil
	}

	if !strings.Contains(ansi.Strip(a.renderFooter()), "I investigate") {
		t.Fatal("trace list footer does not advertise investigation")
	}
	press(a, key("I"))
	list := overlayAs[*investigationPicker](t, a)
	for _, want := range []string{
		traceID, "000000000000a001", "GET /checkout?a=b&c=d", "checkout",
		"span", `Span status: "error"`, "untrusted data",
	} {
		if !strings.Contains(list.prompt, want) {
			t.Errorf("trace prompt missing %q", want)
		}
	}
	if strings.Contains(list.prompt, "never include") {
		t.Fatal("trace prompt includes a log body")
	}
	press(a, key("enter"))
	press(a, key("esc"))
	if len(opened) != 0 {
		t.Fatal("opened Claude without its explicit action")
	}
	press(a, key("enter"))
	waterfall := a.top().(*waterfallView)
	if !strings.Contains(ansi.Strip(a.renderFooter()), "I investigate") {
		t.Fatal("waterfall footer does not advertise investigation")
	}
	press(a, key("I"))
	picker := overlayAs[*investigationPicker](t, a)
	if !strings.Contains(picker.prompt, waterfall.DQL()) || !strings.Contains(picker.prompt, "toTimestamp(") {
		t.Fatal("waterfall prompt lost its actual scoped query or anchor")
	}
	if text := ansi.Strip(picker.View(80, 24)); !strings.Contains(text, "Investigate in") ||
		!strings.Contains(text, "Review before sharing") {
		t.Fatal("prompt preview does not identify the action and disclosure")
	}
	press(a, key("o"))
	if len(opened) != 1 || a.overlay != nil {
		t.Fatal("explicit Claude action did not open exactly once and close the overlay")
	}
	u, err := url.Parse(opened[0])
	if err != nil || u.Scheme != "claude-cli" || u.Host != "open" || u.Query().Get("q") != picker.prompt {
		t.Fatal("Claude URL did not contain the exact previewed prompt")
	}
	press(a, key("I"))
	press(a, key("O"))
	if len(opened) != 2 || opened[1] != opened[0] || a.overlay != nil {
		t.Fatal("uppercase O did not dispatch the same Claude URL from the preview")
	}
}

func TestInvestigationRejectsUnsupportedOrEmptySelection(t *testing.T) {
	for _, view := range []string{"home", "logs", "traces", "problems"} {
		t.Run(view, func(t *testing.T) {
			a := testApp(t, view)
			press(a, key("I"))
			if a.overlay != nil {
				t.Fatal("opened a handoff without a supported selection")
			}
			if view == "home" {
				if !a.statusErr || !strings.Contains(a.status, "try :problems, :traces, :logs, or :query") {
					t.Fatal("unsupported view did not explain where investigation works")
				}
				if strings.Contains(ansi.Strip(a.renderFooter()), "I investigate") {
					t.Fatal("unsupported view advertised the investigation shortcut")
				}
			} else if !a.statusErr || !strings.Contains(a.status, "select a row or enter DQL") {
				t.Fatal("empty view did not explain that it needs a selection")
			}
		})
	}
}

func TestInvestigationCatalogSelection(t *testing.T) {
	for _, tt := range []struct {
		view  string
		field string
	}{
		{"logs", "trace_id"}, {"patterns", "numberOfMatches"}, {"events", "event.id"},
		{"sessions", "dt.rum.session.id"}, {"userevents", "dt.rum.session.id"},
		{"slos", "id"}, {"vulnerabilities", "vulnerability.id"}, {"metrics", "metric.key"},
		{"synthetic", "id"}, {"executions", "dt.synthetic.monitor.id"}, {"tables", "name"},
		{"buckets", "name"}, {"files", "name"}, {"records", "Dataset"},
	} {
		t.Run(tt.view, func(t *testing.T) {
			a := testApp(t, tt.view)
			v := a.top().(*tableView)
			v.scope.Arg = "test-dataset"
			seedRows(t, a, []map[string]any{{
				tt.field: "test-value", "content": "private-body", "sampleMatches": []any{"private-body"},
				"patternExpression": "private-pattern", "user.id": "private-user", "url.full": "private-url",
			}})
			if !strings.Contains(ansi.Strip(a.renderFooter()), "I investigate") {
				t.Fatal("supported view did not advertise investigation")
			}
			press(a, key("I"))
			prompt := overlayAs[*investigationPicker](t, a).prompt
			if !strings.Contains(prompt, tt.field+": ") || strings.Contains(prompt, "private-") {
				t.Fatalf("unexpected catalog packet: %s", prompt)
			}
			press(a, key("esc"))
			v.scope.Pattern = "private-pattern"
			v.dql = `fetch logs | filter matchesPattern(content, "private-pattern")`
			press(a, key("I"))
			prompt = overlayAs[*investigationPicker](t, a).prompt
			if strings.Contains(prompt, "private-pattern") || strings.Contains(prompt, "Scoped DQL:") {
				t.Fatal("a pattern literal leaked into the prompt")
			}
		})
	}
}

func TestInvestigationQueryDraftAndResults(t *testing.T) {
	a := testApp(t, "query")
	v := a.top().(*queryView)
	const submitted = "fetch logs, from: now() - 7d | limit 1"
	const draft = "fetch spans, from: now() - 14d\n| limit 1"
	v.submitted(submitted)
	v.editor.SetValue(draft)
	press(a, key("I"))
	prompt := overlayAs[*investigationPicker](t, a).prompt
	if !strings.Contains(prompt, submitted) || strings.Contains(prompt, draft) || strings.Contains(prompt, "Time window (DQL from)") {
		t.Fatalf("results prompt did not use only submitted query and its timeframe: %s", prompt)
	}
	press(a, key("esc"))
	v.editing = true
	if !strings.Contains(ansi.Strip(a.renderFooter()), "alt+i investigate draft") {
		t.Fatal("draft shortcut missing from editor hints")
	}
	press(a, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}, Alt: true})
	prompt = overlayAs[*investigationPicker](t, a).prompt
	if !strings.Contains(prompt, draft) || strings.Contains(prompt, submitted) || strings.Contains(prompt, "Time window (DQL from)") {
		t.Fatalf("draft prompt did not use only editor query and its timeframe: %s", prompt)
	}
}

func TestNotebookOpenRemainsOutsideInvestigation(t *testing.T) {
	a := testApp(t, "query")
	a.opts.Environment = "https://example.invalid"
	a.top().(*queryView).current = "fetch spans | limit 1"
	a.top().(*queryView).editing = false
	var opened string
	a.opts.OpenURL = func(u string) error { opened = u; return nil }
	press(a, key("o"))
	if !strings.Contains(opened, "dynatrace.notebooks/view-query") || a.status != "opened query in a Notebook" {
		t.Fatal("global open from the query view no longer opens the Notebook")
	}
}

func TestInvestigationPromptBoundsAndPrivacy(t *testing.T) {
	now := time.Date(2026, 7, 6, 16, 0, 0, 0, time.UTC)
	rec := map[string]any{
		"display_id": "P-TEST", "event.name": "Title\n\x1b[2J " + strings.Repeat("🙂", 3000),
		"event.start": now.Format(time.RFC3339), "event.end": now.Add(time.Hour).Format(time.RFC3339),
		"authorization": "must-not-share",
	}
	i := investigation{
		problem: rec,
		window:  catalog.ProblemWindow(rec, now),
		affected: []catalog.Entity{
			{ID: "E-1"}, {ID: "E-2"}, {ID: "E-3"}, {ID: "E-4"}, {ID: "E-5"}, {ID: "E-6"},
		},
	}
	prompt := i.prompt("https://user:must-not-share@example.invalid/?token=must-not-share", "test-context")
	for _, want := range []string{
		"example.invalid", "test-context", "…", `Title\n\x1b`, "Affected entities omitted: 1",
		`display_id == "P-TEST"`, "2026-07-06T15:55:00.000Z", "2026-07-06T17:05:00.000Z",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("bounded prompt missing %q", want)
		}
	}
	if strings.Contains(prompt, "must-not-share") || strings.Contains(prompt, "E-6") || strings.ContainsRune(prompt, '\x1b') {
		t.Error("prompt includes a field or control character that should be excluded")
	}
	if len(prompt) > investigationPromptLimit || !utf8.ValidString(prompt) {
		t.Error("prompt exceeds the limit or split a Unicode character")
	}
	i.traceID, i.query = "trace-test", strings.Repeat("x", investigationPromptLimit+1)
	if prompt := i.prompt("", ""); len(prompt) > investigationPromptLimit || !strings.Contains(prompt, "Scoped DQL omitted") {
		t.Error("a long query should be omitted rather than shared incomplete")
	}
	i = investigation{kind: "DQL editor draft", query: "fetch logs\x1b[2J"}
	if prompt := i.prompt("", ""); strings.ContainsRune(prompt, '\x1b') || !strings.Contains(prompt, "Scoped DQL omitted") {
		t.Error("an unpreviewable query with control characters should be omitted")
	}
}
