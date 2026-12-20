// Package certificates manages PEM identities for usb-quicd.
package certificates

import (
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"time"
)

const (
	authority = "ca"
	server    = "server"
	client    = "client"
	day       = 24 * time.Hour
	maxDays   = 3650
)

var (
	errRole     = errors.New("role must be server or client")
	errName     = errors.New("provide a non-empty --name and --out; validity must be 1..3650 days")
	errDNS      = errors.New("server name must be a DNS hostname or IP address")
	errIssuer   = errors.New("expected a valid signing CA with enough remaining lifetime")
	errIdentity = errors.New("certificate does not match the requested role")
)

// Request describes a new identity. Output must be a new directory.
type Request struct {
	Name   string
	Output string
	Days   int
}

func (req Request) template() (*x509.Certificate, error) {
	if strings.TrimSpace(req.Name) == "" || req.Output == "" || req.Days < 1 || req.Days > maxDays {
		return nil, errName
	}

	now := time.Now().UTC()

	var cert x509.Certificate

	cert.Subject.CommonName = req.Name
	cert.NotBefore = now.Add(-time.Minute)
	cert.NotAfter = now.Add(time.Duration(req.Days) * day)
	cert.BasicConstraintsValid = true

	return &cert, nil
}

// InitCA creates a self-signed authority that can only issue leaf certificates.
func InitCA(req Request) error {
	cert, err := req.template()
	if err != nil {
		return err
	}

	cert.IsCA = true
	cert.MaxPathLenZero = true
	cert.KeyUsage = x509.KeyUsageCertSign | x509.KeyUsageCRLSign

	return generate(req.Output, authority, cert, cert, nil)
}

// Issue creates a fresh key and a certificate limited to one TLS role.
func Issue(req Request, role, caDir string) error {
	if role != server && role != client {
		return errRole
	}

	cert, err := req.template()
	if err != nil {
		return err
	}

	cert.KeyUsage = x509.KeyUsageDigitalSignature
	cert.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}

	if role == server {
		cert.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}

		err = setServerName(cert, req.Name)
		if err != nil {
			return err
		}
	}

	issuer, signer, err := loadIssuer(caDir, cert.NotAfter)
	if err != nil {
		return err
	}

	return generate(req.Output, role, cert, issuer, signer)
}

func setServerName(cert *x509.Certificate, name string) error {
	if addr := net.ParseIP(name); addr != nil {
		cert.IPAddresses = []net.IP{addr}

		return nil
	}

	const maxHost, maxLabel = 253, 63

	if len(name) > maxHost {
		return errDNS
	}

	for label := range strings.SplitSeq(name, ".") {
		if len(label) == 0 || len(label) > maxLabel || label[0] == '-' || label[len(label)-1] == '-' {
			return errDNS
		}

		for _, char := range label {
			if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-", char) {
				return errDNS
			}
		}
	}

	cert.DNSNames = []string{name}

	return nil
}

func loadIssuer(dir string, expiry time.Time) (*x509.Certificate, crypto.Signer, error) {
	if dir == "" {
		return nil, nil, errIssuer
	}

	pair, err := tls.LoadX509KeyPair(filepath.Join(dir, "ca.pem"), filepath.Join(dir, "ca.key"))
	if err != nil {
		return nil, nil, fmt.Errorf("load signing CA: %w", err)
	}

	issuer, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, nil, fmt.Errorf("parse signing CA: %w", err)
	}

	signer, ok := pair.PrivateKey.(crypto.Signer)
	if !ok || !issuer.IsCA || issuer.KeyUsage&x509.KeyUsageCertSign == 0 ||
		time.Now().Before(issuer.NotBefore) || expiry.Truncate(time.Second).After(issuer.NotAfter) {
		return nil, nil, errIssuer
	}

	return issuer, signer, nil
}

func generate(dir, role string, cert, issuer *x509.Certificate, signer crypto.Signer) error {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return fmt.Errorf("generate identity: %w", err)
	}

	if signer == nil {
		signer = private
	}

	// CreateCertificate generates a random serial number when SerialNumber is nil.
	der, err := x509.CreateCertificate(rand.Reader, cert, issuer, public, signer)
	if err != nil {
		return fmt.Errorf("issue certificate: %w", err)
	}

	key, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		return fmt.Errorf("encode private key: %w", err)
	}

	return writeNew(dir, map[string][]byte{
		role + ".pem": pem.EncodeToMemory(&pem.Block{Type: certificatePEM, Headers: nil, Bytes: der}),
		role + ".key": pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Headers: nil, Bytes: key}),
	})
}
