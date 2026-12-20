package certificates

import (
	"bytes"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"time"
)

const (
	crlFile = "ca.crl.pem"
	crlType = "X509 CRL"
)

var (
	errInvalidCRL = errors.New("expected a signed, numbered full PEM CRL")
	errCRLTime    = errors.New("CRL expired or not yet valid")
	errCRLIssuer  = errors.New("CRL does not match the issuing CA")
	errRevoke     = errors.New("expected a leaf certificate issued by this CA")
	errRevoked    = errors.New("peer certificate revoked")
)

func readCRL(path string) (*x509.RevocationList, error) {
	data, err := os.ReadFile(path) //nolint:gosec // Configured local revocation list.
	if err != nil {
		return nil, fmt.Errorf("read CRL: %w", err)
	}

	block, rest := pem.Decode(data)
	if block == nil || block.Type != crlType || len(bytes.TrimSpace(rest)) != 0 {
		return nil, errInvalidCRL
	}

	list, err := x509.ParseRevocationList(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse CRL: %w", err)
	}

	if !supportedCRL(list) {
		return nil, errInvalidCRL
	}

	return list, nil
}

func supportedCRL(list *x509.RevocationList) bool {
	if list.Number == nil || list.Number.Sign() < 0 || !list.NextUpdate.After(list.ThisUpdate) {
		return false
	}

	// Only direct, complete lists are supported, never scoped or delta CRLs.
	for _, ext := range list.Extensions {
		if ext.Critical || ext.Id.String() == "2.5.29.27" || ext.Id.String() == "2.5.29.28" {
			return false
		}
	}

	return true
}

func signedBy(list *x509.RevocationList, issuer *x509.Certificate) bool {
	return issuer.IsCA && bytes.Equal(list.RawIssuer, issuer.RawSubject) &&
		bytes.Equal(list.AuthorityKeyId, issuer.SubjectKeyId) && list.CheckSignatureFrom(issuer) == nil
}

// Revocations checks leaf certificates against a verified direct issuer's CRL.
type Revocations struct {
	issuer  *x509.Certificate
	expires time.Time
	revoked map[string]bool
}

// LoadRevocations validates a CRL against the explicitly configured peer CA bundle.
func LoadRevocations(path, caPath string) (*Revocations, error) {
	list, err := readCRL(path)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	if now.Before(list.ThisUpdate) || !now.Before(list.NextUpdate) {
		return nil, errCRLTime
	}

	issuers, err := Read(caPath)
	if err != nil {
		return nil, err
	}

	for _, issuer := range issuers {
		if !signedBy(list, issuer) {
			continue
		}

		revoked := make(map[string]bool, len(list.RevokedCertificateEntries))
		for _, entry := range list.RevokedCertificateEntries {
			revoked[entry.SerialNumber.String()] = true
		}

		return &Revocations{issuer: issuer, expires: list.NextUpdate, revoked: revoked}, nil
	}

	return nil, errCRLIssuer
}

// Check requires coverage for the direct issuer in a TLS-verified chain.
func (policy *Revocations) Check(chains [][]*x509.Certificate) error {
	if !time.Now().Before(policy.expires) {
		return errCRLTime
	}

	for _, chain := range chains {
		if len(chain) < 2 || !chain[1].Equal(policy.issuer) {
			continue
		}

		if policy.revoked[chain[0].SerialNumber.String()] {
			return errRevoked
		}

		return nil
	}

	return errCRLIssuer
}

// UpdateCRL re-signs the cumulative list, optionally adding the supplied leaf.
// The signed file is also the CA's persistent revocation history.
func UpdateCRL(dir, leafPath string) (*x509.RevocationList, error) {
	now := time.Now().UTC().Truncate(time.Second)

	issuer, signer, err := loadIssuer(dir, now)
	if err != nil {
		return nil, err
	}

	stage := filepath.Join(dir, ".crl-update")

	err = os.Mkdir(stage, dirMode)
	if err != nil {
		return nil, fmt.Errorf("lock CRL update: %w", err)
	}
	defer func() { _ = os.RemoveAll(stage) }()

	path := filepath.Join(dir, crlFile)

	list, err := nextCRL(path, issuer, now)
	if err != nil {
		return nil, err
	}

	if leafPath != "" {
		err = addRevocation(list, issuer, leafPath)
		if err != nil {
			return nil, err
		}
	}

	der, err := x509.CreateRevocationList(rand.Reader, list, issuer, signer)
	if err != nil {
		return nil, fmt.Errorf("sign CRL: %w", err)
	}

	tmp := filepath.Join(stage, crlFile)
	block := pem.Block{Type: crlType, Headers: nil, Bytes: der}

	err = os.WriteFile(tmp, pem.EncodeToMemory(&block), fileMode)
	if err != nil {
		return nil, fmt.Errorf("stage CRL: %w", err)
	}

	err = os.Rename(tmp, path)
	if err != nil {
		return nil, fmt.Errorf("publish CRL: %w", err)
	}

	return list, nil
}

func nextCRL(path string, issuer *x509.Certificate, now time.Time) (*x509.RevocationList, error) {
	const lifetime = 30 * day

	var list x509.RevocationList

	list.Number = big.NewInt(1)
	list.ThisUpdate = now
	list.NextUpdate = now.Add(lifetime)

	if issuer.NotAfter.Before(list.NextUpdate) {
		list.NextUpdate = issuer.NotAfter
	}

	old, err := readCRL(path)
	if errors.Is(err, os.ErrNotExist) {
		return &list, nil
	}

	if err != nil {
		return nil, err
	}

	if !signedBy(old, issuer) || old.ThisUpdate.After(now) {
		return nil, errInvalidCRL
	}

	list.Number.Add(old.Number, list.Number)
	list.RevokedCertificateEntries = old.RevokedCertificateEntries

	return &list, nil
}

func addRevocation(list *x509.RevocationList, issuer *x509.Certificate, path string) error {
	certs, err := Read(path)
	if err != nil {
		return err
	}

	leaf := certs[0]
	if leaf.IsCA || !bytes.Equal(leaf.RawIssuer, issuer.RawSubject) || leaf.CheckSignatureFrom(issuer) != nil {
		return errRevoke
	}

	for _, entry := range list.RevokedCertificateEntries {
		if entry.SerialNumber.Cmp(leaf.SerialNumber) == 0 {
			return nil
		}
	}

	var entry x509.RevocationListEntry

	entry.SerialNumber = leaf.SerialNumber
	entry.RevocationTime = list.ThisUpdate
	list.RevokedCertificateEntries = append(list.RevokedCertificateEntries, entry)

	return nil
}
