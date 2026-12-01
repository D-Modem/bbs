package mrc

import (
	"strings"
	"testing"
	"time"
)

// TestMRCSenderNameCleaned: a remote MRC user's name and site with control
// bytes (ESC, 0x1e) reach local nodes with these bytes removed.
func TestMRCSenderNameCleaned(t *testing.T) {
	e := start(t, "")
	alice := e.node(t, "alice")
	if _, err := alice.JoinRoom("mrc-lobby"); err != nil {
		t.Fatal(err)
	}
	e.server.expect(t, "alice~Test_BBS~~SERVER~~~NEWROOM::lobby~")
	e.server.say("car\x1bol~Far\x1eBBS~lobby~~~lobby~hi all~")
	deadline := time.After(3 * time.Second)
	for {
		for _, ev := range alice.Pending() {
			if strings.Contains(ev.Text, "hi all") {
				if strings.ContainsAny(ev.String(), "\x1b\x1e") {
					t.Fatalf("control bytes reach the node: %q", ev.String())
				}
				if ev.From != "carol@FarBBS" {
					t.Fatalf("From = %q, want %q", ev.From, "carol@FarBBS")
				}
				return
			}
		}
		select {
		case <-alice.Wake():
		case <-deadline:
			t.Fatal("no event")
		}
	}
}
