package cli

import (
	"crypto/sha256"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"usb-quic/internal/certificates"
)

func newCertCommand() *cobra.Command {
	var cmd cobra.Command

	cmd.Use = "cert"
	cmd.Short = "Manage TLS certificates"
	cmd.SetHelpTemplate(`usage: {{.UseLine}}
{{.Short}}
{{range .Commands}}{{if .IsAvailableCommand}}
  {{.Name}}  {{.Short}}{{end}}{{end}}
{{.LocalFlags.FlagUsages}}`)
	cmd.AddCommand(newIssueCommand(true), newIssueCommand(false), newInspectCommand(),
		newInstallCommand(false), newInstallCommand(true), newCRLCommand(true), newCRLCommand(false))

	return &cmd
}

func newCRLCommand(revoke bool) *cobra.Command {
	var (
		cmd  cobra.Command
		dir  string
		leaf string
	)

	cmd.Use = "crl"
	cmd.Short = "Create or refresh the signed ca.crl.pem without dropping revocations"
	cmd.Args = cobra.NoArgs
	cmd.Flags().StringVar(&dir, "ca-dir", "", "signing directory containing ca.pem and ca.key (required)")

	if revoke {
		cmd.Use = "revoke"
		cmd.Short = "Revoke a leaf certificate and update ca.crl.pem"
		cmd.Flags().StringVar(&leaf, "cert", "", "certificate to revoke (required)")
	}

	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if revoke && leaf == "" {
			return errMissingRevokeCert
		}

		list, err := certificates.UpdateCRL(dir, leaf)
		if err != nil {
			return fmt.Errorf("update CRL: %w", err)
		}

		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "CRL: %s/ca.crl.pem\nNumber: %s\nRevoked: %d\nNext update: %s\n",
			dir, list.Number, len(list.RevokedCertificateEntries), list.NextUpdate.Format(time.RFC3339))

		return nil
	}

	return &cmd
}

func newIssueCommand(createCA bool) *cobra.Command {
	const caDays, leafDays = 3650, 90

	var (
		cmd cobra.Command
		req certificates.Request
		dir string
	)

	days := leafDays

	if createCA {
		cmd.Use = "init-ca"
		cmd.Short = "Create a signing CA in a new private directory"
		cmd.Args = cobra.NoArgs
		days = caDays
	} else {
		cmd.Use = "issue server|client"
		cmd.Short = "Issue a new identity with a fresh private key"
		cmd.Args = cobra.ExactArgs(1)
		cmd.Flags().StringVar(&dir, "ca-dir", "", "signing directory containing ca.pem and ca.key (required)")
	}

	cmd.Flags().StringVar(&req.Name, "name", "", "identity name; server DNS name or IP (required)")
	cmd.Flags().StringVar(&req.Output, "out", "", "new output directory (required)")
	cmd.Flags().IntVar(&req.Days, "days", days, "validity in days")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		var err error
		if createCA {
			err = certificates.InitCA(req)
		} else {
			err = certificates.Issue(req, args[0], dir)
		}

		if err != nil {
			return fmt.Errorf("create identity: %w", err)
		}

		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Created certificate and private key in %s\n", req.Output)

		return nil
	}

	return &cmd
}

func newInstallCommand(rotate bool) *cobra.Command {
	var (
		cmd cobra.Command
		src certificates.Installation
	)

	cmd.Use = "install server|client"
	cmd.Short = "Install mTLS credentials without overwriting existing files"

	if rotate {
		cmd.Use = "rotate server|client"
		cmd.Short = "Replace existing mTLS credentials; restart the service afterwards"
	}

	cmd.Args = cobra.ExactArgs(1)
	cmd.Flags().StringVar(&src.Dir, "dir", "/etc/usb-quic", "service configuration directory")
	cmd.Flags().StringVar(&src.Cert, "cert", "", "local PEM chain (required)")
	cmd.Flags().StringVar(&src.Key, "key", "", "local PEM private key (required)")
	cmd.Flags().StringVar(&src.PeerCA, "peer-ca", "", "trusted CA bundle for the opposite role (required)")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		err := certificates.Install(src, args[0], rotate)
		if err != nil {
			return fmt.Errorf("install credentials: %w", err)
		}

		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Installed %s credentials in %s\n", args[0], src.Dir)

		return nil
	}

	return &cmd
}

func newInspectCommand() *cobra.Command {
	var cmd cobra.Command

	cmd.Use = "inspect FILE"
	cmd.Short = "Show PEM certificate details and validity"
	cmd.Args = cobra.ExactArgs(1)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		certs, err := certificates.Read(args[0])
		if err != nil {
			return fmt.Errorf("inspect: %w", err)
		}

		now := time.Now()

		for _, cert := range certs {
			status := "within validity period"

			switch {
			case now.Before(cert.NotBefore):
				status = "not yet valid"
			case now.After(cert.NotAfter):
				status = "expired"
			}

			_, _ = fmt.Fprintf(cmd.OutOrStdout(),
				"Subject: %q\nIssuer: %q\nCA: %t\nSerial: %X\nDNS: %q\nIP: %v\n"+
					"Not before: %s\nNot after: %s\nStatus: %s\nSHA-256: %X\n",
				cert.Subject.String(), cert.Issuer.String(), cert.IsCA, cert.SerialNumber, cert.DNSNames, cert.IPAddresses,
				cert.NotBefore.Format(time.RFC3339), cert.NotAfter.Format(time.RFC3339), status, sha256.Sum256(cert.Raw))
		}

		return nil
	}

	return &cmd
}
