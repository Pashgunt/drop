package utils

import "testing"

func TestSet_AddDelete(t *testing.T) {
	s := NewSet()
	if !s.Add("a") {
		t.Error("first Add should return true")
	}
	if s.Add("a") {
		t.Error("second Add of same key should return false")
	}
	s.Delete("a")
	if !s.Add("a") {
		t.Error("Add after Delete should return true")
	}
}
