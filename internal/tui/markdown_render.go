package tui

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/lipgloss"
)

const maxMarkdownTokenRunes = 256

func renderGlamourMarkdown(text string, width int) (string, error) {
	text = shortenLongMarkdownTokens(text)
	style := "light"
	if lipgloss.HasDarkBackground() {
		style = "dark"
	}
	renderer, err := glamour.NewTermRenderer(
		glamour.WithStandardStyle(style),
		glamour.WithWordWrap(width),
	)
	if err != nil {
		return "", err
	}
	return renderer.Render(text)
}

func shortenLongMarkdownTokens(text string) string {
	var out strings.Builder
	out.Grow(len(text))
	tokenStart, tokenRunes := 0, 0
	for index, r := range text {
		if !unicode.IsSpace(r) {
			tokenRunes++
			continue
		}
		writeMarkdownToken(&out, text[tokenStart:index], tokenRunes)
		out.WriteRune(r)
		tokenStart = index + utf8.RuneLen(r)
		tokenRunes = 0
	}
	writeMarkdownToken(&out, text[tokenStart:], tokenRunes)
	return out.String()
}

func writeMarkdownToken(out *strings.Builder, token string, runes int) {
	if runes <= maxMarkdownTokenRunes {
		out.WriteString(token)
		return
	}
	end := 0
	for count := 0; count < maxMarkdownTokenRunes-1; count++ {
		_, size := utf8.DecodeRuneInString(token[end:])
		end += size
	}
	out.WriteString(token[:end])
	out.WriteRune('…')
}
