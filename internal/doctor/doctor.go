// Package doctor performs read-only checks of a packaged usb-quic installation.
package doctor

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"usb-quic/internal/adapter/usbip"
	"usb-quic/internal/adapter/vhci"
	"usb-quic/internal/certificates"
	"usb-quic/internal/transport"
)

// Check statuses distinguish skipped probes from successful checks.
const (
	Passed  = "OK"
	Warning = "WARN"
	Failure = "FAIL"
	Skipped = "SKIP"

	probeTimeout = 3 * time.Second
)

// Options identifies one host role and the endpoints to probe.
type Options struct {
	Server     bool
	Endpoint   usbip.Endpoint
	CertDir    string
	QUICServer string
	ServerName string
	CRL        string
}

// Check describes a single result; Title and Status are presentation keys.
type Check struct {
	ID     string
	Title  string
	Status string
	Detail string
	Err    error
}

func result(id, title, detail string, err error) Check {
	status := Passed
	if err != nil {
		status = Failure
	}

	return Check{ID: id, Title: title, Detail: detail, Status: status, Err: err}
}

// Run keeps reporting independent checks after a failure.
func Run(ctx context.Context, opts Options) []Check {
	kernel, err := os.ReadFile("/proc/sys/kernel/osrelease")
	checks := []Check{
		result("Linux", "Kernel release", strings.TrimSpace(string(kernel)), err),
		driver(opts.Server),
	}
	credentials, security := inspectCredentials(opts)
	checks = append(checks, security...)
	checks = append(checks, tcpProbe(ctx, opts))

	if !opts.Server {
		checks = append(checks, quicProbe(ctx, opts, credentials))
	}

	return checks
}

func driver(server bool) Check {
	if server {
		const path = "/sys/bus/usb/drivers/usbip-host/bind"

		_, err := os.Stat(path)

		return result("usbip-host", "USB export driver", path, err)
	}

	var controller vhci.Controller

	ports, err := controller.ListImportedDevices()

	return result("vhci_hcd", "Imported USB devices", strconv.Itoa(len(ports)), err)
}

func tcpProbe(parent context.Context, opts Options) Check {
	ctx, cancel := context.WithTimeout(parent, probeTimeout)
	defer cancel()

	name := "TCP USB/IP"
	if opts.Server {
		name = "usbipd"
	}

	devices, err := usbip.ListExportedDevices(ctx, opts.Endpoint)

	return deviceResult(ctx, name, opts.Endpoint.TCPAddress().Host, devices, err)
}

func deviceResult(ctx context.Context, id, address string, devices []usbip.Device, err error) Check {
	if ctx.Err() != nil {
		err = ctx.Err()
	}

	detail := address
	if err == nil {
		detail += fmt.Sprintf(" · %d USB", len(devices))
	}

	return result(id, "USB/IP device list", detail, err)
}

func quicProbe(parent context.Context, opts Options, credentials *tls.Config) Check {
	const id = "QUIC + mTLS"

	if opts.QUICServer == "" {
		return Check{ID: id, Title: "Supply --quic-server HOST:PORT", Status: Skipped, Detail: "", Err: nil}
	}

	if credentials == nil {
		return Check{ID: id, Title: "Fix credentials first", Status: Skipped, Detail: "", Err: nil}
	}

	ctx, cancel := context.WithTimeout(parent, probeTimeout)
	defer cancel()

	opener := transport.NewQUICDialStreamOpener(opts.QUICServer, credentials, nil)
	defer func() { _ = opener.Close() }()

	stream, err := opener.OpenStream(ctx)
	if err != nil {
		return deviceResult(ctx, id, opts.QUICServer, nil, err)
	}
	defer func() { _ = stream.Close() }()

	// Dial alone cannot prove client acceptance: TLS 1.3 may reject it later.
	stop := context.AfterFunc(ctx, func() { _ = opener.Close() })
	defer stop()

	devices, err := usbip.ListExportedDevicesConn(stream)

	return deviceResult(ctx, id, opts.QUICServer, devices, err)
}

func inspectCredentials(opts Options) (*tls.Config, []Check) {
	role, peer := "client", "server"
	if opts.Server {
		role, peer = peer, role
	}

	certPath := filepath.Join(opts.CertDir, role+".pem")
	keyPath := filepath.Join(opts.CertDir, role+".key")
	rootsPath := filepath.Join(opts.CertDir, peer+"-ca.pem")
	_, certCheck := inspectBundle(certPath, role)
	roots, caCheck := inspectBundle(rootsPath, "")
	modeCheck := permissions(keyPath)
	pair, keyCheck := inspectPair(certPath, keyPath, certCheck.Err == nil && modeCheck.Err == nil)
	policy, crlCheck := inspectCRL(opts, peer, rootsPath)
	checks := []Check{certCheck, modeCheck, keyCheck, caCheck, crlCheck}

	if opts.Server || opts.QUICServer == "" || roots == nil || keyCheck.Status != Passed || crlCheck.Err != nil {
		return nil, checks
	}

	return probeTLS(opts, roots, pair, policy), checks
}

func probeTLS(
	opts Options, roots []*x509.Certificate, pair tls.Certificate, policy *certificates.Revocations,
) *tls.Config {
	pool := x509.NewCertPool()

	for _, root := range roots {
		pool.AddCert(root)
	}

	name := opts.ServerName
	if name == "" {
		name, _, _ = net.SplitHostPort(opts.QUICServer)
	}

	cfg := transport.ClientTLS(name, pool, []tls.Certificate{pair})
	if policy != nil {
		cfg.VerifyConnection = func(state tls.ConnectionState) error {
			return policy.Check(state.VerifiedChains)
		}
	}

	return cfg
}

func inspectPair(certPath, keyPath string, ready bool) (tls.Certificate, Check) {
	const title = "Matching private key"

	if !ready {
		var empty tls.Certificate

		return empty, Check{ID: "Key", Title: title, Status: Skipped, Detail: "", Err: nil}
	}

	pair, err := tls.LoadX509KeyPair(certPath, keyPath)

	return pair, result("Key", title, keyPath, err)
}

func inspectCRL(opts Options, peer, roots string) (*certificates.Revocations, Check) {
	path := opts.CRL
	if path == "" {
		path = filepath.Join(opts.CertDir, peer+".crl.pem")

		_, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil, Check{ID: "CRL", Title: "No revocation list", Status: Skipped, Detail: path, Err: nil}
		}
	}

	policy, err := certificates.LoadRevocations(path, roots)

	return policy, result("CRL", "CRL signature and dates", path, err)
}

func permissions(path string) Check {
	const otherAccess = 0o077

	info, err := os.Stat(path)
	check := result("Mode", "Private key permissions", path, err)

	if err == nil {
		check.Detail = fmt.Sprintf("%04o · %s", info.Mode().Perm(), path)
		if info.Mode().Perm()&otherAccess != 0 {
			check.Status, check.Title = Warning, "Restrict key permissions to 0600"
		}
	}

	return check
}

var (
	errInvalidTime = errors.New("certificate expired or not yet valid")
	errInvalidCA   = errors.New("expected a CA certificate")
)

func inspectBundle(path, role string) ([]*x509.Certificate, Check) {
	const warningPeriod = 30 * 24 * time.Hour

	id, title := "TLS", "Certificate role and dates"
	if role == "" {
		id, title = "CA", "Peer CA bundle"
	}

	certs, err := certificates.Read(path)
	if err != nil {
		return nil, result(id, title, path, err)
	}

	now := time.Now()
	expiry := certs[0].NotAfter

	for index, cert := range certs {
		err = validateCertificate(cert, role, index, now)
		if err != nil {
			return nil, result(id, title, path, err)
		}

		if cert.NotAfter.Before(expiry) {
			expiry = cert.NotAfter
		}
	}

	check := result(id, title, expiry.Format(time.DateOnly)+" · "+path, nil)
	if expiry.Sub(now) <= warningPeriod {
		check.Status, check.Title = Warning, "Expires soon"
	}

	return certs, check
}

func validateCertificate(cert *x509.Certificate, role string, index int, now time.Time) error {
	if now.Before(cert.NotBefore) || !now.Before(cert.NotAfter) {
		return errInvalidTime
	}

	if index == 0 && role != "" {
		err := certificates.CheckRole(cert, role)
		if err != nil {
			return fmt.Errorf("%s: %w", role, err)
		}

		return nil
	}

	if !cert.IsCA {
		return errInvalidCA
	}

	return nil
}
