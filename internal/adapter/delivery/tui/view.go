package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

const (
	doctorTabName = "Doctor"
	minWidth      = 56
	minHeight     = 14
	frameLines    = 12
	idWidth       = 16
	stateWidth    = 17
	gutter        = 4
	accent        = "#5EEAD4"
	muted         = "#94A3B8"
	ink           = "#0F172A"
	warning       = "#FBBF24"
	failure       = "#FB7185"
)

func label(color, text string) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Render(text)
}

func bar(text string, selected bool, width int) string {
	style := lipgloss.NewStyle().Width(width).MaxWidth(width).MaxHeight(1)
	if selected {
		style = style.Background(lipgloss.Color(accent)).Foreground(lipgloss.Color(ink)).Bold(true)
	}

	return style.Render(text)
}

func (state *model) View() tea.View {
	var content string

	switch {
	case state.tooSmall():
		content = fmt.Sprintf(state.lang.Text("Resize to %d×%d or larger · q quit"), minWidth, minHeight)
	case state.picking:
		content = state.picker()
	case state.certs != nil:
		content = state.certs.view(state.width, state.height, state.working)
	default:
		content = state.dashboard()
	}

	view := tea.NewView(content)
	view.AltScreen = true

	return view
}

func (state *model) tooSmall() bool {
	return state.width < minWidth || state.height < minHeight
}

func (state *model) picker() string {
	const maxWidth, pickerHeight = 68, 10

	width := min(maxWidth, state.width-gutter)
	lines := make([]string, 0, pickerHeight)
	lines = append(lines, bar(" USB / QUIC ", true, width), "", state.lang.Text("Choose a workspace"), "")

	for index, panel := range state.panels {
		cursor := "  "
		if index == state.panel {
			cursor = "› "
		}

		text := fmt.Sprintf(" %s%-10s %s", cursor, strings.ToUpper(state.lang.Text(panel.Role)), clean(panel.Source))
		lines = append(lines, bar(text, index == state.panel, width), "")
	}

	lines = append(lines, label(muted, state.lang.Text("↑↓ select   Enter open   q quit")))

	return lipgloss.Place(state.width, state.height, lipgloss.Center, lipgloss.Center, strings.Join(lines, "\n"))
}

func (state *model) dashboard() string {
	panel := state.panels[state.panel]
	width := state.width - gutter
	rows := state.filtered()
	text := state.lang.Text

	column := text("DEVICE / IDENTITY")
	if state.current().Name == doctorTabName {
		column = text("CHECK")
	}

	title := fmt.Sprintf(" USB / QUIC   %s    %s", strings.ToUpper(text(panel.Role)), clean(panel.Source))
	lines := make([]string, 0, state.height)
	lines = append(lines, bar(title, true, width), "", state.tabs(), state.summary(len(rows)),
		label(muted, columns("ID", column, text("STATE"), width)))

	lines = append(lines, state.table(rows, width)...)
	lines = append(lines, label(muted, strings.Repeat("─", width)))

	var selected Item
	if len(rows) > 0 {
		selected = rows[state.cursor]
	}

	lines = append(lines, clean(selected.Name), label(muted, clean(selected.Detail)), state.action(selected),
		state.notice(selected), state.keys(selected))

	for index, line := range lines {
		lines[index] = "  " + lipgloss.NewStyle().MaxWidth(width).Render(line)
	}

	return strings.Join(lines, "\n")
}

func (state *model) tabs() string {
	tabs := make([]string, 0, len(state.panels[state.panel].Tabs))

	for index, tab := range state.panels[state.panel].Tabs {
		text := " " + state.lang.Text(tab.Name) + " "
		tabs = append(tabs, bar(text, index == state.tab, lipgloss.Width(text)))
	}

	line := strings.Join(tabs, "  ")
	if lipgloss.Width(line) > state.width-gutter {
		return strings.Join(tabs, "")
	}

	return line
}

func (state *model) summary(count int) string {
	if state.search {
		return label(accent, " / "+state.query+"▏")
	}

	text := " " + fmt.Sprintf(state.lang.Text("%d of %d"), count, len(state.items))
	if state.query != "" {
		text += "   " + state.lang.Text("Filter") + ": " + state.query
	}

	return label(muted, text)
}

func columns(id, name, status string, width int) string {
	return "  " + bar(clean(id), false, idWidth) +
		bar(clean(name), false, width-idWidth-stateWidth-gutter) + "  " + bar(clean(status), false, stateWidth)
}

func (state *model) table(rows []Item, width int) []string {
	height := state.height - frameLines
	lines := make([]string, height)
	first := max(0, state.cursor-height+1)

	for index := first; index < min(first+height, len(rows)); index++ {
		row := rows[index]
		line := columns(row.ID, row.Name, state.lang.Text(row.Status), width)

		if index == state.cursor {
			line = "› " + line[2:]
		}

		lines[index-first] = bar(line, index == state.cursor, width)
	}

	switch {
	case state.loading:
		lines[0] = label(accent, "  "+state.lang.Text("Loading…"))
	case len(rows) > 0:
	case state.failed:
		lines[0] = label(failure, "  "+state.lang.Text("Could not load data · r retry"))
	case state.query != "":
		lines[0] = "  " + state.lang.Text("No matches · Esc clear filter")
	default:
		lines[0] = "  " + state.lang.Text(state.current().Empty)
	}

	return lines
}

func (state *model) action(row Item) string {
	if state.current().Name == doctorTabName && row.Action != "" {
		return label(warning, "→ "+row.Action)
	}

	if state.current().CertDir != "" && !state.search {
		return label(accent, "Enter  "+state.lang.Text("Manage certificates"))
	}

	if row.Apply == nil || state.confirm || state.loading || state.working || state.search {
		return ""
	}

	return label(accent, "Enter  "+state.lang.Text(row.Action)+" "+clean(row.ID))
}

func (state *model) notice(row Item) string {
	switch {
	case state.confirm:
		prompt := state.lang.Text("%s %s?  [y] Yes  [n] No")

		return label(warning, fmt.Sprintf(prompt, state.lang.Text(row.Action), clean(row.ID)))
	case state.working:
		return label(accent, state.lang.Text("Applying change…"))
	case state.failed:
		return label(failure, clean(state.message))
	case state.message != "":
		return label(accent, clean(state.message))
	default:
		return ""
	}
}

func (state *model) keys(row Item) string {
	switch {
	case state.search:
		return label(muted, state.lang.Text("Type to filter   Enter done   Esc clear"))
	case state.confirm && row.Action == "Export":
		return label(warning, state.lang.Text("Esc cancel   Export disconnects the local driver"))
	case state.confirm:
		return label(muted, state.lang.Text("Esc cancel   This changes USB device access"))
	default:
		return label(muted, state.lang.Text("↑↓ move  Tab next  / find  r reload  Esc roles  q quit"))
	}
}
