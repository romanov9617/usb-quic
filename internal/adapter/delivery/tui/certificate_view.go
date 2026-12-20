package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

const (
	fieldLabelWidth = 20
	reviewFrame     = 7
)

func (manager *certManager) view(width, height int, working bool) string {
	inner := width - gutter
	text := manager.lang.Text
	title := fmt.Sprintf(" USB / QUIC   %s    %s", strings.ToUpper(text(manager.role)), text("Certificates"))
	lines := make([]string, 0, height)
	lines = append(lines, bar(title, true, inner), "")

	switch {
	case manager.fields == nil:
		lines = append(lines, manager.menu(inner)...)
	case manager.review:
		lines = append(lines, manager.preview(width, height, working)...)
	default:
		lines = append(lines, manager.form(inner)...)
	}

	for index, line := range lines {
		lines[index] = "  " + lipgloss.NewStyle().MaxWidth(inner).Render(line)
	}

	return strings.Join(lines, "\n")
}

func (manager *certManager) menu(width int) []string {
	const extra = 5

	ops := operations(manager.role)
	lines := make([]string, 0, len(ops)+extra)
	lines = append(lines, label(muted, manager.lang.Text("Service directory")+": "+clean(manager.dir)), "")

	for index, operation := range ops {
		mark := "  "
		if index == manager.choice {
			mark = "› "
		}

		lines = append(lines, bar(mark+manager.lang.Text(operation.title), index == manager.choice, width))
	}

	return append(lines, "", label(accent, manager.lang.Text(ops[manager.choice].hint)),
		label(muted, manager.lang.Text("↑↓ select   Enter open   Esc back")))
}

func (manager *certManager) form(width int) []string {
	const extra, errorHeight = 8, 2

	operation := manager.selected()
	text := manager.lang.Text
	lines := make([]string, 0, len(operation.fields)+extra)
	lines = append(lines, label(accent, text(operation.title)), text(operation.hint), "")

	for index, name := range operation.fields {
		caption := bar(" "+text(name), index == manager.focus, fieldLabelWidth-1)
		lines = append(lines, caption+" "+manager.fields[index].View())
	}

	lines = append(lines, "")

	if manager.problem != "" {
		message := lipgloss.NewStyle().Width(width).MaxHeight(errorHeight).Render(clean(manager.problem))
		lines = append(lines, label(failure, message))
	} else if operation.title == installCert || operation.title == rotateCert {
		lines = append(lines, label(muted, text("Destination")+": "+clean(manager.dir)))
	}

	return append(lines, label(muted, text("Tab next   Enter continue   Esc back")))
}

func (manager *certManager) reviewLines(width int) []string {
	operation := manager.selected()
	text := manager.lang.Text
	lines := make([]string, 0, len(operation.fields)+1)

	for index, name := range operation.fields {
		lines = append(lines, text(name)+": "+clean(manager.fields[index].Value()))
	}

	if operation.title == installCert || operation.title == rotateCert {
		lines = append(lines, text("Destination")+": "+clean(manager.dir))
	}

	body := lipgloss.NewStyle().Width(width - gutter).Render(strings.Join(lines, "\n"))

	return strings.Split(body, "\n")
}

func (manager *certManager) maxScroll(width, height int) int {
	return max(0, len(manager.reviewLines(width))-(height-reviewFrame))
}

func (manager *certManager) preview(width, height int, working bool) []string {
	operation := manager.selected()
	text := manager.lang.Text
	body := manager.reviewLines(width)
	size := height - reviewFrame
	start := min(manager.scroll, max(0, len(body)-size))
	end := min(len(body), start+size)
	lines := make([]string, 0, height)
	lines = append(lines, label(warning, text(operation.title)), text(operation.hint), "")
	lines = append(lines, body[start:end]...)

	scroll := ""
	if len(body) > size {
		scroll = fmt.Sprintf("↑↓ %d–%d / %d", start+1, end, len(body))
	}

	prompt := text("Apply?  [y] Yes  [n] Edit")
	if working {
		prompt = text("Applying change…")
	}

	return append(lines, label(muted, scroll), label(warning, prompt))
}
