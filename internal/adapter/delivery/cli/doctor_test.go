package cli

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"usb-quic/internal/adapter/delivery/tui"
	"usb-quic/internal/doctor"
)

func TestDoctorReportExitStatus(t *testing.T) {
	t.Parallel()

	lang, err := tui.ResolveLanguage("ru")
	if err != nil {
		t.Fatal(err)
	}

	checks := []doctor.Check{
		{ID: "TLS", Status: doctor.Warning, Title: "Expires soon", Detail: "client.pem", Err: nil},
		{ID: "CRL", Status: doctor.Skipped, Title: "No revocation list", Detail: "", Err: nil},
		{ID: "TCP USB/IP", Status: doctor.Failure, Title: "USB/IP device list", Detail: "", Err: errDiagnostic},
	}

	var output bytes.Buffer

	err = writeReport(&output, lang, checks[:2])
	if err != nil || !strings.Contains(output.String(), "Скоро истекает") {
		t.Fatalf("warnings should not fail: %s, %v", output.String(), err)
	}

	output.Reset()

	err = writeReport(&output, lang, checks)
	if !errors.Is(err, errDiagnostic) || !strings.Contains(output.String(), "Ошибки: 1") {
		t.Fatalf("missing failure or summary: %s, %v", output.String(), err)
	}
}
