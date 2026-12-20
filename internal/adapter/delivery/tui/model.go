// Package tui implements the interactive USB/IP operator dashboards.
package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

// Item is a selectable entry. A nil Apply makes it read-only.
type Item struct {
	ID     string
	Name   string
	Status string
	Detail string
	Action string
	Apply  func(context.Context) (string, error)
}

// Loader fetches a fresh snapshot outside the event loop.
type Loader func(context.Context) ([]Item, error)

// Tab is an independently refreshable view.
type Tab struct {
	Name    string
	Empty   string
	Load    Loader
	CertDir string
}

// Panel groups the tabs for a role.
type Panel struct {
	Role   string
	Source string
	Tabs   []Tab
}

type model struct {
	certs    *certManager
	lang     Language
	ctx      context.Context //nolint:containedctx // Parent of commands for this program's lifetime.
	cancel   context.CancelFunc
	panels   []Panel
	panel    int
	picking  bool
	tab      int
	width    int
	height   int
	items    []Item
	cursor   int
	query    string
	search   bool
	confirm  bool
	working  bool
	loading  bool
	revision int
	message  string
	failed   bool
}

type snapshot struct {
	revision int
	items    []Item
	err      error
}

type outcome struct {
	message string
	err     error
}

const (
	timeout = 10 * time.Second
	enter   = "enter"
	escape  = "esc"
	down    = "down"
	nextTab = "tab"
	backTab = "shift+tab"
)

// Run starts the role picker or opens the requested dashboard directly.
func Run(ctx context.Context, input io.Reader, output io.Writer, panels []Panel, role string, lang Language) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var state model

	state.lang = lang
	state.ctx, state.panels, state.picking = ctx, panels, role == ""

	for index, panel := range panels {
		if panel.Role == role {
			state.panel = index
		}
	}

	program := tea.NewProgram(&state, tea.WithContext(ctx), tea.WithInput(input), tea.WithOutput(output))

	_, err := program.Run()
	if err != nil && !errors.Is(err, tea.ErrProgramKilled) {
		return fmt.Errorf("run terminal dashboard: %w", err)
	}

	return nil
}

func (state *model) Init() tea.Cmd {
	if state.picking {
		return nil
	}

	return state.refresh()
}

//nolint:ireturn // Implements tea.Model.
func (state *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch event := msg.(type) {
	case tea.WindowSizeMsg:
		state.width, state.height = event.Width, event.Height
		if state.certs != nil {
			state.certs.resize(event.Width)
		}
	case tea.KeyPressMsg:
		if state.certs != nil {
			return state, state.certKey(event)
		}

		return state, state.key(event)
	case snapshot:
		if event.revision == state.revision {
			state.accept(event)
		}
	case outcome:
		return state, state.finish(event)
	default:
		if state.certs != nil {
			return state, state.certs.input(msg)
		}
	}

	return state, nil
}

func (state *model) finish(event outcome) tea.Cmd {
	state.working = false
	if state.certs != nil && event.err != nil {
		return state.certs.retry(state.lang.Error(event.err))
	}

	state.certs = nil
	state.message, state.failed = event.message, event.err != nil

	if event.err != nil {
		state.message = state.lang.Error(event.err)
	}

	return state.refresh()
}

func (state *model) current() Tab {
	return state.panels[state.panel].Tabs[state.tab]
}

func (state *model) refresh() tea.Cmd {
	state.stopLoad()
	state.loading = true
	load, revision := state.current().Load, state.revision
	ctx, cancel := context.WithTimeout(state.ctx, timeout)
	state.cancel = cancel

	return func() tea.Msg {
		defer cancel()

		items, err := load(ctx)
		if ctx.Err() != nil {
			err = ctx.Err()
		}

		return snapshot{revision: revision, items: items, err: err}
	}
}

func (state *model) stopLoad() {
	if state.cancel != nil {
		state.cancel()
	}

	state.revision++
	state.loading = false
}

func (state *model) filtered() []Item {
	if state.query == "" {
		return state.items
	}

	var matched []Item

	query := strings.ToLower(state.query)

	for _, row := range state.items {
		text := strings.Join([]string{row.ID, row.Name, row.Detail}, " ")
		if strings.Contains(strings.ToLower(text), query) {
			matched = append(matched, row)
		}
	}

	return matched
}

func (state *model) accept(event snapshot) {
	state.loading = false
	state.items = event.items

	if event.err != nil {
		state.items = nil
		state.failed = true
		state.message = strings.TrimSpace(state.message + "  " + state.lang.Error(event.err))
	}

	state.cursor = min(state.cursor, max(0, len(state.filtered())-1))
}

func (state *model) key(event tea.KeyPressMsg) tea.Cmd {
	key := event.String()
	quit := key == "q" || key == "й"

	if key == "ctrl+c" || (quit && !state.search) {
		return tea.Quit
	}

	switch {
	case state.tooSmall():
		return nil
	case state.working:
		return nil
	case state.picking:
		return state.choose(key)
	case state.confirm:
		return state.decide(key)
	case state.search:
		state.edit(event)

		return nil
	}

	return state.navigate(key)
}

func (state *model) choose(key string) tea.Cmd {
	switch key {
	case "up", "k", "л":
		state.panel = max(0, state.panel-1)
	case down, "j", "о", nextTab:
		state.panel = (state.panel + 1) % len(state.panels)
	case enter:
		state.picking = false

		return state.refresh()
	}

	return nil
}

func (state *model) navigate(key string) tea.Cmd {
	rows := state.filtered()

	switch key {
	case "up", "k", "л":
		state.cursor = max(0, state.cursor-1)
	case down, "j", "о":
		state.cursor = min(state.cursor+1, max(0, len(rows)-1))
	case nextTab, "right", backTab, "left", escape:
		return state.switchTab(key)
	case "r", "к":
		state.message, state.failed = "", false

		return state.refresh()
	case "/":
		state.search = true
	case enter:
		state.selectRow(rows)
	}

	return nil
}

func (state *model) selectRow(rows []Item) {
	if dir := state.current().CertDir; dir != "" {
		state.certs = &certManager{
			role: state.panels[state.panel].Role, dir: dir, lang: state.lang,
			choice: 0, focus: 0, fields: nil, review: false, problem: "", scroll: 0,
		}

		return
	}

	state.confirm = !state.loading && len(rows) > 0 && rows[state.cursor].Apply != nil
}

func (state *model) switchTab(key string) tea.Cmd {
	if key == escape && state.query != "" {
		state.query, state.cursor = "", 0

		return nil
	}

	state.items, state.cursor, state.query = nil, 0, ""
	state.message, state.failed = "", false

	if key == escape {
		state.stopLoad()
		state.picking, state.tab = true, 0

		return nil
	}

	count := len(state.panels[state.panel].Tabs)
	step := 1

	if key == "left" || key == backTab {
		step = -1
	}

	state.tab = (state.tab + count + step) % count

	return state.refresh()
}

func (state *model) edit(event tea.KeyPressMsg) {
	state.cursor = 0

	switch event.String() {
	case escape:
		state.search, state.query = false, ""
	case enter:
		state.search = false
	case "backspace":
		chars := []rune(state.query)
		if len(chars) > 0 {
			state.query = string(chars[:len(chars)-1])
		}
	default:
		state.query += clean(event.Text)
	}
}

func (state *model) decide(key string) tea.Cmd {
	switch key {
	case escape, "n", "н":
		state.confirm = false
	case "y", "д":
		state.confirm, state.working = false, true
		row := state.filtered()[state.cursor]
		parent := state.ctx

		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(parent, timeout)
			defer cancel()

			message, err := row.Apply(ctx)

			return outcome{message: message, err: err}
		}
	}

	return nil
}

// Device descriptions and errors can contain untrusted terminal control codes.
func clean(text string) string {
	return strings.Map(func(char rune) rune {
		if !unicode.IsPrint(char) {
			return ' '
		}

		return char
	}, text)
}
