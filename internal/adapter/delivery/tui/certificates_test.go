package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"usb-quic/internal/certificates"
)

func certModel(t *testing.T, role, dir string) *model {
	t.Helper()

	state := testModel(t, func(_ context.Context) ([]Item, error) { return nil, nil })
	state.panels[0].Role = role
	state.panels[0].Tabs[0].CertDir = dir

	return state
}

func fillCertificateForm(t *testing.T, state *model, action string, inputs ...string) {
	t.Helper()
	press(state, tea.KeyEnter)

	for range operations(state.panels[0].Role) {
		if state.certs.selected().title == action {
			break
		}

		press(state, tea.KeyDown)
	}

	press(state, tea.KeyEnter)

	for _, value := range inputs {
		if value != "" {
			state.Update(tea.PasteMsg{Content: value})
		}

		press(state, tea.KeyEnter)
	}

	if !state.certs.review || state.certs.selected().title != action {
		t.Fatalf("expected review of %s: %s", action, state.certs.problem)
	}
}

func confirmCertificate(t *testing.T, state *model) {
	t.Helper()

	cmd := press(state, 'y')
	if cmd == nil || !state.working {
		t.Fatal("confirmation did not start the operation")
	}

	_, refresh := state.Update(cmd())
	if state.certs != nil || refresh == nil {
		t.Fatalf("operation failed: %+v", state.certs)
	}

	state.Update(refresh())
}

func TestCertificateWorkflow(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	service := filepath.Join(dir, "etc")
	authority := filepath.Join(dir, "authority")
	roots := filepath.Join(authority, "ca.pem")
	first := filepath.Join(dir, "first")
	next := filepath.Join(dir, "next")
	state := certModel(t, serverRole, service)

	fillCertificateForm(t, state, createCA, "Тестовый CA", authority, "")
	confirmCertificate(t, state)

	for _, output := range []string{first, next} {
		fillCertificateForm(t, state, issueCert, authority, "usb.example", output, "")
		confirmCertificate(t, state)
	}

	const cert, key = "server.pem", "server.key"

	firstCert := filepath.Join(first, cert)
	fillCertificateForm(t, state, installCert, firstCert, filepath.Join(first, key), roots)
	confirmCertificate(t, state)

	installed := filepath.Join(service, cert)

	before, err := certificates.Read(installed)
	if err != nil {
		t.Fatal(err)
	}

	fillCertificateForm(t, state, rotateCert, filepath.Join(next, cert), filepath.Join(next, key), roots)
	confirmCertificate(t, state)

	after, err := certificates.Read(installed)
	if err != nil || before[0].Equal(after[0]) {
		t.Fatalf("expected a replacement certificate: %v", err)
	}

	fillCertificateForm(t, state, revokeCert, authority, firstCert)
	press(state, 'н')

	crl := filepath.Join(authority, "ca.crl.pem")

	_, err = os.Stat(crl)
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("canceled revocation wrote a CRL: %v", err)
	}

	press(state, tea.KeyEnter)
	confirmCertificate(t, state)
	fillCertificateForm(t, state, refreshCRL, authority)
	confirmCertificate(t, state)

	if !strings.Contains(state.message, "1 revoked") {
		t.Fatalf("refresh lost revocation: %s", state.message)
	}
}

func TestCertificateErrorKeepsInputs(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	state := certModel(t, "client", filepath.Join(dir, "etc"))
	authority := filepath.Join(dir, "ca")

	fillCertificateForm(t, state, createCA, "CA", authority, "")
	confirmCertificate(t, state)

	first := filepath.Join(dir, "device")
	next := filepath.Join(dir, "other")

	for _, output := range []string{first, next} {
		fillCertificateForm(t, state, issueCert, authority, "laptop", output, "")
		confirmCertificate(t, state)
	}

	path := filepath.Join(first, "client.pem")
	fillCertificateForm(t, state, installCert, path, filepath.Join(next, "client.key"), filepath.Join(authority, "ca.pem"))

	state.Update(press(state, 'д')())

	if state.certs == nil || state.certs.review || state.certs.problem == "" || state.certs.fields[0].Value() != path {
		t.Fatal("mismatched key should return to the populated form with an error")
	}

	_, err := os.Stat(state.current().CertDir)
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected writes to service directory: %v", err)
	}
}
