package bbs

import (
	"strings"
	"time"
)

// Failed logins are also counted against the account name, from all
// sources together: callers that come from many addresses, or by many
// services, or by a local proxy that hides their addresses, get a limit
// for each account too.  After AccountLockFails failures for one name
// within AccountLockTime, the BBS refuses logins as that name until the
// failures age out.  The lock is short, and it is not kept on the disk.
// An address that logged in as the account before (in the last
// knownSourceTime) is not locked out, so that callers who guess at an
// account cannot keep its owner out.  The sysop's console (bbs config)
// asks for no password and is not locked.

const (
	// knownSourceTime is how long an address that logged in to an
	// account is let past that account's lock
	knownSourceTime = 30 * 24 * time.Hour
	// maxKnownSources is how many (account, address) pairs are kept, at
	// most; past it, those that logged in longest ago are forgotten
	maxKnownSources = 10000
)

// accountKey is the key that failed logins as name are counted against:
// the cleaned name in lower case ("" for no name).
func accountKey(name string) string {
	return strings.ToLower(Clean(name, MaxNameLen))
}

// knownKey is the key of an address that logged in as an account.
func knownKey(account, source string) string {
	return account + "\x00" + source
}

// recentOnly removes the times in f that are before cut (f is in order).
func recentOnly(f []time.Time, cut time.Time) []time.Time {
	for len(f) > 0 && f[0].Before(cut) {
		f = f[1:]
	}
	return f
}

// accountLocked reports whether logins as account are refused now for
// source: too many failures as the account lately, and source is not an
// address that logged in as it before.
func (b *BBS) accountLocked(account, source string) bool {
	c := b.Conf()
	if account == "" || c.AccountLockFails <= 0 {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	f := recentOnly(b.acctFails[account], time.Now().Add(-c.AccountLockTime))
	if len(f) == 0 {
		delete(b.acctFails, account)
		return false
	}
	b.acctFails[account] = f
	if len(f) < c.AccountLockFails {
		return false
	}
	if at, ok := b.knownSources[knownKey(account, source)]; ok && time.Since(at) < knownSourceTime {
		return false
	}
	return true
}

// accountFailed counts a failed login as account, for accountLocked.
func (b *BBS) accountFailed(account string) {
	c := b.Conf()
	if account == "" || c.AccountLockFails <= 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.acctFails == nil {
		b.acctFails = map[string][]time.Time{}
	}
	f := append(b.acctFails[account], time.Now())
	if len(f) > maxFailures {
		f = f[len(f)-maxFailures:]
	}
	b.acctFails[account] = f
	if len(b.acctFails) > maxFailSources {
		pruneFailures(b.acctFails, time.Now().Add(-c.AccountLockTime), maxFailSources/2)
	}
}

// accountLoggedIn records that source logged in as account.  Only an IP
// address ("ip:") is recorded: a caller ID can be false, and a local
// source is shared by all callers that come the same way.
func (b *BBS) accountLoggedIn(account, source string) {
	if account == "" || !strings.HasPrefix(source, "ip:") {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.knownSources == nil {
		b.knownSources = map[string]time.Time{}
	}
	now := time.Now()
	b.knownSources[knownKey(account, source)] = now
	if len(b.knownSources) <= maxKnownSources {
		return
	}
	// forget the old ones first, then the half that logged in longest ago
	for k, at := range b.knownSources {
		if now.Sub(at) >= knownSourceTime {
			delete(b.knownSources, k)
		}
	}
	if len(b.knownSources) <= maxKnownSources {
		return
	}
	lists := make(map[string][]time.Time, len(b.knownSources))
	for k, at := range b.knownSources {
		lists[k] = []time.Time{at}
	}
	pruneFailures(lists, now.Add(-knownSourceTime), maxKnownSources/2)
	for k := range b.knownSources {
		if _, ok := lists[k]; !ok {
			delete(b.knownSources, k)
		}
	}
}
