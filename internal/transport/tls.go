package transport

import (
	"crypto/tls"
	"crypto/x509"
)

// Separate ALPN identifiers prevent silent downgrade from mutual authentication.
const (
	TLSProtocol       = "usb-quic/1"
	MutualTLSProtocol = "usb-quic-mtls/1"
)

// ClientTLS builds the verified client configuration shared by the proxy and doctor.
func ClientTLS(name string, roots *x509.CertPool, identity []tls.Certificate) *tls.Config {
	protocol := TLSProtocol
	if len(identity) > 0 {
		protocol = MutualTLSProtocol
	}

	//nolint:exhaustruct_v5 // Keep standard verification and TLS defaults.
	return &tls.Config{
		MinVersion:   tls.VersionTLS13,
		ServerName:   name,
		RootCAs:      roots,
		Certificates: identity,
		NextProtos:   []string{protocol},
	}
}
