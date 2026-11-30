package server

import (
	bbssec "github.com/D-Modem/bbs"
	"strings"
	"testing"
)

// TestLoginSection: [dmodem-login] is read; [modemmenu], its old name,
// is an unknown section: a warning, not an error, and its keys are not
// each a warning too.
func TestLoginSection(t *testing.T) {
	const listen = "[listen telnet]\ntype = telnet\naddress = :2300\n"
	c, err := Parse([]byte(listen + "[dmodem-login]\nauth_socket = /run/dmodem-login/auth.sock\ntimeout = 5\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.MenuAuth == nil || c.MenuAuth.Socket != "/run/dmodem-login/auth.sock" || c.MenuAuth.Timeout.Seconds() != 5 {
		t.Errorf("%+v", c.MenuAuth)
	}
	c, err = Parse([]byte(listen + "[modemmenu]\nauth_socket = /run/dmodem-login/auth.sock\n"))
	if err != nil {
		t.Fatalf("[modemmenu]: %v", err)
	}
	w := strings.Join(c.Warnings, "\n")
	if !strings.Contains(w, "line 4: unknown section [modemmenu]") || strings.Contains(w, "auth_socket") {
		t.Errorf("[modemmenu]: warnings %q", c.Warnings)
	}
	if c.MenuAuth != nil {
		t.Errorf("[modemmenu] read: %+v", c.MenuAuth)
	}
}

// TestSampleSectionsKnown: each section that the sample has, as a
// section or as a comment, is a section that the BBS knows.
func TestSampleSectionsKnown(t *testing.T) {
	for _, line := range strings.Split(string(bbssec.Sample), "\n") {
		l := strings.TrimLeft(strings.TrimSpace(line), ";# ")
		if !strings.HasPrefix(l, "[") || !strings.HasSuffix(l, "]") {
			continue
		}
		f := strings.Fields(strings.Trim(l, "[]"))
		if len(f) == 0 || len(f) > 2 || strings.ContainsAny(f[0], "=.,'\"") {
			continue
		}
		if !KnownSection(strings.ToLower(f[0])) {
			t.Errorf("sample section %s is not known", l)
		}
	}
}
