package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"usb-quic/internal/adapter/delivery/tui"
	"usb-quic/internal/adapter/usbip"
	"usb-quic/internal/adapter/usbiphost"
	"usb-quic/internal/certificates"
	"usb-quic/internal/doctor"
)

const (
	serverRole = "server"
	clientRole = "client"
)

var errTUIRole = errors.New("tui: choose server or client")

type dashboard struct {
	Runtime

	lang tui.Language
}

func newTUICommand(runtime Runtime, opts *rootOptions) *cobra.Command {
	var (
		cmd      cobra.Command
		probe    doctor.Options
		language string
	)

	cmd.Use = "tui [server|client]"
	cmd.Short = "Open the server or client dashboard"
	cmd.Args = cobra.MaximumNArgs(1)
	cmd.SetHelpTemplate(`usage: {{.UseLine}}
{{.Short}}. Omit the role to choose it interactively.
{{.LocalFlags.FlagUsages}}      --tcp-port int   USB/IP TCP port (default 3240)
`)
	registerProbeFlags(&cmd, &probe)
	cmd.Flags().StringVar(&language, "lang", "auto", "interface language: auto, en, ru")
	englishHelp := cmd.HelpFunc()
	cmd.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		lang, err := tui.ResolveLanguage(language)
		if err != nil || !lang.Russian() {
			englishHelp(cmd, args)

			return
		}

		_, _ = fmt.Fprint(cmd.OutOrStdout(), `Использование: usb-quic tui [server|client] [параметры]
Откройте панель сервера или клиента. Без аргументов появится меню выбора роли.

  -r, --remote HOST    Адрес USB/IP или локального прокси (127.0.0.1)
      --tcp-port PORT  TCP-порт USB/IP (3240)
      --cert-dir DIR   Каталог сертификатов (/etc/usb-quic)
      --quic-server HOST:PORT  Диагностика QUIC и mTLS на клиенте
      --tls-server-name NAME   Ожидаемое имя сервера для диагностики
      --tls-crl FILE           Обязательный CRL для диагностики
      --lang LANG      Язык интерфейса: auto, ru, en (по умолчанию auto)
  -h, --help           Справка
`)
	})
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		lang, err := tui.ResolveLanguage(language)
		if err != nil {
			return fmt.Errorf("tui: %w", err)
		}

		role := ""
		if len(args) > 0 {
			role = args[0]
			if role != serverRole && role != clientRole {
				return errTUIRole
			}
		}

		probe.Endpoint.Port = opts.tcpPort
		panels := dashboard{Runtime: runtime, lang: lang}.panels(probe)

		return tui.Run(cmd.Context(), cmd.InOrStdin(), cmd.OutOrStdout(), panels, role, lang)
	}

	return &cmd
}

func (runtime dashboard) panels(probe doctor.Options) []tui.Panel {
	endpoint, certDir := probe.Endpoint, probe.CertDir

	return []tui.Panel{
		{
			Role: serverRole, Source: runtime.lang.Text("Local USB") + "  /  usbip-host",
			Tabs: []tui.Tab{
				{Name: "Devices", Empty: "No local USB devices found", Load: runtime.localRows(false), CertDir: ""},
				{Name: "Exported", Empty: "No devices bound to usbip-host", Load: runtime.localRows(true), CertDir: ""},
				runtime.certificateTab(certDir, serverRole, clientRole),
				doctorTab(probe, true, runtime.lang),
			},
		},
		{
			Role: clientRole, Source: "USB/IP  /  " + endpoint.TCPAddress().Host,
			Tabs: []tui.Tab{
				{Name: "Remote", Empty: "No devices exported by this host", Load: runtime.remoteRows(endpoint), CertDir: ""},
				{Name: "Ports", Empty: "No imported USB devices", Load: runtime.portRows, CertDir: ""},
				runtime.certificateTab(certDir, clientRole, serverRole),
				doctorTab(probe, false, runtime.lang),
			},
		},
	}
}

func (runtime dashboard) usbName(vendor, product uint16) string {
	maker, model := runtime.LookupUSBID(vendor, product)
	name := strings.TrimSpace(maker + " " + model)

	if name == "" {
		return fmt.Sprintf(runtime.lang.Text("USB device %04x:%04x"), vendor, product)
	}

	return name
}

func (runtime dashboard) deviceRow(device usbip.Device) tui.Item {
	var row tui.Item

	row.ID = device.BusID
	row.Name = runtime.usbName(device.IDVendor, device.IDProduct)
	class := usbClassDescription(device.BDeviceClass, device.BDeviceSubClass, device.BDeviceProtocol)

	parts := strings.Split(class, " / ")
	for index, part := range parts {
		parts[index] = runtime.lang.Text(part)
	}

	row.Detail = fmt.Sprintf("%04x:%04x  ·  %s  ·  %s", device.IDVendor, device.IDProduct,
		runtime.lang.Text(usbSpeedDescription(int(device.Speed))), strings.Join(parts, " / "))

	return row
}

func (runtime dashboard) localRows(exportedOnly bool) tui.Loader {
	return func(ctx context.Context) ([]tui.Item, error) {
		devices, err := runtime.ListLocal(ctx)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", runtime.lang.Text("list local USB"), err)
		}

		rows := make([]tui.Item, 0, len(devices))
		for _, device := range devices {
			exported, err := usbiphost.IsExported(device.Path)
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", runtime.lang.Text("check"), device.BusID, err)
			}

			if exportedOnly && !exported {
				continue
			}

			row := runtime.deviceRow(device)
			row.Status, row.Action = "Local", "Export"
			change := runtime.BindLocal
			done := "Exported %s"

			if exported {
				row.Status, row.Action = "Exported", "Stop export"
				change = BindLocalFunc(runtime.UnbindLocal)
				done = "Stopped exporting %s"
			}

			row.Apply = func(ctx context.Context) (string, error) {
				err := change(ctx, device.BusID)
				if err != nil {
					return "", fmt.Errorf("%s %s: %w", runtime.lang.Text(row.Action), device.BusID, err)
				}

				return fmt.Sprintf(runtime.lang.Text(done), device.BusID), nil
			}
			rows = append(rows, row)
		}

		return rows, nil
	}
}

func (runtime dashboard) remoteRows(endpoint usbip.Endpoint) tui.Loader {
	return func(ctx context.Context) ([]tui.Item, error) {
		devices, err := runtime.ListRemote(ctx, endpoint)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", runtime.lang.Text("list remote USB"), err)
		}

		rows := make([]tui.Item, 0, len(devices))
		for _, device := range devices {
			row := runtime.deviceRow(device)
			row.Status, row.Action = "Remote", "Attach"
			row.Apply = func(ctx context.Context) (string, error) {
				port, err := runtime.AttachRemote(ctx, endpoint, device.BusID)
				if err != nil {
					return "", fmt.Errorf("%s %s: %w", runtime.lang.Text("Attach"), device.BusID, err)
				}

				return fmt.Sprintf(runtime.lang.Text("Attached %s to port %02d"), device.BusID, port), nil
			}
			rows = append(rows, row)
		}

		return rows, nil
	}
}

func (runtime dashboard) portRows(ctx context.Context) ([]tui.Item, error) {
	devices, err := runtime.ListImported(ctx)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", runtime.lang.Text("list ports"), err)
	}

	rows := make([]tui.Item, 0, len(devices))
	for _, device := range devices {
		port := fmt.Sprintf(runtime.lang.Text("Port %02d"), device.Port)
		rows = append(rows, tui.Item{
			ID: port, Name: runtime.usbName(device.IDVendor, device.IDProduct),
			Status: portStatusDescription(device.Status), Action: "Detach",
			Detail: fmt.Sprintf("%04x:%04x  ·  %s  ·  %s:%s/%s", device.IDVendor, device.IDProduct,
				runtime.lang.Text(usbSpeedDescription(device.Speed)), device.RemoteHost, device.RemotePort, device.RemoteBusID),
			Apply: func(ctx context.Context) (string, error) {
				err := runtime.DetachRemote(ctx, device.Port)
				if err != nil {
					return "", fmt.Errorf("%s %s: %w", runtime.lang.Text("Detach"), port, err)
				}

				return fmt.Sprintf(runtime.lang.Text("Detached port %02d"), device.Port), nil
			},
		})
	}

	return rows, nil
}

func (runtime dashboard) certificateTab(dir, role, peer string) tui.Tab {
	const expiryWarning = 30 * 24 * time.Hour

	load := func(_ context.Context) ([]tui.Item, error) {
		var rows []tui.Item

		now := time.Now()

		for _, name := range []string{role + ".pem", peer + "-ca.pem"} {
			certs, err := certificates.Read(filepath.Join(dir, name))
			if err != nil {
				rows = append(rows, tui.Item{ID: name, Name: runtime.lang.Text("Cannot read"), Detail: runtime.lang.Error(err),
					Status: "Unavailable", Action: "", Apply: nil})

				continue
			}

			for _, cert := range certs {
				status := "In date"

				switch {
				case !now.Before(cert.NotAfter):
					status = "Expired"
				case now.Before(cert.NotBefore):
					status = "Not yet valid"
				case cert.NotAfter.Sub(now) <= expiryWarning:
					status = "Expires soon"
				}

				rows = append(rows, tui.Item{
					ID: name, Name: cert.Subject.String(), Status: status, Action: "", Apply: nil,
					Detail: fmt.Sprintf(runtime.lang.Text("Expires %s  ·  Issuer %s  ·  Serial %X"),
						cert.NotAfter.Format(time.DateOnly), cert.Issuer, cert.SerialNumber),
				})
			}
		}

		return rows, nil
	}

	return tui.Tab{Name: "Certificates", Empty: "No service certificates", Load: load, CertDir: dir}
}
