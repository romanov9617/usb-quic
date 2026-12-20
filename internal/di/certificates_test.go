package di

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"usb-quic/internal/adapter/delivery/cli"
	"usb-quic/internal/config"
)

func runCert(t *testing.T, success bool, args ...string) string {
	t.Helper()

	var output bytes.Buffer

	cmd := cli.NewRootCommand(nil, &output, nil)
	cmd.SetArgs(append([]string{"cert"}, args...))

	err := cmd.Execute()
	if (err == nil) != success {
		t.Fatalf("cert %v: expected success=%t, got %v", args, success, err)
	}

	return output.String()
}

func TestQUICRevocations(t *testing.T) {
	t.Parallel()

	const (
		caDir = "--ca-dir"
		crl   = "ca.crl.pem"
		host  = "gateway.example"
	)

	dir := t.TempDir()
	clients := filepath.Join(dir, "clients")
	servers := filepath.Join(dir, "servers")
	gateway := filepath.Join(dir, "gateway")

	runCert(t, true, "init-ca", "--name", "Clients", "--out", clients)
	runCert(t, true, "init-ca", "--name", "Servers", "--out", servers)
	runCert(t, true, "issue", "server", caDir, servers, "--name", host, "--out", gateway)
	runCert(t, true, "crl", caDir, clients)
	runCert(t, true, "crl", caDir, servers)

	var server config.Daemon

	server.TLS.Cert = filepath.Join(gateway, "server.pem")
	server.TLS.Key = filepath.Join(gateway, "server.key")
	server.TLS.ClientCA = filepath.Join(clients, "ca.pem")
	server.TLS.CRL = filepath.Join(clients, crl)

	issue := func(name string) config.Daemon {
		t.Helper()

		out := filepath.Join(dir, name)
		runCert(t, true, "issue", "client", caDir, clients, "--name", name, "--out", out)

		var cfg config.Daemon

		cfg.TLS.Cert = filepath.Join(out, "client.pem")
		cfg.TLS.Key = filepath.Join(out, "client.key")
		cfg.TLS.CA = filepath.Join(servers, "ca.pem")
		cfg.TLS.CRL = filepath.Join(servers, crl)
		cfg.QUICAddr = host + ":4242"

		return cfg
	}

	first := issue("first")
	second := issue("second")

	checkHandshake(t, server, first, true)
	runCert(t, false, "revoke", caDir, clients, "--cert", server.TLS.Cert)
	runCert(t, false, "revoke", caDir, clients)
	runCert(t, true, "revoke", caDir, clients, "--cert", first.TLS.Cert)
	checkHandshake(t, server, first, false)
	checkHandshake(t, server, second, true)
	runCert(t, true, "revoke", caDir, clients, "--cert", second.TLS.Cert)
	runCert(t, true, "crl", caDir, clients)
	checkHandshake(t, server, first, false)
	checkHandshake(t, server, second, false)

	third := issue("third")
	checkHandshake(t, server, third, true)
	runCert(t, true, "revoke", caDir, servers, "--cert", server.TLS.Cert)
	checkHandshake(t, server, third, false)

	server.TLS.CRL = third.TLS.CRL

	_, err := serverTLSConfig(server)
	if err == nil {
		t.Fatal("server accepted a CRL signed by the wrong CA")
	}
}

func TestCredentialLifecycle(t *testing.T) {
	t.Parallel()

	const (
		serverRole = "server"
		clientRole = "client"
		serverKey  = "server.key"
		serverPEM  = "server.pem"
		host       = "usb.lab.example"
	)

	dir := t.TempDir()
	serverCA := filepath.Join(dir, "server-ca")
	clientCA := filepath.Join(dir, "client-ca")
	first := filepath.Join(dir, "first")
	next := filepath.Join(dir, "next")
	device := filepath.Join(dir, "device")
	service := filepath.Join(dir, "etc")
	peerCA := filepath.Join(clientCA, "ca.pem")

	runCert(t, true, "init-ca", "--name", "Server CA", "--out", serverCA)
	runCert(t, true, "init-ca", "--name", "Client CA", "--out", clientCA)
	runCert(t, false, "init-ca", "--name", "Replace CA", "--out", serverCA)
	runCert(t, true, "issue", clientRole, "--name", "laptop", "--ca-dir", clientCA, "--out", device)
	runCert(t, true, "issue", serverRole, "--name", host, "--ca-dir", serverCA, "--out", first)
	runCert(t, true, "issue", serverRole, "--name", host, "--ca-dir", serverCA, "--out", next)

	install := func(action, certDir, keyDir string, success bool) {
		t.Helper()
		runCert(t, success, action, serverRole, "--dir", service, "--peer-ca", peerCA,
			"--cert", filepath.Join(certDir, serverPEM), "--key", filepath.Join(keyDir, serverKey))
	}

	install("rotate", first, first, false)
	install("install", first, first, true)
	install("install", next, next, false)
	runCert(t, true, "install", clientRole, "--dir", service, "--peer-ca", filepath.Join(serverCA, "ca.pem"),
		"--cert", filepath.Join(device, "client.pem"), "--key", filepath.Join(device, "client.key"))

	var server, client config.Daemon

	server.TLS.Cert = filepath.Join(service, serverPEM)
	server.TLS.Key = filepath.Join(service, serverKey)
	server.TLS.ClientCA = filepath.Join(service, "client-ca.pem")
	client.TLS.Cert = filepath.Join(service, "client.pem")
	client.TLS.Key = filepath.Join(service, "client.key")
	client.TLS.CA = filepath.Join(service, "server-ca.pem")
	client.QUICAddr = host + ":4242"
	checkHandshake(t, server, client, true)

	before := runCert(t, true, "inspect", server.TLS.Cert)
	if !strings.Contains(before, host) || !strings.Contains(before, "Not after:") {
		t.Fatalf("missing certificate details: %s", before)
	}

	install("rotate", next, first, false)

	if got := runCert(t, true, "inspect", server.TLS.Cert); got != before {
		t.Fatal("invalid update changed installed certificate")
	}

	install("rotate", next, next, true)
	checkHandshake(t, server, client, true)

	if got := runCert(t, true, "inspect", server.TLS.Cert); got == before {
		t.Fatal("rotation did not change the certificate")
	}

	info, err := os.Stat(server.TLS.Key)
	if err != nil {
		t.Fatal(err)
	}

	if info.Mode().Perm() != 0o600 {
		t.Fatalf("private key mode: %s", info.Mode())
	}
}
