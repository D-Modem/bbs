package confui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/D-Modem/bbs/internal/bbs"
)

// known stands for the BBS's KnownSection: [modemmenu] is not known.
func known(kind string) bool { return kind != "modemmenu" }

// unknownFile is file with a section the BBS does not know.
const unknownFile = file + "\n[modemmenu]\nauth_socket = /run/x.sock\n"

// TestUnknownSection: a section the BBS does not know is a warning when
// the file is read, and saving asks whether to remove it; yes comments it
// out, and no keeps it as it is.
func TestUnknownSection(t *testing.T) {
	for _, remove := range []bool{true, false} {
		p := filepath.Join(t.TempDir(), "bbs.conf")
		if err := os.WriteFile(p, []byte(unknownFile), 0o600); err != nil {
			t.Fatal(err)
		}
		ui := &script{t: t, confirms: []bool{remove}, steps: []step{
			open("Board configuration"), set("BBS name", "New BBS"), save,
		}}
		e := &Editor{UI: ui, Tools: bbs.ConfigTools{Path: p, Check: check, Known: known}}
		if err := e.Run(); err != nil {
			t.Fatal(err)
		}
		if !ui.told("Warning: the BBS does not know [modemmenu]") {
			t.Errorf("no warning: %q", ui.said)
		}
		if !ui.told("The BBS does not know [modemmenu].  Remove it from the file?") {
			t.Errorf("not asked: %q", ui.said)
		}
		data, _ := os.ReadFile(p)
		s := string(data)
		if !strings.Contains(s, "name = New BBS") {
			t.Errorf("remove %v: not saved:\n%s", remove, s)
		}
		gone := strings.Contains(s, ";[modemmenu]\n;auth_socket = /run/x.sock\n")
		kept := strings.Contains(s, "\n[modemmenu]\nauth_socket = /run/x.sock\n")
		if remove && (!gone || kept) || !remove && (gone || !kept) {
			t.Errorf("remove %v:\n%s", remove, s)
		}
	}
}

// TestUnknownSectionOnly: with no other change, a section removed is
// still saved.
func TestUnknownSectionOnly(t *testing.T) {
	p := filepath.Join(t.TempDir(), "bbs.conf")
	if err := os.WriteFile(p, []byte(unknownFile), 0o600); err != nil {
		t.Fatal(err)
	}
	ui := &script{t: t, confirms: []bool{true}, steps: []step{save}}
	if err := (&Editor{UI: ui, Tools: bbs.ConfigTools{Path: p, Check: check, Known: known}}).Run(); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(p); !strings.Contains(string(data), ";[modemmenu]") {
		t.Errorf("not removed:\n%s", data)
	}
}
