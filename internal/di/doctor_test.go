package di

import (
	"context"
	"io"
	"path/filepath"
	"testing"

	"github.com/quic-go/quic-go"

	"usb-quic/internal/adapter/usbip"
	"usb-quic/internal/config"
	"usb-quic/internal/doctor"
	"usb-quic/internal/transport"
	"usb-quic/internal/tunnel"
)

func TestDoctorMutualTLS(t *testing.T) {
	t.Parallel()

	const host = "gateway.example"

	dir := t.TempDir()
	caDir := filepath.Join(dir, "ca")
	roots := filepath.Join(caDir, "ca.pem")
	server := filepath.Join(dir, "server")
	client := filepath.Join(dir, "client")
	service := filepath.Join(dir, "service")
	serverCert := filepath.Join(server, "server.pem")

	runCert(t, true, "init-ca", "--name", "Doctor CA", "--out", caDir)
	runCert(t, true, "issue", "server", "--ca-dir", caDir, "--name", host, "--out", server)
	runCert(t, true, "issue", "client", "--ca-dir", caDir, "--name", "device", "--days", "7", "--out", client)
	runCert(t, true, "install", "client", "--dir", service, "--peer-ca", roots,
		"--cert", filepath.Join(client, "client.pem"), "--key", filepath.Join(client, "client.key"))
	runCert(t, true, "crl", "--ca-dir", caDir)

	var cfg config.Daemon

	cfg.TLS.ClientCA = roots
	cfg.TLS.Cert = serverCert
	cfg.TLS.Key = filepath.Join(server, "server.key")

	serverTLS, err := serverTLSConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}

	listener, err := quic.ListenAddr("127.0.0.1:0", serverTLS, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	go func() {
		_ = transport.ServeQUICListener(ctx, listener, transport.StreamHandlerFunc(replyToDoctor))
	}()

	opts := doctor.Options{
		Server: false, CertDir: service, QUICServer: listener.Addr().String(), ServerName: host,
		Endpoint: usbip.Endpoint{Host: "127.0.0.1", Port: 0}, CRL: filepath.Join(caDir, "ca.crl.pem"),
	}

	const probe = "QUIC + mTLS"

	report := doctor.Run(ctx, opts)
	requireStatus(t, report, "TLS", doctor.Warning)
	requireStatus(t, report, probe, doctor.Passed)

	opts.ServerName = "wrong.example"
	requireStatus(t, doctor.Run(ctx, opts), probe, doctor.Failure)

	opts.ServerName = host

	runCert(t, true, "revoke", "--ca-dir", caDir, "--cert", serverCert)
	requireStatus(t, doctor.Run(ctx, opts), probe, doctor.Failure)

	opts.CRL = filepath.Join(dir, "absent.pem")
	report = doctor.Run(ctx, opts)
	requireStatus(t, report, "CRL", doctor.Failure)
	requireStatus(t, report, probe, doctor.Skipped)
}

func requireStatus(t *testing.T, report []doctor.Check, id, want string) {
	t.Helper()

	for _, check := range report {
		if check.ID != id {
			continue
		}

		if check.Status != want {
			t.Fatalf("%s: got %s (%v), want %s", id, check.Status, check.Err, want)
		}

		return
	}

	t.Fatalf("missing check %s", id)
}

func replyToDoctor(_ context.Context, stream tunnel.Endpoint) error {
	defer func() { _ = stream.Close() }()

	var request [8]byte

	_, err := io.ReadFull(stream, request[:])
	if err != nil {
		return err
	}

	if request != [8]byte{0x01, 0x11, 0x80, 0x05} {
		return io.ErrUnexpectedEOF
	}

	response := [12]byte{0x01, 0x11, 0, 0x05}
	_, err = stream.Write(response[:])

	return err
}
