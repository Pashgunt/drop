package utils

import (
	"crypto/x509"
	"testing"
	"time"
)

func TestGenerateSelfSignedTLS(t *testing.T) {
	cfg, err := GenerateSelfSignedTLS()
	if err != nil {
		t.Fatal(err)
	}

	if len(cfg.NextProtos) == 0 || cfg.NextProtos[0] != "h3" {
		t.Errorf("NextProtos = %v, want [h3]", cfg.NextProtos)
	}

	if len(cfg.Certificates) != 1 {
		t.Fatalf("want 1 cert, got %d", len(cfg.Certificates))
	}
	c := cfg.Certificates[0]
	if c.PrivateKey == nil {
		t.Error("private key missing")
	}
	if len(c.Certificate) == 0 {
		t.Fatal("cert DER empty")
	}

	parsed, err := x509.ParseCertificate(c.Certificate[0])
	if err != nil {
		t.Fatalf("parse cert: %v", err)
	}
	if parsed.Subject.CommonName != "ldrop" {
		t.Errorf("CN = %q", parsed.Subject.CommonName)
	}
	if parsed.NotAfter.Before(time.Now()) {
		t.Error("cert already expired")
	}

	cfg2, _ := GenerateSelfSignedTLS()
	p1, _ := x509.ParseCertificate(cfg.Certificates[0].Certificate[0])
	p2, _ := x509.ParseCertificate(cfg2.Certificates[0].Certificate[0])
	if p1.SerialNumber.Cmp(p2.SerialNumber) == 0 {
		t.Error("expected different serial numbers between calls")
	}
}
