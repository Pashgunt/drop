package utils

import (
	"crypto/x509"
	"os"
	"path/filepath"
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

func TestLoadOrCreateTLS_GenerateThenReuse(t *testing.T) {
	dir := t.TempDir()
	certPath := filepath.Join(dir, "cert.pem")
	keyPath := filepath.Join(dir, "key.pem")

	// Первый вызов — генерирует.
	cfg1, err := LoadOrCreateTLS(certPath, keyPath)
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	if _, err := os.Stat(certPath); err != nil {
		t.Errorf("cert not persisted: %v", err)
	}
	if _, err := os.Stat(keyPath); err != nil {
		t.Errorf("key not persisted: %v", err)
	}

	// Второй вызов — грузит те же байты.
	cfg2, err := LoadOrCreateTLS(certPath, keyPath)
	if err != nil {
		t.Fatalf("second: %v", err)
	}

	fp1 := Fingerprint(cfg1.Certificates[0].Certificate[0])
	fp2 := Fingerprint(cfg2.Certificates[0].Certificate[0])
	if fp1 != fp2 {
		t.Errorf("fingerprint mismatch: %s != %s", fp1, fp2)
	}

	// NotAfter должен быть далёк (10 лет).
	parsed, _ := x509.ParseCertificate(cfg1.Certificates[0].Certificate[0])
	if parsed.NotAfter.Before(time.Now().Add(9 * 365 * 24 * time.Hour)) {
		t.Errorf("cert too short-lived: %v", parsed.NotAfter)
	}
}
