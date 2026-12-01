package bbs

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

// TestAccountLock: failed logins as one name from many sources (and from
// no source: a modem server's, or a local proxy's) lock the name, and only
// that name; the correct password is refused too while it is locked; an
// address that logged in as the account before is not locked out; and the
// lock ends when the failures age out.
func TestAccountLock(t *testing.T) {
	b, _ := chatBBS(t)
	c := b.Conf()
	c.FailDelay, c.ThrottleFails, c.AccountLockFails, c.AccountLockTime = 0, 3, 5, time.Hour

	// the sysop logged in from this address before
	if _, err := b.Authenticate("test", "ip:192.0.2.1", "sysop", "password1"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		source := fmt.Sprintf("ip:198.51.100.%d", i) // under the per-source limit
		if i == 4 {
			source = "" // no address: counted by the account name only
		}
		if _, err := b.Authenticate("test", source, "SysOp", "wrong"); !errors.Is(err, ErrBadLogin) {
			t.Fatalf("try %d: %v", i, err)
		}
	}
	if _, err := b.Authenticate("test", "ip:203.0.113.9", "sysop", "password1"); !errors.Is(err, ErrThrottled) {
		t.Errorf("a new address while the name is locked: %v", err)
	}
	if _, err := b.Authenticate("test", "", "sysop", "password1"); !errors.Is(err, ErrThrottled) {
		t.Errorf("no address while the name is locked: %v", err)
	}
	if _, err := b.Authenticate("test", "ip:192.0.2.1", "sysop", "password1"); err != nil {
		t.Errorf("the address that logged in before: %v", err)
	}
	if _, err := b.Authenticate("test", "", "alice", "password1"); err != nil {
		t.Errorf("another account: %v", err)
	}

	// the failures age out: the lock ends
	b.mu.Lock()
	for i := range b.acctFails["sysop"] {
		b.acctFails["sysop"][i] = time.Now().Add(-2 * time.Hour)
	}
	b.mu.Unlock()
	if _, err := b.Authenticate("test", "ip:203.0.113.9", "sysop", "password1"); err != nil {
		t.Errorf("after the failures aged out: %v", err)
	}
}

// TestAccountLockOff: account_lock_failures = 0 counts nothing, and a
// sign-in code counts against no account.
func TestAccountLockOff(t *testing.T) {
	b, _ := chatBBS(t)
	c := b.Conf()
	c.FailDelay, c.ThrottleFails, c.AccountLockFails = 0, 0, 0
	for i := 0; i < 30; i++ {
		b.Authenticate("test", "", "alice", "wrong")
	}
	if _, err := b.Authenticate("test", "", "alice", "password1"); err != nil {
		t.Errorf("lock off: %v", err)
	}
	c.AccountLockFails, c.AccountLockTime = 2, time.Hour
	for i := 0; i < 3; i++ {
		b.AuthenticateCode("test", "", "AAAA-AAAA")
	}
	b.mu.Lock()
	n := len(b.acctFails)
	b.mu.Unlock()
	if n != 0 {
		t.Errorf("sign-in codes counted against %d accounts", n)
	}
}

// TestKnownSourcesPruned: the addresses that logged in are kept to a
// bound, the most recent kept.
func TestKnownSourcesPruned(t *testing.T) {
	b, _ := chatBBS(t)
	old := time.Now().Add(-time.Hour)
	b.mu.Lock()
	for i := 0; i < maxKnownSources; i++ {
		b.knownSources[knownKey("u", fmt.Sprintf("ip:old%d", i))] = old
	}
	b.mu.Unlock()
	b.accountLoggedIn("sysop", "ip:192.0.2.1")
	b.accountLoggedIn("sysop", "cid:5551234") // not an address: not kept
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.knownSources) > maxKnownSources/2+1 {
		t.Errorf("%d kept", len(b.knownSources))
	}
	if _, ok := b.knownSources[knownKey("sysop", "ip:192.0.2.1")]; !ok {
		t.Error("the newest was forgotten")
	}
	if _, ok := b.knownSources[knownKey("sysop", "cid:5551234")]; ok {
		t.Error("a caller ID was kept")
	}
}
