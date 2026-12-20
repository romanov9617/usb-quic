package tui

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"usb-quic/internal/certificates"
)

const (
	serverRole  = "server"
	createCA    = "Create a CA"
	issueCert   = "Issue certificate"
	installCert = "Install credentials"
	rotateCert  = "Rotate credentials"
	revokeCert  = "Revoke certificate"
	refreshCRL  = "Create or refresh CRL"

	identityName = "Name"
	dnsName      = "DNS name or IP"
	outputDir    = "New directory"
	caDir        = "CA directory"
	validDays    = "Days"
	certPath     = "Certificate PEM"
	keyPath      = "Key file"
	peerPath     = "Peer CA PEM"
)

var errInvalidOperation = errors.New("unknown certificate operation")

type certOperation struct {
	title  string
	hint   string
	fields []string
}

func operations(role string) []certOperation {
	name := identityName
	if role == serverRole {
		name = dnsName
	}

	files := []string{certPath, keyPath, peerPath}

	return []certOperation{
		{title: createCA, hint: "Keep the signing key on a secure host.",
			fields: []string{identityName, outputDir, validDays}},
		{title: issueCert, hint: "Create a new key and certificate.", fields: []string{caDir, name, outputDir, validDays}},
		{title: installCert, hint: "Install without overwriting existing files.", fields: files},
		{title: rotateCert, hint: "Replace the identity, key and peer CA.", fields: files},
		{title: revokeCert, hint: "Permanently add a certificate to the CA list.", fields: []string{caDir, certPath}},
		{title: refreshCRL, hint: "Sign ca.crl.pem and preserve revocations.", fields: []string{caDir}},
	}
}

type certManager struct {
	role    string
	dir     string
	lang    Language
	choice  int
	focus   int
	fields  []textinput.Model
	review  bool
	problem string
	scroll  int
}

func (manager *certManager) selected() certOperation {
	return operations(manager.role)[manager.choice]
}

func (state *model) certKey(event tea.KeyPressMsg) tea.Cmd {
	manager := state.certs
	key := event.String()

	switch {
	case state.working:
		return nil
	case key == "ctrl+c":
		return tea.Quit
	case state.tooSmall():
		return nil
	case manager.fields == nil:
		return state.certMenu(key)
	case manager.review:
		return state.certConfirm(key)
	default:
		return manager.edit(event)
	}
}

func (state *model) certMenu(key string) tea.Cmd {
	manager := state.certs
	count := len(operations(manager.role))

	switch key {
	case "up", "k", "л", backTab:
		manager.choice = (manager.choice + count - 1) % count
	case down, "j", "о", nextTab:
		manager.choice = (manager.choice + 1) % count
	case enter:
		return manager.start(state.width)
	case escape:
		state.certs = nil
	case "q", "й":
		return tea.Quit
	}

	return nil
}

func (manager *certManager) start(width int) tea.Cmd {
	operation := manager.selected()
	manager.focus, manager.problem = 0, ""
	manager.fields = make([]textinput.Model, len(operation.fields))

	for index, name := range operation.fields {
		field := textinput.New()
		field.Prompt = ""

		if name == validDays {
			field.SetValue("90")

			if operation.title == createCA {
				field.SetValue("3650")
			}
		}

		manager.fields[index] = field
	}

	manager.resize(width)

	return manager.fields[0].Focus()
}

func (manager *certManager) resize(width int) {
	for index := range manager.fields {
		manager.fields[index].SetWidth(max(1, width-fieldLabelWidth-gutter-1))
	}
}

func (manager *certManager) input(msg tea.Msg) tea.Cmd {
	if manager.review || manager.fields == nil {
		return nil
	}

	var cmd tea.Cmd

	manager.fields[manager.focus], cmd = manager.fields[manager.focus].Update(msg)

	return cmd
}

func (manager *certManager) edit(event tea.KeyPressMsg) tea.Cmd {
	manager.problem = ""
	count := len(manager.fields)

	switch event.String() {
	case escape:
		manager.fields = nil

		return nil
	case nextTab, down:
		return manager.move((manager.focus + 1) % count)
	case backTab, "up":
		return manager.move((manager.focus + count - 1) % count)
	case enter:
		if manager.focus+1 < count {
			return manager.move(manager.focus + 1)
		}

		return manager.validate()
	default:
		return manager.input(event)
	}
}

func (manager *certManager) move(index int) tea.Cmd {
	manager.fields[manager.focus].Blur()
	manager.focus = index

	return manager.fields[index].Focus()
}

func (manager *certManager) validate() tea.Cmd {
	const maxDays = 3650

	for index, name := range manager.selected().fields {
		value := manager.fields[index].Value()
		if strings.TrimSpace(value) == "" {
			manager.problem = manager.lang.Text("Required field") + ": " + manager.lang.Text(name)

			return manager.move(index)
		}

		if name == validDays {
			days, err := strconv.Atoi(value)
			if err != nil || days < 1 || days > maxDays {
				manager.problem = manager.lang.Text("Enter a duration from 1 to 3650 days")

				return manager.move(index)
			}
		}
	}

	manager.fields[manager.focus].Blur()
	manager.scroll = 0
	manager.review = true

	return nil
}

func (manager *certManager) retry(problem string) tea.Cmd {
	manager.review, manager.problem = false, problem

	return manager.fields[manager.focus].Focus()
}

func (state *model) certConfirm(key string) tea.Cmd {
	manager := state.certs

	switch key {
	case escape, "n", "н":
		return manager.retry("")
	case "up":
		manager.scroll = max(0, manager.scroll-1)
	case down:
		manager.scroll = min(manager.scroll+1, manager.maxScroll(state.width, state.height))
	case "y", "д":
		state.working = true
		values := make(map[string]string, len(manager.fields))

		for index, name := range manager.selected().fields {
			values[name] = manager.fields[index].Value()
		}

		// Snapshot only the immutable request; the UI can resize while writing.
		request := certRequest{
			action: manager.selected().title, role: manager.role, dir: manager.dir,
			values: values, lang: manager.lang,
		}

		return func() tea.Msg {
			message, err := request.apply()

			return outcome{message: message, err: err}
		}
	}

	return nil
}

type certRequest struct {
	action string
	role   string
	dir    string
	values map[string]string
	lang   Language
}

func (req certRequest) apply() (string, error) {
	switch req.action {
	case createCA, issueCert:
		return req.issue()
	case installCert, rotateCert:
		src := certificates.Installation{
			Dir: req.dir, Cert: req.values[certPath], Key: req.values[keyPath], PeerCA: req.values[peerPath],
		}

		err := certificates.Install(src, req.role, req.action == rotateCert)
		if err != nil {
			return "", fmt.Errorf("%s: %w", req.lang.Text(req.action), err)
		}

		return fmt.Sprintf(req.lang.Text("Installed. Restart usb-quic-%s.service"), req.role), nil
	case revokeCert, refreshCRL:
		list, err := certificates.UpdateCRL(req.values[caDir], req.values[certPath])
		if err != nil {
			return "", fmt.Errorf("%s: %w", req.lang.Text(req.action), err)
		}

		return fmt.Sprintf(req.lang.Text("Distribute ca.crl.pem · %d revoked · until %s"),
			len(list.RevokedCertificateEntries), list.NextUpdate.Format(time.DateOnly)), nil
	default:
		return "", errInvalidOperation
	}
}

func (req certRequest) issue() (string, error) {
	days, err := strconv.Atoi(req.values[validDays])
	if err != nil {
		return "", fmt.Errorf("%s: %w", req.lang.Text(validDays), err)
	}

	name := req.values[identityName]
	if req.action == issueCert && req.role == serverRole {
		name = req.values[dnsName]
	}

	src := certificates.Request{Name: name, Output: req.values[outputDir], Days: days}
	file := req.role + ".pem"

	if req.action == createCA {
		err = certificates.InitCA(src)
		file = "ca.pem"
	} else {
		err = certificates.Issue(src, req.role, req.values[caDir])
	}

	if err != nil {
		return "", fmt.Errorf("%s: %w", req.lang.Text(req.action), err)
	}

	return req.lang.Text("Created") + ": " + filepath.Join(src.Output, file), nil
}
