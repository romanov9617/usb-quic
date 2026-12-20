package certificates

import (
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeTestCRL(t *testing.T, path string, data []byte) {
	t.Helper()

	block := pem.Block{Type: crlType, Headers: nil, Bytes: data}

	err := os.WriteFile(path, pem.EncodeToMemory(&block), fileMode)
	if err != nil {
		t.Fatal(err)
	}
}

func TestCRLExpiry(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "authority")
	path := filepath.Join(dir, crlFile)
	caPath := filepath.Join(dir, "ca.pem")

	err := InitCA(Request{Name: "Test CA", Output: dir, Days: 365})
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()

	issuer, signer, err := loadIssuer(dir, now)
	if err != nil {
		t.Fatal(err)
	}

	template, err := nextCRL(path, issuer, now)
	if err != nil {
		t.Fatal(err)
	}

	template.ThisUpdate = now.Add(-time.Hour)
	template.NextUpdate = now.Add(-time.Minute)

	der, err := x509.CreateRevocationList(rand.Reader, template, issuer, signer)
	if err != nil {
		t.Fatal(err)
	}

	writeTestCRL(t, path, der)

	_, err = LoadRevocations(path, caPath)
	if !errors.Is(err, errCRLTime) {
		t.Fatalf("expired CRL: %v", err)
	}

	_, err = UpdateCRL(dir, "")
	if err != nil {
		t.Fatalf("refresh signed expired CRL: %v", err)
	}
}

func TestCRLSignature(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "authority")
	path := filepath.Join(dir, crlFile)
	caPath := filepath.Join(dir, "ca.pem")

	err := InitCA(Request{Name: "Test CA", Output: dir, Days: 365})
	if err != nil {
		t.Fatal(err)
	}

	_, err = UpdateCRL(dir, "")
	if err != nil {
		t.Fatal(err)
	}

	list, err := readCRL(path)
	if err != nil {
		t.Fatal(err)
	}

	list.Raw[len(list.Raw)-1] ^= 1
	writeTestCRL(t, path, list.Raw)

	_, err = LoadRevocations(path, caPath)
	if !errors.Is(err, errCRLIssuer) {
		t.Fatalf("bad signature: %v", err)
	}

	_, err = UpdateCRL(dir, "")
	if !errors.Is(err, errInvalidCRL) {
		t.Fatalf("re-signed corrupted history: %v", err)
	}
}
