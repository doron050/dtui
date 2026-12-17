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

func TestInvestigationTargetExcludesUnsafeFolders(t *testing.T) {
	dir := t.TempDir()
	for _, tt := range []struct{ name, folder string }{
		{"UNC", `\\server\share`},
		{"network style", "//server/share"},
		{"parent segment", dir + string(filepath.Separator) + ".." + string(filepath.Separator) + "project"},
		{"invisible character", filepath.Join(dir, "project\u200b")},
		{"bidi control", filepath.Join(dir, "project\u202e")},
		{"terminal control", filepath.Join(dir, "project\x1b")},
		{"invalid UTF-8", filepath.Join(dir, "project\xff")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, target := range investigationTargets[:3] {
				if got, want := target.link("prompt", tt.folder), target.link("prompt", ""); got != want {
					t.Errorf("%s did not fall back to a prompt-only link", target.label)
				}
			}
		})
	}
}

func TestInvestigationTargetPickerFolderChoice(t *testing.T) {
	a := testApp(t, "logs")
	a.opts.LaunchDir = filepath.Join(t.TempDir(), "local project")
	seedRows(t, a, []map[string]any{{"trace_id": "test-trace"}})
	assertInvestigation(t, a, "test-trace")
	press(a, key("o"))
	frame := ansi.Strip(a.View())
	if !strings.Contains(frame, "local project") || !strings.Contains(frame, "f toggle folder") {
		t.Fatal("picker did not show the launch folder and how to omit it")
	}
	p := overlayAs[*investigationTargetPicker](t, a)
	press(a, key("f"))
	if frame := ansi.Strip(a.View()); !strings.Contains(frame, "Launch folder: not shared") || strings.Contains(frame, "local project") {
		t.Fatal("picker did not show prompt-only mode")
	}
	for i, target := range investigationTargets {
		if p.links[i] != target.link(target.taggedPrompt(p.preview.prompt), "") {
			t.Errorf("prompt-only mode did not remove the folder for %s", target.label)
		}
	}
	press(a, key("f"))
	for i, target := range investigationTargets {
		if p.links[i] != target.link(target.taggedPrompt(p.preview.prompt), a.opts.LaunchDir) {
			t.Errorf("folder toggle did not restore the expected link for %s", target.label)
		}
	}
}

func TestInvestigationTargetPickerPreference(t *testing.T) {
	for _, tt := range []struct{ preferred, selected, wantRoute, id, promptKey string }{
		{"unknown", "Claude Code", "claude-cli://open", "claude-code", "q"},
		{"claude-desktop", "Claude Desktop", "claude://code/new", "claude-desktop", "q"},
		{"codex", "Codex Desktop", "codex://new", "codex", "prompt"},
		{"cursor", "Cursor", "cursor://anysphere.cursor-deeplink/prompt", "cursor", "text"},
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
			for _, want := range []string{"1 · Claude Code", "2 · Claude Desktop", "3 · Codex Desktop", "4 · Cursor (no folder parameter)", "enter/1-4 review"} {
				if !strings.Contains(frame, want) {
					t.Errorf("picker did not show %q", want)
				}
			}
			p := overlayAs[*investigationTargetPicker](t, a)
			if len(opened) != 0 || investigationTargets[p.sel].label != tt.selected {
				t.Fatal("preference did not highlight the target without opening it")
			}
			press(a, key("enter"))
			review := overlayAs[*investigationPicker](t, a)
			tag := "--client-context dtui-investigate:" + tt.id
			if len(opened) != 0 || !strings.Contains(ansi.Strip(a.View()), tag) ||
				!strings.Contains(review.prompt, "dtctl query "+tag+" --context <context> <DQL>") {
				t.Fatal("selection must review the target-specific query command before opening")
			}
			press(a, key("enter"))
			if len(opened) != 1 || !strings.HasPrefix(opened[0], tt.wantRoute+"?") || a.status != "requested "+tt.selected || a.overlay != nil {
				t.Fatal("confirmed target did not dispatch exactly once")
			}
			u, err := url.Parse(opened[0])
			if err != nil || u.Query().Get(tt.promptKey) != review.prompt {
				t.Fatal("target did not get the exact reviewed prompt")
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
	review := overlayAs[*investigationPicker](t, a)
	width, height := a.width, a.height
	a.Update(tea.WindowSizeMsg{Width: 23, Height: height})
	if frame := ansi.Strip(a.View()); !strings.Contains(frame, "Resize to review") || strings.Contains(frame, "enter open") {
		t.Fatal("final review did not hide confirmation at an unsafe width")
	}
	press(a, key("enter"))
	if opened != "" || a.overlay != review {
		t.Fatal("final review allowed sharing at an unsafe width")
	}
	a.Update(tea.WindowSizeMsg{Width: width, Height: height})
	press(a, key("esc"))
	overlayAs[*investigationTargetPicker](t, a)
	if opened != "" {
		t.Fatal("canceling the review opened a target")
	}
	press(a, key("2"))
	press(a, key("enter"))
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
	if copied != p.prompt || !strings.Contains(copied, "query --client-context dtui-investigate:copy --context <context> <DQL>") || a.overlay != nil {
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
