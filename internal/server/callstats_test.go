package server

import (
	"testing"
	"time"

	"github.com/D-Modem/bbs/internal/store"
)

// TestCallStatsScreen: a modem call counts in the caller's statistics
// (its rate, modulation and bytes), and Your profile shows them.
func TestCallStatsScreen(t *testing.T) {
	e := start(t, nil, &Listener{Name: "modem", Kind: "raw", Address: "modem.sock", ANSI: "no", Header: true})
	d := e.dial("modem.sock")
	d.send("DMODEM_RATE=31200/26400\nDMODEM_MODULATION=V34\n\n")
	d.expect("Name (or NEW): ")
	d.send("alice\ralicepass1\r")
	d.expect("Command: ")
	d.send("GY")
	d.expect("Thanks for calling.")
	u, _ := e.b.Store.UserByName("alice")
	var calls []*store.CallStat
	for until := time.Now().Add(5 * time.Second); len(calls) == 0 && time.Now().Before(until); time.Sleep(20 * time.Millisecond) {
		calls, _ = e.b.Store.RecentCalls(u.ID, 5, 0)
	}
	if len(calls) != 1 || calls[0].Via != "modem" || calls[0].Rate != "31200/26400" || calls[0].Modulation != "V.34" ||
		!calls[0].Counted || calls[0].BytesIn != int64(len("alice\ralicepass1\rGY")) || calls[0].BytesOut < 100 {
		t.Fatalf("the call: %+v", calls)
	}

	d = e.dial("modem.sock")
	d.send("DMODEM_RATE=2400\n\n")
	d.expect("Name (or NEW): ")
	d.send("alice\ralicepass1\r")
	d.expect("Command: ")
	d.send("P")
	d.expect("Access:")
	d.send("U")
	d.expect("modem:")
	d.expect("1 calls")
	d.expect("Your last calls")
	d.expect("modem 31200/26400 bit/s V.34, 19 B /")
}
