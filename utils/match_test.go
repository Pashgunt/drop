package utils

import "testing"

func TestMatchByPrefix(t *testing.T) {
	src := func(ids ...string) func() []string {
		return func() []string { return ids }
	}

	tests := []struct {
		name  string
		input string
		ids   []string
		want  string
		ok    bool
	}{
		{"exact match", "abc", []string{"abc", "abcd"}, "abc", true},
		{"unique prefix", "ab", []string{"abcd", "xyz"}, "abcd", true},
		{"ambiguous prefix", "ab", []string{"abc", "abd"}, "", false},
		{"no match", "zz", []string{"abc", "abd"}, "", false},
		{"empty list", "x", []string{}, "", false},
		{"exact wins over ambiguous", "ab", []string{"ab", "abc", "abd"}, "ab", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := MatchByPrefix(tc.input, src(tc.ids...))
			if got != tc.want || ok != tc.ok {
				t.Fatalf("got (%q, %v), want (%q, %v)", got, ok, tc.want, tc.ok)
			}
		})
	}
}
