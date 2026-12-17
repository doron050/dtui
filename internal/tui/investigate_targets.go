package tui

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/dynatrace-oss/dtui/internal/tui/theme"
)

type investigationTarget struct {
	id, label, route, promptKey, folderKey, note string
	promptLimit, urlLimit                        int
}

const investigationClaudeDesktopID = "claude-desktop"

var investigationTargets = [...]investigationTarget{
	{id: "claude-code", label: "Claude Code", route: "claude-cli://open", promptKey: "q", folderKey: "cwd", promptLimit: 5000},
	{id: investigationClaudeDesktopID, label: "Claude Desktop", route: "claude://code/new", promptKey: "q", folderKey: "folder", promptLimit: 14000},
	{id: "codex", label: "Codex Desktop", route: "codex://new", promptKey: "prompt", folderKey: "path"},
	{id: "cursor", label: "Cursor", route: "cursor://anysphere.cursor-deeplink/prompt", promptKey: "text", note: "no folder parameter", urlLimit: 10000},
}

func (t investigationTarget) taggedPrompt(prompt string) string {
	return strings.Replace(prompt, investigationClientContextFlag+investigationCopyID, investigationClientContextFlag+t.id, 1)
}

func validInvestigationFolder(dir string) bool {
	if !filepath.IsAbs(dir) || !utf8.ValidString(dir) {
		return false
	}
	slashPath := strings.ReplaceAll(dir, `\`, "/")
	if strings.HasPrefix(slashPath, "//") {
		return false
	}
	for segment := range strings.SplitSeq(slashPath, "/") {
		if segment == ".." {
			return false
		}
	}
	return strings.IndexFunc(dir, func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) ||
			unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r) || unicode.Is(unicode.Variation_Selector, r) ||
			(r != ' ' && unicode.IsSpace(r))
	}) < 0
}

func (t investigationTarget) link(prompt, dir string) string {
	if t.promptLimit > 0 && utf8.RuneCountInString(prompt) > t.promptLimit {
		return ""
	}
	params := url.Values{t.promptKey: {prompt}}
	if t.folderKey != "" && validInvestigationFolder(dir) {
		params.Set(t.folderKey, dir)
	}
	link := t.route + "?" + strings.ReplaceAll(params.Encode(), "+", "%20")
	if t.urlLimit > 0 && len(link) > t.urlLimit {
		return ""
	}
	return link
}

type investigationTargetPicker struct {
	preview       *investigationPicker
	links         [len(investigationTargets)]string
	sel           int
	folder        string
	includeFolder bool
}

func newInvestigationTargetPicker(preview *investigationPicker) *investigationTargetPicker {
	p := &investigationTargetPicker{preview: preview}
	opts := preview.app.opts
	if validInvestigationFolder(opts.LaunchDir) {
		p.folder = opts.LaunchDir
		p.includeFolder = true
	}
	for i, t := range investigationTargets {
		if t.id == opts.InvestigationTarget {
			p.sel = i
		}
	}
	p.refreshLinks()
	return p
}

func (p *investigationTargetPicker) refreshLinks() {
	dir := ""
	if p.includeFolder {
		dir = p.folder
	}
	for i, t := range investigationTargets {
		p.links[i] = t.link(t.taggedPrompt(p.preview.prompt), dir)
	}
}

func (p *investigationTargetPicker) Hints() []keyHint {
	a := p.preview.app
	if p.preview.layout(a.width, a.bodyHeight()).page < 1 {
		return []keyHint{{"esc", "back"}}
	}
	hints := []keyHint{{"y", "copy prompt"}, {"esc", "back"}}
	if p.folder != "" {
		hints = append([]keyHint{{"f", "toggle folder"}}, hints...)
	}
	if p.fits(a.width, a.bodyHeight()) {
		hints = append([]keyHint{{"enter/1-4", "review"}, {"j/k", "select"}}, hints...)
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
	case "f":
		if p.folder != "" && p.preview.layout(a.width, a.bodyHeight()).page > 0 {
			p.includeFolder = !p.includeFolder
			p.refreshLinks()
		}
		return nil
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
	review := *p.preview
	review.prompt = target.taggedPrompt(review.prompt)
	review.metadata = target.taggedPrompt(review.metadata)
	review.scroll = scroller{}
	review.target = &investigationTargetReview{label: target.label, link: link, picker: p}
	a.overlay = &review
	return nil
}

type investigationTargetReview struct {
	label, link string
	picker      *investigationTargetPicker
}

func (r *investigationTargetReview) open() tea.Cmd {
	preview := r.picker.preview
	a := preview.app
	if err := a.launchURL(r.link); err != nil {
		a.overlay = preview
		return statusErr("could not request " + r.label + "; press y to copy")
	}
	a.overlay = nil
	return status("requested " + r.label)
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
	folder := "Launch folder: not shared"
	if p.includeFolder {
		folder = "Launch folder (Claude Code, Claude Desktop, Codex Desktop): " + p.folder
	}
	b.WriteByte('\n')
	b.WriteString(ansi.Hardwrap(folder, width, true))
	return b.String()
}

func (p *investigationTargetPicker) View(width, height int) string {
	if !p.fits(width, height) {
		return ansi.Truncate("Resize to choose an agent", width, "…")
	}
	return p.content(width)
}
