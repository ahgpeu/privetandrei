// SPDX-License-Identifier: MIT

package outside

import (
	_ "embed"
	"strings"
)

// Whitelist in the list of names stands for the services that stay open when a mobile
// operator lets only its white list through. Names refuses it: it is a switch, not a site.
const Whitelist = "@whitelist"

//go:generate python3 ../../tools/whitelist.py

//go:embed whitelist.txt
var whitelist string

func whitelisted() []string {
	var names []string
	for _, line := range strings.Split(whitelist, "\n") {
		if line != "" && line[0] != '#' {
			names = append(names, line)
		}
	}
	return names
}

type nameSet map[string]bool

// has says whether name is of the set, or under one that is.
func (s nameSet) has(name string) bool {
	for {
		if s[name] {
			return true
		}
		_, up, ok := strings.Cut(name, ".")
		if !ok {
			return false
		}
		name = up
	}
}
