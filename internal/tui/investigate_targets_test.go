package tui

import (
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestInvestigationTargetLinks(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "work tree café + #")
	const prompt = "Inspect café + # &?\nlimit 1"
	for i, tt := range []struct{ route, promptKey, folderKey string }{
		{"claude-cli://open", "q", "cwd"},
		{"claude://code/new", "q", "folder"},
		{"codex://new", "prompt", "path"},
		{"cursor://anysphere.cursor-deeplink/prompt", "text", ""},
	} {
		t.Run(tt.route, func(t *testing.T) {
			for _, workingDir := range []string{dir, "relative", ""} {
				link := investigationTargets[i].link(prompt, workingDir)
				u, err := url.Parse(link)
				if err != nil || !strings.HasPrefix(link, tt.route+"?") || strings.Contains(u.RawQuery, "+") || u.Fragment != "" {
					t.Fatalf("unexpected target URL %q (%v)", link, err)
				}
				query := u.Query()
				if query.Get(tt.promptKey) != prompt {
					t.Fatal("link did not preserve the exact prompt")
				}
				delete(query, tt.promptKey)
				if workingDir == dir && tt.folderKey != "" {
					if len(query) != 1 || query.Get(tt.folderKey) != dir {
						t.Fatalf("folder did not round trip: %v", query)
					}
				} else if len(query) != 0 {
					t.Fatalf("unexpected folder or other parameters: %v", query)
				}
			}
		})
	}
}

func TestInvestigationTargetLinkLimits(t *testing.T) {
	for i, chars := range []int{5000, 14000} {
		target := investigationTargets[i]
		prompt := strings.Repeat("é", chars)
		if target.link(prompt, "") == "" || target.link(prompt+"x", "") != "" {
			t.Errorf("%s did not enforce the prompt character limit", target.label)
		}
	}
	cursor := investigationTargets[3]
	remaining := 10000 - len("cursor://anysphere.cursor-deeplink/prompt?text=")
	prompt := strings.Repeat("\n", remaining/3) + strings.Repeat("x", remaining%3)
	if got := len(cursor.link(prompt, "")); got != 10000 || cursor.link(prompt+"x", "") != "" {
		t.Fatalf("Cursor did not enforce the encoded URL limit; exact-size link was %d bytes", got)
	}
}

func TestInvestigationTargetPickerPreference(t *testing.T) {
	for _, tt := range []struct{ preferred, selected, wantRoute string }{
		{"unknown", "Claude Code", "claude-cli://open"},
		{"claude-desktop", "Claude Desktop", "claude://code/new"},
		{"codex", "Codex Desktop", "codex://new"},
		{"cursor", "Cursor", "cursor://anysphere.cursor-deeplink/prompt"},
	} {
		t.Run(tt.preferred, func(t *testing.T) {
			a := testApp(t, "logs")
			a.opts.InvestigationTarget = tt.preferred
			seedRows(t, a, []map[string]any{{"trace_id": "test-trace"}})
			var opened []string
			a.opts.OpenURL = func(link string) error { opened = append(opened, link); return nil }
			assertInvestigation(t, a, "test-trace")
			press(a, key("o"))
			frame := ansi.Strip(a.View())
			for _, want := range []string{"1 · Claude Code", "2 · Claude Desktop", "3 · Codex Desktop", "4 · Cursor (uses the active Cursor window)", "enter/1-4 open"} {
				if !strings.Contains(frame, want) {
					t.Errorf("picker did not show %q", want)
				}
			}
			p := overlayAs[*investigationTargetPicker](t, a)
			if len(opened) != 0 || investigationTargets[p.sel].label != tt.selected {
				t.Fatal("preference did not highlight the target without opening it")
			}
			press(a, key("enter"))
			if len(opened) != 1 || !strings.HasPrefix(opened[0], tt.wantRoute+"?") || a.status != "requested "+tt.selected || a.overlay != nil {
				t.Fatal("confirmed target did not dispatch exactly once")
			}
		})
	}
}

func TestInvestigationTargetPickerBackAndNavigation(t *testing.T) {
	a := testApp(t, "logs")
	seedRows(t, a, []map[string]any{{"trace_id": "test-trace"}})
	assertInvestigation(t, a, "test-trace")
	preview := overlayAs[*investigationPicker](t, a)
	frame := a.View()
	var opened string
	a.opts.OpenURL = func(link string) error { opened = link; return nil }
	press(a, key("o"))
	press(a, tea.KeyMsg{Type: tea.KeyDown})
	press(a, key("tab"))
	press(a, key("x"))
	p := overlayAs[*investigationTargetPicker](t, a)
	if p.sel != 2 || opened != "" || !strings.Contains(ansi.Strip(a.View()), "› 3 · Codex Desktop") {
		t.Fatal("navigation did not highlight Codex or launched without confirmation")
	}
	press(a, key("esc"))
	if a.overlay != preview || a.View() != frame {
		t.Fatal("back did not restore the same preview")
	}
	press(a, key("o"))
	press(a, key("2"))
	if !strings.HasPrefix(opened, "claude://code/new?") {
		t.Fatal("target number did not open Claude Desktop")
	}
}

func TestInvestigationTargetPickerDisablesOversizeLink(t *testing.T) {
	a := testApp(t, "query")
	a.opts.InvestigationTarget = "cursor"
	a.top().(*queryView).editor.SetValue("fetch logs\n// " + strings.Repeat("界", 1300))
	press(a, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}, Alt: true})
	p := overlayAs[*investigationPicker](t, a)
	press(a, key("d"))
	a.opts.OpenURL = func(string) error { t.Error("opened a target for an oversized URL"); return nil }
	var copied string
	p.copyPrompt = func(s string) { copied = s }
	press(a, key("o"))
	if frame := ansi.Strip(a.View()); !strings.Contains(frame, "too long; y to copy") {
		t.Fatal("picker did not explain the disabled target")
	}
	for _, k := range []string{"4", "enter"} {
		press(a, key(k))
		overlayAs[*investigationTargetPicker](t, a)
		if !a.statusErr || a.status != "prompt too long for Cursor; press y to copy" {
			t.Fatal("oversized link did not offer copy fallback")
		}
	}
	press(a, key("y"))
	if copied != p.prompt || a.overlay != nil {
		t.Fatal("copy fallback did not preserve the full prompt")
	}
}

func TestInvestigationTargetPickerResizeBlocksSharing(t *testing.T) {
	for _, size := range [][2]int{{23, 24}, {80, 7}} {
		a := testApp(t, "logs")
		seedRows(t, a, []map[string]any{{"trace_id": "test-trace"}})
		assertInvestigation(t, a, "test-trace")
		preview := overlayAs[*investigationPicker](t, a)
		preview.copyPrompt = func(string) { t.Error("copied from an unreviewable prompt") }
		a.opts.OpenURL = func(string) error { t.Error("opened from an unreviewable prompt"); return nil }
		press(a, key("o"))
		p := overlayAs[*investigationTargetPicker](t, a)
		a.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		frame := ansi.Strip(a.View())
		if !strings.Contains(frame, "Resize to choose") || strings.Contains(frame, "enter/1-4") || strings.Contains(frame, "copy prompt") {
			t.Fatalf("unexpected resized picker frame:\n%s", frame)
		}
		for _, k := range []string{"enter", "3", "y"} {
			press(a, key(k))
		}
		if a.overlay != p {
			t.Fatal("resize should keep the picker open")
		}
		press(a, key("O"))
		if a.overlay != preview {
			t.Fatal("closing the picker should return to the preview")
		}
	}
}
