package di

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"os"
	"time"

	"usb-quic/internal/certificates"
	"usb-quic/internal/config"
)

// Separate ALPN identifiers prevent a configured mTLS client from silently
// connecting to a server configured for one-way authentication.
const (
	tlsProto  = "usb-quic/1"
	mtlsProto = "usb-quic-mtls/1"
)

var (
	errTCPWithTLS   = errors.New("TLS options require a QUIC transport")
	errMixedTLS     = errors.New("--insecure-dev-tls cannot be combined with --tls-* options")
	errServerFlags  = errors.New("--tls-client-ca and --tls-server-only require quic-server")
	errClientFlags  = errors.New("--tls-ca and --tls-server-name require quic-client")
	errClientPolicy = errors.New("choose --tls-client-ca for mTLS or --tls-server-only for unauthenticated clients")
	errKeyPair      = errors.New("both --tls-cert and --tls-key are required")
	errServerName   = errors.New("missing server identity: specify --tls-server-name or a QUIC host")
	errNoCAs        = errors.New("no valid PEM certificates in CA file")
	errCertTime     = errors.New("local TLS certificate is expired or not yet valid")
	errCRLCA        = errors.New("--tls-crl requires --tls-ca on clients or --tls-client-ca on servers")
)

func serverIdentity(cfg config.Daemon) (string, error) {
	if cfg.TLS.ClientCA != "" || cfg.TLS.ServerOnly {
		return "", errServerFlags
	}

	if cfg.TLS.ServerName != "" {
		return cfg.TLS.ServerName, nil
	}

	host, _, err := net.SplitHostPort(cfg.QUICAddr)
	if err != nil {
		return "", fmt.Errorf("parse --quic-server: %w", err)
	}

	if host == "" {
		return "", errServerName
	}

	return host, nil
}

func clientTLSConfig(cfg config.Daemon) (*tls.Config, error) {
	opts := cfg.TLS
	if cfg.DevInsecureTLS {
		if opts != config.DefaultTLS() {
			return nil, errMixedTLS
		}

		//nolint:exhaustruct_v5 // Explicit development mode only.
		return &tls.Config{
			MinVersion:         tls.VersionTLS13,
			InsecureSkipVerify: true, //nolint:gosec // Explicit development mode only.
			NextProtos:         []string{devNextProto},
		}, nil
	}

	name, err := serverIdentity(cfg)
	if err != nil {
		return nil, err
	}

	//nolint:exhaustruct_v5 // Use standard certificate verification and system roots by default.
	client := &tls.Config{
		MinVersion: tls.VersionTLS13,
		ServerName: name,
		NextProtos: []string{tlsProto},
	}

	if opts.CA != "" {
		roots, err := loadCAs(opts.CA)
		if err != nil {
			return nil, err
		}

		client.RootCAs = roots
	}

	if opts.Cert != "" || opts.Key != "" {
		cert, err := loadIdentity(opts)
		if err != nil {
			return nil, err
		}

		client.Certificates = []tls.Certificate{cert}
		client.NextProtos = []string{mtlsProto}
	}

	return withRevocations(client, opts.CRL, opts.CA)
}

func serverTLSConfig(cfg config.Daemon) (*tls.Config, error) {
	opts := cfg.TLS
	if cfg.DevInsecureTLS {
		if opts != config.DefaultTLS() {
			return nil, errMixedTLS
		}

		return devServerTLSConfig()
	}

	if opts.CA != "" || opts.ServerName != "" {
		return nil, errClientFlags
	}

	if opts.ServerOnly == (opts.ClientCA != "") {
		return nil, errClientPolicy
	}

	cert, err := loadIdentity(opts)
	if err != nil {
		return nil, err
	}

	//nolint:exhaustruct_v5 // Other TLS settings use secure defaults.
	server := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{cert},
		NextProtos:   []string{tlsProto},
	}

	if !opts.ServerOnly {
		roots, err := loadCAs(opts.ClientCA)
		if err != nil {
			return nil, err
		}

		server.ClientAuth = tls.RequireAndVerifyClientCert
		server.ClientCAs = roots
		server.NextProtos = []string{mtlsProto}
	}

	return withRevocations(server, opts.CRL, opts.ClientCA)
}

func withRevocations(cfg *tls.Config, path, caPath string) (*tls.Config, error) {
	if path == "" {
		return cfg, nil
	}

	if caPath == "" {
		return nil, errCRLCA
	}

	policy, err := certificates.LoadRevocations(path, caPath)
	if err != nil {
		return nil, fmt.Errorf("load --tls-crl: %w", err)
	}

	cfg.VerifyConnection = func(state tls.ConnectionState) error {
		return policy.Check(state.VerifiedChains)
	}

	return cfg, nil
}

func loadIdentity(opts config.TLS) (tls.Certificate, error) {
	if opts.Cert == "" || opts.Key == "" {
		return tls.Certificate{}, errKeyPair
	}

	cert, err := tls.LoadX509KeyPair(opts.Cert, opts.Key)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("load TLS identity %q: %w", opts.Cert, err)
	}

	now := time.Now()

	for _, der := range cert.Certificate {
		parsed, err := x509.ParseCertificate(der)
		if err != nil {
			return tls.Certificate{}, fmt.Errorf("parse TLS chain %q: %w", opts.Cert, err)
		}

		if now.Before(parsed.NotBefore) || now.After(parsed.NotAfter) {
			return tls.Certificate{}, fmt.Errorf("%w: %q", errCertTime, opts.Cert)
		}
	}

	return cert, nil
}

func loadCAs(path string) (*x509.CertPool, error) {
	data, err := os.ReadFile(path) //nolint:gosec // Operator-supplied local trust bundle.
	if err != nil {
		return nil, fmt.Errorf("read TLS CA bundle: %w", err)
	}

	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(data) {
		return nil, fmt.Errorf("%w: %q", errNoCAs, path)
	}

	return roots, nil
}
