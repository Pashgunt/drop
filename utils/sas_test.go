package utils

import "testing"

func TestSAS_Deterministic(t *testing.T) {
	a := "aa" + "11"
	b := "bb" + "22"
	got := SAS(a, b)
	if got == "" {
		t.Fatal("non-empty SAS expected")
	}
	if len(got) != 7 || got[3] != '-' {
		t.Fatalf("unexpected format: %q", got)
	}
	if SAS(a, b) != got {
		t.Error("SAS must be deterministic")
	}
}

func TestSAS_OrderIndependent(t *testing.T) {
	if SAS("abc", "xyz") != SAS("xyz", "abc") {
		t.Error("SAS must be order-independent")
	}
}

func TestSAS_EmptyReturnsEmpty(t *testing.T) {
	if SAS("", "x") != "" || SAS("x", "") != "" {
		t.Error("empty fingerprint must yield empty SAS")
	}
}

func TestSAS_Differentiates(t *testing.T) {
	if SAS("a", "b") == SAS("a", "c") {
		t.Error("different peers should produce different SAS")
	}
}
