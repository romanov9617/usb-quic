package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/spf13/cobra"

	"usb-quic/internal/adapter/delivery/tui"
	"usb-quic/internal/doctor"
)

var (
	errDoctorRole = errors.New("doctor: choose server or client")
	errDoctorQUIC = errors.New("--quic-server is a client probe and is required for --tls-server-name")
	errDiagnostic = errors.New("doctor: checks failed")
)

func registerProbeFlags(cmd *cobra.Command, opts *doctor.Options) {
	flags := cmd.Flags()
	flags.StringVarP(&opts.Endpoint.Host, "remote", "r", localTCPHost, "USB/IP host or local client proxy")
	flags.StringVar(&opts.CertDir, "cert-dir", "/etc/usb-quic", "directory containing service certificates")
	flags.StringVar(&opts.QUICServer, "quic-server", "", "doctor: test mTLS to a QUIC server (host:port)")
	flags.StringVar(&opts.ServerName, "tls-server-name", "", "doctor: expected server DNS name or IP")
	flags.StringVar(&opts.CRL, "tls-crl", "", "doctor: require this peer CRL instead of automatic discovery")
}

func newDoctorCommand(root *rootOptions) *cobra.Command {
	var (
		cmd      cobra.Command
		opts     doctor.Options
		language string
	)

	cmd.Use = "doctor [server|client]"
	cmd.Short = "Check drivers, mTLS credentials and USB/IP connectivity (default: client)"
	cmd.Args = cobra.MaximumNArgs(1)
	cmd.SetHelpTemplate(`usage: {{.UseLine}}
{{.Short}}
{{.LocalFlags.FlagUsages}}      --tcp-port int   USB/IP TCP port (default 3240)
`)
	registerProbeFlags(&cmd, &opts)
	cmd.Flags().StringVar(&language, "lang", "auto", "report language: auto, en, ru")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if len(args) > 0 && args[0] != serverRole && args[0] != clientRole {
			return errDoctorRole
		}

		opts.Server = len(args) > 0 && args[0] == serverRole
		opts.Endpoint.Port = root.tcpPort

		if (opts.Server && opts.QUICServer != "") || (opts.ServerName != "" && opts.QUICServer == "") {
			return errDoctorQUIC
		}

		lang, err := tui.ResolveLanguage(language)
		if err != nil {
			return fmt.Errorf("doctor: %w", err)
		}

		return writeReport(cmd.OutOrStdout(), lang, doctor.Run(cmd.Context(), opts))
	}

	return &cmd
}

func diagnosticDetail(lang tui.Language, check doctor.Check) string {
	detail := check.Detail
	if check.Err != nil {
		detail = lang.Error(check.Err)
	}

	return strings.Map(func(char rune) rune {
		if unicode.IsPrint(char) {
			return char
		}

		return ' '
	}, detail)
}

func suggestion(lang tui.Language, check doctor.Check) string {
	if check.Status != doctor.Failure {
		return ""
	}

	switch check.ID {
	case "usbip-host":
		return "sudo modprobe usbip-host"
	case "vhci_hcd":
		return "sudo modprobe vhci_hcd"
	case "TLS", "Mode", "Key", "CA":
		return lang.Text("Check files and access in --cert-dir")
	case "CRL":
		return lang.Text("Check the issuer and refresh the CRL")
	case "usbipd":
		return lang.Text("Check usbipd and its TCP port")
	case "TCP USB/IP":
		return lang.Text("Check the client proxy and --tcp-port")
	case "QUIC + mTLS":
		return lang.Text("Check UDP, server name and peer trust")
	default:
		return ""
	}
}

func writeReport(output io.Writer, lang tui.Language, checks []doctor.Check) error {
	counts := make(map[string]int)

	for _, check := range checks {
		counts[check.Status]++
		_, _ = fmt.Fprintf(output, "%-6s %-14s %s  %s\n", "["+check.Status+"]", check.ID,
			lang.Text(check.Title), diagnosticDetail(lang, check))

		if hint := suggestion(lang, check); hint != "" {
			_, _ = fmt.Fprintln(output, "       →", hint)
		}
	}

	summary := lang.Text("Passed: %d · Warnings: %d · Errors: %d · Skipped: %d")
	_, _ = fmt.Fprintf(output, "\n"+summary+"\n",
		counts[doctor.Passed], counts[doctor.Warning], counts[doctor.Failure], counts[doctor.Skipped])

	if counts[doctor.Failure] > 0 {
		return errDiagnostic
	}

	return nil
}

func doctorTab(opts doctor.Options, server bool, lang tui.Language) tui.Tab {
	opts.Server = server
	load := func(ctx context.Context) ([]tui.Item, error) {
		checks := doctor.Run(ctx, opts)
		rows := make([]tui.Item, 0, len(checks))

		for _, check := range checks {
			rows = append(rows, tui.Item{
				ID: check.ID, Name: lang.Text(check.Title), Status: check.Status,
				Detail: diagnosticDetail(lang, check), Action: suggestion(lang, check), Apply: nil,
			})
		}

		return rows, nil
	}

	return tui.Tab{Name: "Doctor", Empty: "", Load: load, CertDir: ""}
}
