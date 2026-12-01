package irclink

import (
	"strings"
	"testing"
)

// TestLinkNick checks which nicks from a linked server are taken.
func TestLinkNick(t *testing.T) {
	for nick, want := range map[string]bool{
		"alice":                            true,
		"[away]":                           true,
		"_bob-2":                           true,
		"x^{}|\\`":                         true,
		"":                                 false,
		"2fast":                            false,
		"-dash":                            false,
		"car\x1bol":                        false,
		"two words":                        false,
		"n\x1e":                            false,
		"caf\xc3\xa9":                      false,
		strings.Repeat("a", maxLinkNick+1): false,
	} {
		if got := linkNick(nick); got != want {
			t.Errorf("linkNick(%q) = %v, want %v", nick, got, want)
		}
	}
}
