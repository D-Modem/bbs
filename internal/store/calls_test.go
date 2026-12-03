package store

import (
	"testing"
	"time"
)

// TestCallStats: the totals of a user's calls add up by Via, the call log
// keeps every call of each user, and both go with the user.
func TestCallStats(t *testing.T) {
	s := open(t)
	alice, _ := s.CreateUser("alice", "alicepass1", "", false)
	bob, _ := s.CreateUser("bob", "bobpass123", "", false)
	start := time.Date(2026, 12, 3, 20, 0, 0, 0, time.UTC)
	for i := 0; i < RecentCallsShown+2; i++ {
		at := start.Add(time.Duration(i) * time.Hour)
		if err := s.AddCallStat(alice.ID, &CallStat{Via: "modem", Rate: "33600/31200", Modulation: "V.34",
			BytesIn: 10, BytesOut: 1 << 32, Counted: true, Start: at, End: at.Add(90 * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AddCallStat(alice.ID, &CallStat{Via: "telnet", Start: start, End: start.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddCallStat(bob.ID, &CallStat{Via: "ssh", Counted: true, Start: start, End: start.Add(time.Second)}); err != nil {
		t.Fatal(err)
	}
	tot, err := s.CallTotals(alice.ID)
	if err != nil || len(tot) != 2 {
		t.Fatalf("alice's totals: %v %v", tot, err)
	}
	n := int64(RecentCallsShown + 2)
	if m := tot[0]; m.Via != "modem" || m.Calls != n || m.Seconds != 90*n || m.BytesIn != 10*n || m.BytesOut != n<<32 || m.Uncounted != 0 {
		t.Errorf("modem: %+v", m)
	}
	if tn := tot[1]; tn.Via != "telnet" || tn.Calls != 1 || tn.Seconds != 60 || tn.Uncounted != 60 {
		t.Errorf("telnet: %+v", tn)
	}
	calls, err := s.RecentCalls(alice.ID, 100, 0)
	if err != nil || int64(len(calls)) != n+1 {
		t.Fatalf("alice's calls: %v %v", calls, err)
	}
	if c := calls[0]; c.Via != "telnet" || c.Counted || !c.Start.Equal(start) || !c.End.Equal(start.Add(time.Minute)) {
		t.Errorf("the newest: %+v", c)
	}
	last := start.Add(time.Duration(n-1) * time.Hour)
	if c := calls[1]; c.Via != "modem" || c.Rate != "33600/31200" || c.Modulation != "V.34" || !c.Counted ||
		c.BytesOut != 1<<32 || !c.Start.Equal(last) || !c.End.Equal(last.Add(90*time.Second)) {
		t.Errorf("the last modem call: %+v", c)
	}
	// every call is kept, the oldest last; a page of them
	if c := calls[n]; !c.Start.Equal(start) || c.Via != "modem" {
		t.Errorf("the oldest: %+v", c)
	}
	if page, _ := s.RecentCalls(alice.ID, 2, 1); len(page) != 2 || !page[0].Start.Equal(last) {
		t.Errorf("a page: %+v", page)
	}
	// bob's are his own
	if calls, _ := s.RecentCalls(bob.ID, 5, 0); len(calls) != 1 || calls[0].Via != "ssh" {
		t.Errorf("bob's calls: %+v", calls)
	}
	// a user deleted: theirs go
	if err := s.DeleteUser(alice.ID); err != nil {
		t.Fatal(err)
	}
	if calls, _ := s.RecentCalls(alice.ID, 5, 0); len(calls) != 0 {
		t.Errorf("a deleted user's calls: %+v", calls)
	}
	if tot, _ := s.CallTotals(alice.ID); len(tot) != 0 {
		t.Errorf("a deleted user's totals: %+v", tot)
	}
}
