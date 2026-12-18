package tui

import (
	"errors"
	"strings"
	"unicode"

	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/lipgloss"
)

const (
	maxMarkdownTokenRunes = 256
	maxMarkdownNesting    = 8
)

var errMarkdownTooComplex = errors.New("markdown too complex to render")

func renderGlamourMarkdown(text string, width int) (string, error) {
	if markdownTooComplex(text) {
		return "", errMarkdownTooComplex
	}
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

func markdownTooComplex(text string) bool {
	tokenRunes := 0
	for _, r := range text {
		if unicode.IsSpace(r) {
			tokenRunes = 0
			continue
		}
		tokenRunes++
		if tokenRunes > maxMarkdownTokenRunes {
			return true
		}
	}
	inFence := false
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if !inFence && markdownContainerDepth(line) > maxMarkdownNesting {
			return true
		}
	}
	return false
}

func markdownContainerDepth(line string) int {
	position, indentation := 0, 0
	for position < len(line) {
		switch line[position] {
		case ' ':
			indentation++
			position++
		case '\t':
			indentation += 4
			position++
		default:
			goto containers
		}
	}

containers:
	depth := indentation / 2
	for {
		for position < len(line) && (line[position] == ' ' || line[position] == '\t') {
			position++
		}
		if position >= len(line) {
			return depth
		}
		switch line[position] {
		case '>':
			depth++
			position++
			if position < len(line) && line[position] == ' ' {
				position++
			}
		case '-', '*', '+':
			if position+1 >= len(line) || (line[position+1] != ' ' && line[position+1] != '\t') {
				return depth
			}
			depth++
			position++
		default:
			if line[position] < '0' || line[position] > '9' {
				return depth
			}
			digitsStart := position
			for position < len(line) && line[position] >= '0' && line[position] <= '9' {
				position++
			}
			if position-digitsStart > 9 || position+1 >= len(line) ||
				(line[position] != '.' && line[position] != ')') ||
				(line[position+1] != ' ' && line[position+1] != '\t') {
				return depth
			}
			depth++
			position++
		}
	}
}
