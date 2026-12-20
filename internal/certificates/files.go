package certificates

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"
)

const (
	certificatePEM = "CERTIFICATE"
	dirMode        = 0o700
	fileMode       = 0o600
)

var (
	errPEM      = errors.New("expected a PEM certificate or bundle")
	errValidity = errors.New("certificate expired or not yet valid")
	errFile     = errors.New("expected an existing regular file for rotation")
)

// Read parses a PEM chain or trust bundle, including expired certificates.
func Read(path string) ([]*x509.Certificate, error) {
	data, err := os.ReadFile(path) //nolint:gosec // Explicit operator input.
	if err != nil {
		return nil, fmt.Errorf("read certificates: %w", err)
	}

	var certs []*x509.Certificate

	for len(bytes.TrimSpace(data)) > 0 {
		block, rest := pem.Decode(data)
		if block == nil || block.Type != certificatePEM {
			return nil, fmt.Errorf("%w: %s", errPEM, path)
		}

		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}

		certs = append(certs, cert)
		data = rest
	}

	if len(certs) == 0 {
		return nil, errPEM
	}

	return certs, nil
}

func bundle(path string, caOnly bool) ([]byte, error) {
	certs, err := Read(path)
	if err != nil {
		return nil, err
	}

	now := time.Now()

	var data []byte

	for index, cert := range certs {
		if cert.IsCA != (caOnly || index > 0) {
			return nil, fmt.Errorf("%w: %s", errIdentity, path)
		}

		if now.Before(cert.NotBefore) || now.After(cert.NotAfter) {
			return nil, fmt.Errorf("%w: %s", errValidity, path)
		}

		block := pem.Block{Type: certificatePEM, Headers: nil, Bytes: cert.Raw}
		data = append(data, pem.EncodeToMemory(&block)...)
	}

	return data, nil
}

// Installation supplies the local identity and trust bundle for the opposite role.
type Installation struct {
	Dir    string
	Cert   string
	Key    string
	PeerCA string
}

// Install writes the three files consumed by the packaged systemd service.
func Install(src Installation, role string, rotate bool) error {
	if role != server && role != client {
		return errRole
	}

	chain, err := bundle(src.Cert, false)
	if err != nil {
		return err
	}

	key, err := os.ReadFile(src.Key)
	if err != nil {
		return fmt.Errorf("read key: %w", err)
	}

	err = validateIdentity(chain, key, role)
	if err != nil {
		return err
	}

	roots, err := bundle(src.PeerCA, true)
	if err != nil {
		return err
	}

	peer := server
	if role == server {
		peer = client
	}

	files := map[string][]byte{role + ".pem": chain, role + ".key": key, peer + "-ca.pem": roots}

	return publish(src.Dir, files, rotate)
}

func validateIdentity(chain, key []byte, role string) error {
	block, rest := pem.Decode(key)
	if block == nil || len(bytes.TrimSpace(rest)) != 0 {
		return errIdentity
	}

	pair, err := tls.X509KeyPair(chain, key)
	if err != nil {
		return fmt.Errorf("check key pair: %w", err)
	}

	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return fmt.Errorf("parse leaf: %w", err)
	}

	return CheckRole(leaf, role)
}

// CheckRole validates leaf usage and server subject alternative names.
func CheckRole(leaf *x509.Certificate, role string) error {
	if leaf.IsCA || (role != client && role != server) {
		return errIdentity
	}

	usage := x509.ExtKeyUsageClientAuth
	if role == server {
		usage = x509.ExtKeyUsageServerAuth

		if len(leaf.IPAddresses)+len(leaf.DNSNames) == 0 {
			return errDNS
		}
	}

	if len(leaf.ExtKeyUsage) > 0 && !slices.Contains(leaf.ExtKeyUsage, usage) &&
		!slices.Contains(leaf.ExtKeyUsage, x509.ExtKeyUsageAny) {
		return errIdentity
	}

	return nil
}

func writeNew(dir string, files map[string][]byte) error {
	err := os.Mkdir(dir, dirMode)
	if err != nil {
		return fmt.Errorf("create new certificate directory: %w", err)
	}

	for name, data := range files {
		err = os.WriteFile(filepath.Join(dir, name), data, fileMode)
		if err != nil {
			_ = os.RemoveAll(dir)

			return fmt.Errorf("write %s: %w", name, err)
		}
	}

	return nil
}

// Stage on the same filesystem. A fixed staging name serializes CLI updates.
func publish(dir string, files map[string][]byte, rotate bool) error {
	err := os.MkdirAll(dir, dirMode)
	if err != nil {
		return fmt.Errorf("create destination: %w", err)
	}

	stage := filepath.Join(dir, ".cert-update")

	err = writeNew(stage, files)
	if err != nil {
		return err
	}

	var changed []string

	for name := range files {
		err = publishOne(dir, stage, name, rotate)
		if err != nil {
			break
		}

		changed = append(changed, name)
	}

	if err != nil {
		for _, name := range changed {
			dest := filepath.Join(dir, name)

			var undo error
			if rotate {
				undo = os.Rename(filepath.Join(stage, name+".old"), dest)
			} else {
				undo = os.Remove(dest)
			}

			if undo != nil {
				return fmt.Errorf("rollback failed; inspect %s: %w", stage, errors.Join(err, undo))
			}
		}
	}

	return errors.Join(err, os.RemoveAll(stage))
}

func publishOne(dir, stage, name string, rotate bool) error {
	dest := filepath.Join(dir, name)
	src := filepath.Join(stage, name)

	if !rotate {
		return os.Link(src, dest) //nolint:wrapcheck // LinkError includes both paths.
	}

	info, err := os.Lstat(dest)
	if err != nil {
		return fmt.Errorf("rotate %s: %w", name, err)
	}

	if !info.Mode().IsRegular() {
		return fmt.Errorf("%w: %s", errFile, dest)
	}

	err = os.Link(dest, src+".old")
	if err != nil {
		return fmt.Errorf("back up %s: %w", name, err)
	}

	err = os.Rename(src, dest)
	if err != nil {
		return fmt.Errorf("replace %s: %w", name, err)
	}

	return nil
}
