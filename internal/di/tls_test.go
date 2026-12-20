package di

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/quic-go/quic-go"

	"usb-quic/internal/config"
)

func testPEM(t *testing.T, kind string, data []byte) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "test.pem")
	block := pem.Block{Type: kind, Headers: nil, Bytes: data}

	err := os.WriteFile(path, pem.EncodeToMemory(&block), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	return path
}

func testIdentity(t *testing.T, usage x509.ExtKeyUsage, expiry time.Time) (string, string, string) {
	t.Helper()

	caPublic, caKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	var authority x509.Certificate

	authority.SerialNumber = big.NewInt(1)
	authority.Subject.CommonName = "Test CA"
	authority.IsCA = true
	authority.BasicConstraintsValid = true
	authority.KeyUsage = x509.KeyUsageCertSign
	authority.NotBefore = time.Now().Add(-time.Hour)
	authority.NotAfter = time.Now().Add(time.Hour)

	root, err := x509.CreateCertificate(rand.Reader, &authority, &authority, caPublic, caKey)
	if err != nil {
		t.Fatal(err)
	}

	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	var leaf x509.Certificate

	leaf.SerialNumber = big.NewInt(2)
	leaf.DNSNames = []string{"usb.example"}
	leaf.KeyUsage = x509.KeyUsageDigitalSignature
	leaf.ExtKeyUsage = []x509.ExtKeyUsage{usage}
	leaf.NotBefore = authority.NotBefore
	leaf.NotAfter = expiry

	der, err := x509.CreateCertificate(rand.Reader, &leaf, &authority, public, caKey)
	if err != nil {
		t.Fatal(err)
	}

	raw, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}

	return testPEM(t, "CERTIFICATE", der), testPEM(t, "PRIVATE KEY", raw), testPEM(t, "CERTIFICATE", root)
}

func TestQUICAuthentication(t *testing.T) {
	t.Parallel()

	var server, client config.Daemon

	expiry := time.Now().Add(time.Hour)
	server.TLS.Cert, server.TLS.Key, client.TLS.CA = testIdentity(t, x509.ExtKeyUsageServerAuth, expiry)
	client.TLS.Cert, client.TLS.Key, server.TLS.ClientCA = testIdentity(t, x509.ExtKeyUsageClientAuth, expiry)
	client.QUICAddr = "usb.example:4242"

	t.Run("mutual authentication", func(t *testing.T) {
		checkHandshake(t, server, client, true)
	})
	t.Run("server name override", func(t *testing.T) {
		cfg := client
		cfg.QUICAddr = "127.0.0.1:4242"
		cfg.TLS.ServerName = "usb.example"
		checkHandshake(t, server, cfg, true)
	})
	t.Run("wrong server name", func(t *testing.T) {
		cfg := client
		cfg.TLS.ServerName = "other.example"
		checkHandshake(t, server, cfg, false)
	})
	t.Run("untrusted server", func(t *testing.T) {
		cfg := client
		cfg.TLS.CA = server.TLS.ClientCA
		checkHandshake(t, server, cfg, false)
	})
	t.Run("untrusted client", func(t *testing.T) {
		cfg := server
		cfg.TLS.ClientCA = client.TLS.CA
		checkHandshake(t, cfg, client, false)
	})

	oneWay := server
	oneWay.TLS.ServerOnly = true
	oneWay.TLS.ClientCA = ""
	anonymous := client
	anonymous.TLS.Cert, anonymous.TLS.Key = "", ""

	t.Run("server authentication", func(t *testing.T) {
		checkHandshake(t, oneWay, anonymous, true)
	})
	t.Run("no downgrade", func(t *testing.T) {
		checkHandshake(t, oneWay, client, false)
	})
	t.Run("client certificate required", func(t *testing.T) {
		serverTLS, err := serverTLSConfig(server)
		if err != nil {
			t.Fatal(err)
		}

		clientTLS, err := clientTLSConfig(client)
		if err != nil {
			t.Fatal(err)
		}

		// Offer the expected ALPN without presenting credentials.
		clientTLS.Certificates = nil
		handshake(t, serverTLS, clientTLS, false)
	})
}

func checkHandshake(t *testing.T, server, client config.Daemon, allow bool) {
	t.Helper()

	serverTLS, err := serverTLSConfig(server)
	if err != nil {
		t.Fatal(err)
	}

	clientTLS, err := clientTLSConfig(client)
	if err != nil {
		t.Fatal(err)
	}

	if server.TLS.ClientCA != "" && serverTLS.ClientAuth != tls.RequireAndVerifyClientCert {
		t.Fatal("mTLS must require a verified client certificate")
	}

	handshake(t, serverTLS, clientTLS, allow)
}

func handshake(t *testing.T, serverTLS, clientTLS *tls.Config, allow bool) {
	t.Helper()

	listener, err := quic.ListenAddr("127.0.0.1:0", serverTLS, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	conn, err := quic.DialAddr(ctx, listener.Addr().String(), clientTLS, nil)
	if err != nil {
		if allow || ctx.Err() != nil {
			t.Fatal(err)
		}

		return
	}
	defer func() { _ = conn.CloseWithError(0, "") }()

	// TLS 1.3 may report client certificate rejection after DialAddr returns.
	stop := context.AfterFunc(conn.Context(), cancel)
	defer stop()

	peer, err := listener.Accept(ctx)
	if err != nil {
		if allow || !errors.Is(ctx.Err(), context.Canceled) {
			t.Fatal(err)
		}

		return
	}
	defer func() { _ = peer.CloseWithError(0, "") }()

	if !allow {
		t.Fatal("server accepted an unauthorized connection")
	}
}

func TestInvalidTLSSettings(t *testing.T) {
	t.Parallel()

	var cfg config.Daemon

	cfg.QUICAddr = "usb.example:4242"

	_, err := serverTLSConfig(cfg)
	if !errors.Is(err, errClientPolicy) {
		t.Fatalf("missing client policy: %v", err)
	}

	cfg.TLS.ServerOnly = true
	cfg.TLS.ClientCA = "client.pem"

	_, err = serverTLSConfig(cfg)
	if !errors.Is(err, errClientPolicy) {
		t.Fatalf("conflicting client policy: %v", err)
	}

	cfg.DevInsecureTLS = true

	_, err = serverTLSConfig(cfg)
	if !errors.Is(err, errMixedTLS) {
		t.Fatalf("mixed development and production options: %v", err)
	}

	var client config.Daemon

	client.QUICAddr = cfg.QUICAddr
	client.TLS.Cert = "client.pem"

	_, err = clientTLSConfig(client)
	if !errors.Is(err, errKeyPair) {
		t.Fatalf("missing private key: %v", err)
	}

	expired := time.Now().Add(-time.Minute)
	client.TLS.Cert, client.TLS.Key, client.TLS.CA = testIdentity(t, x509.ExtKeyUsageClientAuth, expired)

	_, err = clientTLSConfig(client)
	if !errors.Is(err, errCertTime) {
		t.Fatalf("expired certificate: %v", err)
	}

	client.TLS.CA = client.TLS.Key

	_, err = clientTLSConfig(client)
	if !errors.Is(err, errNoCAs) {
		t.Fatalf("invalid CA file: %v", err)
	}
}
