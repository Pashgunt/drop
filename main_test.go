package main

import (
	"reflect"
	"testing"
)

func TestParsePaths(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    []string
		wantErr bool
	}{
		{"single bare", "a.txt", []string{"a.txt"}, false},
		{"two bare", "a b", []string{"a", "b"}, false},
		{"tabs as sep", "a\tb", []string{"a", "b"}, false},
		{"double quoted with space", `"a b" c`, []string{"a b", "c"}, false},
		{"single quoted keeps backslashes", `'a\b' c`, []string{`a\b`, "c"}, false},
		{"double quoted escape", `"a\"b"`, []string{`a"b`}, false},
		{"backslash escape outside quotes", `a\ b`, []string{"a b"}, false},
		{"empty quoted token", `"" a`, []string{"", "a"}, false},
		{"unterminated double", `"ab`, nil, true},
		{"unterminated single", `'ab`, nil, true},
		{"trailing backslash", `a\`, nil, true},
		{"empty", ``, nil, true},
		{"whitespace only", `   `, nil, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parsePaths(tc.input)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr=%v", err, tc.wantErr)
			}
			if err != nil {
				return
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v, want %#v", got, tc.want)
			}
		})
	}
}
