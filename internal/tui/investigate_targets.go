package tui

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/dynatrace-oss/dtui/internal/tui/theme"
)

type investigationTarget struct {
	id, label, route, promptKey, folderKey, note string
	promptLimit, urlLimit                        int
}

var investigationTargets = [...]investigationTarget{
	{id: "claude-code", label: "Claude Code", route: "claude-cli://open", promptKey: "q", folderKey: "cwd", promptLimit: 5000},
	{id: "claude-desktop", label: "Claude Desktop", route: "claude://code/new", promptKey: "q", folderKey: "folder", promptLimit: 14000},
	{id: "codex", label: "Codex Desktop", route: "codex://new", promptKey: "prompt", folderKey: "path"},
	{id: "cursor", label: "Cursor", route: "cursor://anysphere.cursor-deeplink/prompt", promptKey: "text", note: "uses the active Cursor window", urlLimit: 10000},
}

func (t investigationTarget) link(prompt, dir string) string {
	if t.promptLimit > 0 && utf8.RuneCountInString(prompt) > t.promptLimit {
		return ""
	}
	params := url.Values{t.promptKey: {prompt}}
	if t.folderKey != "" && filepath.IsAbs(dir) {
		params.Set(t.folderKey, dir)
	}
	link := t.route + "?" + strings.ReplaceAll(params.Encode(), "+", "%20")
	if t.urlLimit > 0 && len(link) > t.urlLimit {
		return ""
	}
	return link
}

type investigationTargetPicker struct {
	preview *investigationPicker
	links   [len(investigationTargets)]string
	sel     int
}

func newInvestigationTargetPicker(preview *investigationPicker) *investigationTargetPicker {
	p := &investigationTargetPicker{preview: preview}
	opts := preview.app.opts
	for i, t := range investigationTargets {
		p.links[i] = t.link(preview.prompt, opts.LaunchDir)
		if t.id == opts.InvestigationTarget {
			p.sel = i
		}
	}
	return p
}

func (p *investigationTargetPicker) Hints() []keyHint {
	a := p.preview.app
	if p.preview.layout(a.width, a.bodyHeight()).page < 1 {
		return []keyHint{{"esc", "back"}}
	}
	hints := []keyHint{{"y", "copy prompt"}, {"esc", "back"}}
	if p.fits(a.width, a.bodyHeight()) {
		hints = append([]keyHint{{"enter/1-4", "open"}, {"j/k", "select"}}, hints...)
	}
	return hints
}

func (p *investigationTargetPicker) HandleKey(msg tea.KeyMsg) tea.Cmd {
	a := p.preview.app
	key := msg.String()
	switch key {
	case "esc", "o", "O":
		a.overlay = p.preview
		return nil
	case "y":
		return p.preview.HandleKey(msg)
	}
	if !p.fits(a.width, a.bodyHeight()) {
		return nil
	}
	moveSel(key, &p.sel, len(investigationTargets))
	sel := p.sel
	if idx, ok := digitIndex(key, len(investigationTargets)); ok {
		sel = idx
	} else if key != "enter" {
		return nil
	}
	target := investigationTargets[sel]
	link := p.links[sel]
	if link == "" {
		return statusErr("prompt too long for " + target.label + "; press y to copy")
	}
	if err := a.launchURL(link); err != nil {
		a.overlay = p.preview
		return statusErr("could not request " + target.label + "; press y to copy")
	}
	a.overlay = nil
	return status("requested " + target.label)
}

func (p *investigationTargetPicker) fits(width, height int) bool {
	return p.preview.layout(width, height).page > 0 && strings.Count(p.content(width), "\n") < height
}

func (p *investigationTargetPicker) content(width int) string {
	var b strings.Builder
	b.WriteString(theme.OverlayTitle.Render("Open investigation in…"))
	for i, t := range investigationTargets {
		line := fmt.Sprintf("%d · %s", i+1, t.label)
		if t.note != "" {
			line += " (" + t.note + ")"
		}
		if p.links[i] == "" {
			line += " — too long; y to copy"
		}
		if i == p.sel {
			line = theme.Selected.Render(ansi.Wrap("› "+line, width, ""))
		} else {
			line = ansi.Wrap("  "+line, width, "")
		}
		b.WriteByte('\n')
		b.WriteString(line)
	}
	return b.String()
}

func (p *investigationTargetPicker) View(width, height int) string {
	if !p.fits(width, height) {
		return ansi.Truncate("Resize to choose an agent", width, "…")
	}
	return p.content(width)
}
