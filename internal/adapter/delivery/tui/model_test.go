package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func testModel(t *testing.T, loaders ...Loader) *model {
	t.Helper()

	var state model

	state.ctx = t.Context()
	state.width, state.height = 80, 20
	state.panels = []Panel{{Role: "client", Source: "proxy", Tabs: nil}}

	for _, load := range loaders {
		state.panels[0].Tabs = append(state.panels[0].Tabs, Tab{Name: "USB", Empty: "Empty", Load: load, CertDir: ""})
	}

	t.Cleanup(state.stopLoad)

	return &state
}

func press(state *model, code rune) tea.Cmd {
	var key tea.KeyPressMsg

	key.Code = code

	if code >= ' ' && code <= 'я' {
		key.Text = string(code)
	}

	_, cmd := state.Update(key)

	return cmd
}

func TestMessageLocale(t *testing.T) {
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "ru_RU.UTF-8")
	t.Setenv("LANG", "en_US.UTF-8")

	auto, err := ResolveLanguage("auto")
	if err != nil || !auto.Russian() {
		t.Fatalf("expected LC_MESSAGES to select Russian: %v", err)
	}

	english, err := ResolveLanguage("en")
	if err != nil || english.Russian() {
		t.Fatalf("explicit English must override system locale: %v", err)
	}

	t.Setenv("LC_ALL", "C")

	auto, err = ResolveLanguage("auto")
	if err != nil || auto.Russian() {
		t.Fatalf("LC_ALL must override LC_MESSAGES: %v", err)
	}
}

func TestRussianSearchAndConfirmation(t *testing.T) {
	t.Parallel()

	state := testModel(t, func(_ context.Context) ([]Item, error) {
		var row Item

		row.ID, row.Name, row.Action = "1-2", "Микрофон", "Attach"
		row.Apply = func(_ context.Context) (string, error) { return "OK", nil }

		return []Item{row}, nil
	})

	lang, err := ResolveLanguage("ru")
	if err != nil {
		t.Fatal(err)
	}

	state.lang = lang
	state.Update(state.Init()())

	for _, key := range []rune{'/', 'к', 'р', 'о', tea.KeyEnter, tea.KeyEnter} {
		press(state, key)
	}

	if !strings.Contains(state.dashboard(), "Подключить 1-2?") {
		t.Fatalf("expected a Russian confirmation after Cyrillic search: %s", state.dashboard())
	}

	press(state, 'н')

	if state.confirm || state.working {
		t.Fatal("н must cancel the action")
	}

	press(state, tea.KeyEnter)

	if press(state, 'д') == nil {
		t.Fatal("д must confirm the action")
	}
}

func TestFilteredActionRequiresConfirmation(t *testing.T) {
	t.Parallel()

	var calls []string

	state := testModel(t, func(_ context.Context) ([]Item, error) {
		names := []string{"Keyboard", "Mouse"}
		rows := make([]Item, 0, len(names))

		for _, name := range names {
			rows = append(rows, Item{
				ID: name, Name: name, Action: "Attach", Detail: "", Status: "Remote",
				Apply: func(_ context.Context) (string, error) {
					calls = append(calls, name)

					return "Attached", nil
				},
			})
		}

		return rows, nil
	})
	state.Update(state.Init()())

	for _, key := range []rune{'/', 'm', 'o', tea.KeyEnter, tea.KeyEnter, 'n'} {
		press(state, key)
	}

	if state.confirm || len(calls) != 0 {
		t.Fatal("cancellation must leave the device untouched")
	}

	press(state, tea.KeyEnter)

	action := press(state, 'y')
	if action == nil || press(state, 'y') != nil {
		t.Fatal("expected exactly one pending action")
	}

	_, reload := state.Update(action())
	state.Update(reload())

	if len(calls) != 1 || calls[0] != "Mouse" || state.message != "Attached" {
		t.Fatalf("unexpected action: %v, %q", calls, state.message)
	}
}

func TestSwitchDiscardsLateResult(t *testing.T) {
	t.Parallel()

	state := testModel(t,
		func(_ context.Context) ([]Item, error) {
			return nil, context.DeadlineExceeded
		},
		func(_ context.Context) ([]Item, error) {
			return nil, nil
		},
	)
	first := state.Init()
	second := press(state, tea.KeyTab)
	state.Update(second())
	state.Update(first())

	if state.tab != 1 || state.failed || state.loading {
		t.Fatalf("first tab overwrote the new snapshot: %s", state.message)
	}
}

func TestFailureIsVisibleAndRetryable(t *testing.T) {
	t.Parallel()

	attempt := 0
	state := testModel(t, func(_ context.Context) ([]Item, error) {
		attempt++
		if attempt == 1 {
			return nil, errors.New("unavailable\x1b[2J") //nolint:err113 // Simulate an unsafe remote error.
		}

		return nil, nil
	})
	state.Update(state.Init()())

	view := state.dashboard()
	if !strings.Contains(view, "unavailable") || strings.Contains(view, "\x1b[2J") {
		t.Fatalf("unexpected error display: %q", view)
	}

	state.Update(press(state, 'r')())

	if state.failed || !strings.Contains(state.dashboard(), "Empty") {
		t.Fatal("retry did not replace the error with an empty state")
	}
}
