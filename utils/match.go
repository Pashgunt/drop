package utils

import "strings"

// MatchByPrefix looks up a single id by exact match or unambiguous prefix.
//
// ids is called once and its result iterated. Returns the matched id and
// true when exactly one hit is found; ("", false) if none or if more than
// one id share the prefix.
func MatchByPrefix(idOrPrefix string, ids func() []string) (string, bool) {
	all := ids()
	for _, id := range all {
		if id == idOrPrefix {
			return id, true
		}
	}
	match := ""
	for _, id := range all {
		if strings.HasPrefix(id, idOrPrefix) {
			if match != "" {
				return "", false
			}
			match = id
		}
	}
	if match == "" {
		return "", false
	}
	return match, true
}
