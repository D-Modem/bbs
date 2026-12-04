// Package bbs is the BBS itself, whatever the terminal: the settings, the
// nodes (callers online), logins and new users.  The text and 3270 front
// ends (textui, uiblock) call into it.
package bbs

import (
	"errors"
	"fmt"
	"github.com/D-Modem/bbs/internal/door"
	"github.com/D-Modem/bbs/internal/events"
	"github.com/D-Modem/bbs/internal/ftn"
	"github.com/D-Modem/bbs/internal/geoip"
	"github.com/D-Modem/bbs/internal/guard"
	"github.com/D-Modem/bbs/internal/screens"
	"log"
	"net"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/D-Modem/bbs/internal/files"
	"github.com/D-Modem/bbs/internal/quotes"
	"github.com/D-Modem/bbs/internal/store"
	"github.com/D-Modem/bbs/internal/weather"
)

// Settings are the [general] options.
type Settings struct {
	Name          string        // the system's name
	Sysop         string        // the sysop's name, for the system info
	Location      string        // where the system is
	PostalAddress string        // its postal address ("": not told)
	Phone         string        // the numbers callers dial, for the system info ("": none)
	Addresses     string        // where to reach it on the internet (telnet, SSH, web), for the system info
	Banner        string        // shown on connect, before the login
	MOTD          string        // shown after the login (text or file)
	MOTDFile      string        // read at each login
	Goodbye       string        // shown on logoff
	NewUsers      bool          // callers may make accounts
	MaxNodes      int           // callers at once
	Attempts      int           // logins before hanging up
	FailDelay     time.Duration // after a failed login
	LoginTimeout  time.Duration // to log in
	IdleTimeout   time.Duration // for a key once logged in
	ThrottleFails int           // failures from one source ...
	ThrottleTime  time.Duration // ... within this lock it out for this
	PageCommand   []string      // run when a page finds no sysop on
	QWKID         string        // QWK packets' BBSID ("": made of Name)
	GeoIP         string        // the country database (geoip.Open's), for where callers are
	GeoCredit     string        // the credit the database's licence asks for, on pages that show its data
	GeoCreditURL  string        // and where it links
	PhoneCountry  string        // the country (ISO 3166) whose national caller IDs these are ("": none)
	GeoUsers      bool          // users are asked whether the sysops may see where they call from
	GeoPrefill    bool          // a new user's location starts as where their address or caller ID says

	// AccountLockFails failed logins as one account name, from all
	// sources, within AccountLockTime refuse logins as that name until
	// they age out (0: never)
	AccountLockFails int
	AccountLockTime  time.Duration

	// Line speeds for callers without a modem's (telnet, SSH, the web):
	// whether they may slow what the BBS sends them to a modem's speed,
	// the speed they get until they choose (0: full speed), and whether
	// they are asked at each login
	LineSpeeds       bool
	LineSpeedDefault int
	LineSpeedAsk     bool

	Backup BackupSettings // [backup]

	Levels         []Level // [level N], by number
	NewUserLevel   int     // a new user's level
	ValidatedLevel int     // a validated user's
}

// BackupSettings are [backup]'s: where backups go, when, how many kept.
type BackupSettings struct {
	Dir   string // where the archives are kept
	At    string // HH:MM, daily ("": only when asked)
	Keep  int    // archives kept (0: all)
	Files bool   // the file areas', image boards', FidoNet's files too
}

// Defaults are the settings without a configuration.
func Defaults() Settings {
	return Settings{
		Name:           "Go BBS",
		Sysop:          "Sysop",
		Banner:         "",
		Goodbye:        "Thanks for calling.",
		NewUsers:       true,
		NewUserLevel:   20,
		ValidatedLevel: 20,
		MaxNodes:       32,
		Attempts:       3,
		FailDelay:      3 * time.Second,
		LoginTimeout:   2 * time.Minute,
		IdleTimeout:    10 * time.Minute,
		ThrottleFails:  10,
		ThrottleTime:   10 * time.Minute,
		LineSpeeds:     true,
		GeoUsers:       true,
		GeoPrefill:     true,

		AccountLockFails: 20,
		AccountLockTime:  5 * time.Minute,
	}
}

// Caller is what is known of a connection before the login: how it came,
// and from a modem, the call's details.
type Caller struct {
	Via      string // telnet, tn3270, rlogin, modem, socket
	Listener string // the [listen NAME]
	Remote   string // the peer's address, or the caller ID
	Source   string // what throttling counts failures against
	Terminal string // terminal type, if told
	Ident    string // what the terminal said it is (a VT's identification)
	Rate     string // modem: tx/rx bit/s
	CallerID string // modem: the caller's number
	Dialed   string // modem: the number dialed
	Channel  string // modem: the Asterisk channel
	Peer     string // modem: the address the call came from by VoIP (the SIP peer's), if told
	// modem: the modulation (V.34, V.90...), if told
	Modulation string
	// the bytes of the connection, for the call statistics (nil: not
	// counted)
	Bytes *ByteCount

	// an upstream menu has logged the caller in already (a trusted
	// header's MODEM_USER, a trusted rlogin's server user)
	TrustedUser string
	// how TrustedUser was vouched for, for the log ("upstream" if not
	// said): "ssh password", "ssh key SHA256:..."
	TrustedHow string
	// credentials to try before asking: rlogin's server user, and its
	// client user as the password (the BBS convention)
	LoginUser     string
	LoginPassword string
}

// ByteCount counts the bytes of a connection: from the caller (In) and
// to the caller (Out).
type ByteCount struct {
	In, Out atomic.Int64
}

// Baud is the connect rate towards the caller, from Rate ("tx/rx").
func (c *Caller) Baud() string {
	tx, _, _ := strings.Cut(c.Rate, "/")
	return strings.TrimSpace(tx)
}

// Describe is the connection in a few words, for the log and who's online.
func (c *Caller) Describe() string {
	s := c.Via
	if b := c.Baud(); b != "" {
		s += " " + b
	}
	return s
}

// BBS is the running system.
type BBS struct {
	// Settings are the settings it began with; Conf is what is in force
	// (Reconfigure changes it while callers are on)
	Settings Settings
	live     atomic.Pointer[Settings]
	custom   atomic.Pointer[custom] // ReconfigureCustom's
	Store    *store.Store
	Files    *files.Store // nil: no file areas
	Log      *log.Logger
	// FTPAddress is where users are told to fetch files ("": no FTP)
	FTPAddress string
	// News is how articles made here are signed (newsgroup areas)
	News NewsSettings
	// Netmail sends FidoNet netmail (nil: the BBS is not on FidoNet)
	Netmail NetmailFunc
	// NetmailTo checks a netmail's address before it is written: whether
	// it can be sent, and its system as the nodelist names it ("": the
	// nodelist does not say)
	NetmailTo func(ftn.Addr) (string, error)
	// Nodelist is the FidoNet nodelist (nil: none)
	Nodelist func() *ftn.Nodelist
	// Email sends mail from u to an e-mail address, here or elsewhere;
	// reply is the mail it answers (nil if none).  Nil: no e-mail.
	Email EmailFunc
	// MailWatch is told of mail delivered to a user here (IMAP's IDLE)
	MailWatch func(user int64)
	// ImageBoards are the image boards, for the terminals (nil: none)
	ImageBoards ImageBoards
	// MenuAuth checks the passwords of accounts dmodem-login logs in (its
	// auth socket): external accounts, and with MenuAuthCreate new ones
	// (nil: none)
	MenuAuth interface {
		Check(user, pw string) (ok bool, backend string, err error)
	}
	MenuAuthCreate bool

	codesMu sync.Mutex
	codes   map[string]signInCode // sign-in codes by their hash

	dlMu   sync.Mutex
	recent map[recentDownload]time.Time // downloads counted, for resuming
	// Config edits the configuration file, on the sysop's menu (nil: none)
	Config *ConfigTools
	// Doors are the door programs (for text callers)
	Doors []*door.Door
	// the sysop's screens, menus and strings
	Screens *screens.Set
	Menus   map[string]*Menu
	Text    map[string]string
	// ScriptsDir has the sysop's JavaScript ("": no scripts)
	ScriptsDir string
	// Guard keeps addresses and names out, and the hack log (nil: none)
	Guard *guard.Guard
	// Events are the sysop's scheduled events (nil: none)
	Events *events.Scheduler
	// FeedAreas are the message areas news feeds post to (nil: none)
	FeedAreas []string
	// FeedStatus is how the feeds' readings have gone, for the sysop (nil:
	// no feeds)
	FeedStatus func() []FeedStatus
	// Weather is the callers' weather (nil: none); WeatherAtLogin: serious
	// warnings where a caller is are told them at the login
	Weather        *weather.Service
	WeatherAtLogin bool
	// Quotes are the stock quotes (nil: none), QuoteDefault the symbols a
	// caller with no list of their own sees
	Quotes       *quotes.Board
	QuoteDefault []string
	// Stats count logins, posts and the like
	Stats Stats
	// sysopAway: the sysop is not to be paged (pages leave a message)
	sysopAway atomic.Bool

	mu       sync.Mutex
	nodes    map[int]*Node
	failures map[string][]time.Time
	hubOnce  sync.Once
	chat     *hub
	relays   []Relay // chat networks' rooms (MRC, IRC links)
	// the rooms' service's nick, and how long registered rooms may go unused
	chanServ      string
	roomExpiry    time.Duration
	roomExpirySet bool
	geoMu         sync.Mutex
	geo           *geoip.File
	presMu        sync.Mutex
	presence      map[int]func(name string, online bool) // WatchPresence's
	presNext      int
	friendFns     map[int]func(user int64) // WatchFriends'
	friendNext    int

	// acctFails are the failed logins by account name; knownSources the
	// addresses that logged in as an account, and when (lockout.go)
	acctFails    map[string][]time.Time
	knownSources map[string]time.Time
}

// New makes the BBS of the settings and store.
func New(s Settings, st *store.Store, logger *log.Logger) *BBS {
	if logger == nil {
		logger = log.New(os.Stderr, "bbs: ", log.LstdFlags)
	}
	return &BBS{Settings: s, Store: st, Log: logger,
		nodes: map[int]*Node{}, failures: map[string][]time.Time{},
		acctFails: map[string][]time.Time{}, knownSources: map[string]time.Time{}}
}

// Node is a caller online.
type Node struct {
	Num    int
	Caller *Caller
	Since  time.Time

	b        *BBS
	user     *store.User
	activity string
	kick     func()
	chatOnce sync.Once
	cs       *chatState
	clock    *clock // the day's time limit, for a caller logged in
	sysopTap tap    // sysops watching the node
	place    atomic.Pointer[Place]
}

// ErrBusy: every node is taken.
var ErrBusy = errors.New("all lines are busy")

// Enter takes a node for a caller; kick is called to throw the caller off
// (on shutdown).  The node must be left with Leave.
func (b *BBS) Enter(c *Caller, kick func()) (*Node, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.nodes) >= b.Conf().MaxNodes {
		return nil, ErrBusy
	}
	n := 1
	for b.nodes[n] != nil {
		n++
	}
	node := &Node{Num: n, Caller: c, Since: time.Now(), b: b,
		activity: "Logging in", kick: kick}
	b.nodes[n] = node
	return node, nil
}

// Leave gives the node back, and adds the call to its user's call
// statistics.
func (n *Node) Leave() {
	n.stopClock()
	n.leaveChat()
	n.b.mu.Lock()
	delete(n.b.nodes, n.Num)
	u := n.user
	gone := u != nil && n.b.onlineLocked(u.ID) == 0
	c := n.Caller.Stat(n.Since, time.Now())
	n.b.mu.Unlock()
	if gone {
		n.b.tellPresence(u.Name, false)
	}
	if u != nil {
		if err := n.b.Store.AddCallStat(u.ID, c); err != nil {
			n.b.Log.Printf("node %d: the call statistics: %v", n.Num, err)
		}
	}
}

// Stat is the call of c from start to end, for the call statistics.
func (c *Caller) Stat(start, end time.Time) *store.CallStat {
	s := &store.CallStat{Via: c.Via, Rate: c.Rate, Modulation: ModulationName(c.Modulation),
		Start: start, End: end}
	if c.Via == "" {
		s.Via = "unknown"
	}
	if c.Bytes != nil {
		s.BytesIn, s.BytesOut, s.Counted = c.Bytes.In.Load(), c.Bytes.Out.Load(), true
	}
	return s
}

// ModulationName is a modulation as persons read it: app_dmodem's names
// (V34, V90, V32bis, K56Flex, Bell103) become V.34, V.90, V.32bis,
// K56flex, Bell 103; other names stay as they are.
func ModulationName(m string) string {
	switch m {
	case "K56Flex":
		return "K56flex"
	case "VFC":
		return "V.FC"
	}
	if rest, ok := strings.CutPrefix(m, "Bell"); ok && rest != "" && rest[0] >= '0' && rest[0] <= '9' {
		return "Bell " + rest
	}
	if len(m) > 1 && m[0] == 'V' && m[1] >= '0' && m[1] <= '9' {
		return "V." + m[1:]
	}
	return m
}

// User is the node's user, nil before the login.
func (n *Node) User() *store.User {
	n.b.mu.Lock()
	defer n.b.mu.Unlock()
	return n.user
}

// SetUser records the login.
func (n *Node) SetUser(u *store.User) {
	n.b.mu.Lock()
	was := n.user
	n.user = u
	came := u != nil && (was == nil || was.ID != u.ID) && n.b.onlineLocked(u.ID) == 1
	gone := was != nil && (u == nil || was.ID != u.ID) && n.b.onlineLocked(was.ID) == 0
	n.b.mu.Unlock()
	if gone {
		n.b.tellPresence(was.Name, false)
	}
	if came {
		n.b.tellPresence(u.Name, true)
	}
}

// onlineLocked is how many nodes the user is on.  b.mu is held.
func (b *BBS) onlineLocked(id int64) int {
	k := 0
	for _, o := range b.nodes {
		if o.user != nil && o.user.ID == id {
			k++
		}
	}
	return k
}

// WatchPresence has fn told when a user comes online (on their first
// node) and goes (off their last), until the returned func is called.
// fn must not block, nor call back into the node it is told of.
func (b *BBS) WatchPresence(fn func(name string, online bool)) (stop func()) {
	b.presMu.Lock()
	defer b.presMu.Unlock()
	if b.presence == nil {
		b.presence = map[int]func(string, bool){}
	}
	b.presNext++
	id := b.presNext
	b.presence[id] = fn
	return func() {
		b.presMu.Lock()
		delete(b.presence, id)
		b.presMu.Unlock()
	}
}

// tellPresence tells the watchers.
func (b *BBS) tellPresence(name string, online bool) {
	b.presMu.Lock()
	fns := make([]func(string, bool), 0, len(b.presence))
	for _, fn := range b.presence {
		fns = append(fns, fn)
	}
	b.presMu.Unlock()
	for _, fn := range fns {
		fn(name, online)
	}
}

// SetTerminal records how the caller came after all (a telnet caller that
// is a 3270), as who's online shows it.
func (n *Node) SetTerminal(via, terminal string) {
	n.b.mu.Lock()
	n.Caller.Via, n.Caller.Terminal = via, terminal
	n.b.mu.Unlock()
}

// SetRate records the caller's line rate ("tx/rx") once known.
func (n *Node) SetRate(rate string) {
	n.b.mu.Lock()
	n.Caller.Rate = rate
	n.b.mu.Unlock()
}

// SetIdent records what the caller's terminal said it is.
func (n *Node) SetIdent(ident string) {
	n.b.mu.Lock()
	n.Caller.Ident = ident
	n.b.mu.Unlock()
}

// Doing sets what the caller is doing, for who's online.
func (n *Node) Doing(what string) {
	n.b.mu.Lock()
	n.activity = what
	n.b.mu.Unlock()
}

// NodeInfo is a snapshot of a node.
type NodeInfo struct {
	Num      int
	User     string
	Via      string
	Since    time.Time
	Activity string
	Terminal string // its identification, else its terminal type
	Place    Place  // where the caller is, if known
}

// Nodes lists the callers online.
func (b *BBS) Nodes() []NodeInfo {
	b.mu.Lock()
	var out []NodeInfo
	var nodes []*Node
	for _, n := range b.nodes {
		name := ""
		if n.user != nil {
			name = n.user.Name
		}
		term := n.Caller.Ident
		if term == "" {
			term = n.Caller.Terminal
		}
		out = append(out, NodeInfo{n.Num, name, n.Caller.Describe(), n.Since, n.activity, term, Place{}})
		nodes = append(nodes, n)
	}
	b.mu.Unlock()
	// the places are found outside the lock: the first may read the
	// country database
	for i, n := range nodes {
		out[i].Place = n.Place()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Num < out[j].Num })
	return out
}

// KickAll throws every caller off.
func (b *BBS) KickAll() {
	b.mu.Lock()
	var kicks []func()
	for _, n := range b.nodes {
		if n.kick != nil {
			kicks = append(kicks, n.kick)
		}
	}
	b.mu.Unlock()
	for _, k := range kicks {
		k()
	}
}

// Errors of logins.
var (
	ErrBadLogin   = errors.New("wrong name or password")
	ErrLocked     = errors.New("this account is locked")
	ErrThrottled  = errors.New("too many failed logins; try again later")
	ErrNoNew      = errors.New("new accounts are not taken")
	ErrNameDenied = errors.New("that name is not allowed here")
)

// throttled reports whether source has failed too often lately.
func (b *BBS) throttled(source string) bool {
	if source == "" || b.Conf().ThrottleFails <= 0 {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	cut := time.Now().Add(-b.Conf().ThrottleTime)
	f := b.failures[source]
	for len(f) > 0 && f[0].Before(cut) {
		f = f[1:]
	}
	if len(f) == 0 {
		delete(b.failures, source)
	} else {
		b.failures[source] = f
	}
	return len(f) >= b.Conf().ThrottleFails
}

// Refuse says whether a connection to service (finger, nntp, [listen
// telnet] ...) from addr is to be closed: an address in the deny file, or
// banned.  It is logged, and to the hack log.
func (b *BBS) Refuse(service string, addr net.Addr) bool {
	a, ok := addr.(*net.TCPAddr)
	if !ok {
		return false // a unix socket's: the modem server, a menu
	}
	ip := a.IP.String()
	if no, why := b.Guard.Refused(ip); no {
		b.Log.Printf("%s: %s refused: %s", service, ip, why)
		b.Guard.Hack("%s %s: refused: %s", ip, service, why)
		return true
	}
	return false
}

// LocalSource is what failed logins are counted against for a caller on
// this machine (a loopback address: a modem server, a menu, a local proxy),
// whose address is everyone's: the account named, by service.  Repeated
// guesses at one account are throttled without shutting out the other
// callers that come the same way, and nothing is banned (bans are of
// "ip:" sources).
func LocalSource(service, name string) string {
	return "local:" + service + ":" + strings.ToLower(Clean(name, MaxNameLen))
}

// ban bans a source that is an address (not a caller ID), for the guard's
// ban time.
func (b *BBS) ban(source, why string) {
	if ip, ok := strings.CutPrefix(source, "ip:"); ok {
		b.Guard.Ban(ip, why)
	}
}

// failed counts a failed login (or a new account) against source, for
// throttled; "" counts nothing.
func (b *BBS) failed(source string) {
	if source == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	f := append(b.failures[source], time.Now())
	if len(f) > maxFailures {
		f = f[len(f)-maxFailures:]
	}
	b.failures[source] = f
	if len(b.failures) > maxFailSources {
		pruneFailures(b.failures, time.Now().Add(-b.Conf().ThrottleTime), maxFailSources/2)
	}
}

const (
	// maxFailSources is how many sources failed logins are kept for, at
	// most; past it, those failed longest ago are forgotten
	maxFailSources = 10000
	// maxFailures is how many failed logins are kept for a source
	maxFailures = 1000
)

// pruneFailures shrinks failures to keep sources at most: those whose last
// failure is before cut go first, then those whose last failure is oldest,
// so that a source failing now (one being throttled) is the last forgotten.
func pruneFailures(failures map[string][]time.Time, cut time.Time, keep int) {
	type last struct {
		source string
		at     time.Time
	}
	ls := make([]last, 0, len(failures))
	for k, f := range failures {
		if len(f) == 0 || f[len(f)-1].Before(cut) {
			delete(failures, k)
			continue
		}
		ls = append(ls, last{k, f[len(f)-1]})
	}
	if len(ls) <= keep {
		return
	}
	sort.Slice(ls, func(i, j int) bool { return ls[i].at.Before(ls[j].at) })
	for _, l := range ls[:len(ls)-keep] {
		delete(failures, l.source)
	}
}

// Login checks a name and password for the node.  A failure is delayed by
// FailDelay; a source that fails too often is turned away for a while.
func (n *Node) Login(name, pw string) (*store.User, error) {
	u, err := n.b.Authenticate(fmt.Sprintf("node %d", n.Num), n.Caller.Source, name, pw)
	if err != nil {
		return nil, err
	}
	return n.loggedIn(u, "password")
}

// Authenticate checks a name and password from source (an address or
// caller ID; "" for none), for a node or another service (who, for the
// log): a failure is delayed by FailDelay and counted against source, and
// a source that fails too often is turned away for a while.
func (b *BBS) Authenticate(who, source, name, pw string) (*store.User, error) {
	return b.authenticate(who, source, name, func() (*store.User, error) {
		u, err := b.Store.CheckPassword(name, pw)
		if errors.Is(err, store.ErrNotFound) {
			// a sign-in code, typed for the password: the name's
			if cu := b.spendCode(pw, func(c *store.User) bool { return strings.EqualFold(c.Name, name) }); cu != nil {
				b.Log.Printf("%s: %s by a sign-in code", who, cu.Name)
				return cu, nil
			}
		}
		if errors.Is(err, store.ErrNotFound) && b.MenuAuth != nil {
			u, err = b.menuLogin(who, name, pw)
		}
		return u, err
	})
}

// authenticate is a login by check, as name (for the log): throttled
// first; a store.ErrNotFound from check is a failure, delayed and counted
// against source and against the account name.
func (b *BBS) authenticate(who, source, name string, check func() (*store.User, error)) (*store.User, error) {
	return b.authenticateAs(who, source, name, accountKey(name), check)
}

// authenticateAs is authenticate with the account key that failures are
// counted against ("": none, as for a sign-in code, which names no
// account).
func (b *BBS) authenticateAs(who, source, name, account string, check func() (*store.User, error)) (*store.User, error) {
	if b.throttled(source) {
		b.Log.Printf("%s: %s: login refused, throttled", who, source)
		b.Guard.Hack("%s %s: login refused, throttled", source, who)
		b.ban(source, "too many failed logins")
		time.Sleep(b.Conf().FailDelay)
		return nil, ErrThrottled
	}
	if b.accountLocked(account, source) {
		b.Log.Printf("%s: %s: login as %q refused, too many failed logins as it", who, source, Clean(name, MaxNameLen))
		b.Guard.Hack("%s %s: login as %q refused, too many failed logins as it", source, who, Clean(name, MaxNameLen))
		time.Sleep(b.Conf().FailDelay)
		return nil, ErrThrottled
	}
	u, err := check()
	if errors.Is(err, store.ErrNotFound) {
		b.failed(source)
		b.accountFailed(account)
		b.Stats.LoginFailures.Add(1)
		b.Log.Printf("%s: %s: failed login as %q", who, source, Clean(name, MaxNameLen))
		b.Guard.Hack("%s %s: failed login as %q", source, who, Clean(name, MaxNameLen))
		if b.throttled(source) {
			b.ban(source, "too many failed logins")
		}
		time.Sleep(b.Conf().FailDelay)
		return nil, ErrBadLogin
	}
	if err != nil {
		b.Log.Printf("%s: login: %v", who, err)
		return nil, errors.New("the system is in trouble; try again later")
	}
	if u.Locked {
		b.Log.Printf("%s: %s: %s is locked", who, source, u.Name)
		b.Guard.Hack("%s %s: login as %s, a locked account", source, who, u.Name)
		time.Sleep(b.Conf().FailDelay)
		return nil, ErrLocked
	}
	b.accountLoggedIn(account, source)
	return u, nil
}

// menuLogin asks dmodem-login whether pw is the password of an account it
// logs in: an external one here, or (MenuAuthCreate) one not here yet,
// made then.  An account with a password of its own here is not
// dmodem-login's to answer for.  store.ErrNotFound: no.
func (b *BBS) menuLogin(who, name, pw string) (*store.User, error) {
	u, err := b.Store.UserByName(name)
	switch {
	case err == nil && !u.External:
		return nil, store.ErrNotFound
	case err == nil:
		name = u.Name
	case !errors.Is(err, store.ErrNotFound):
		return nil, err
	case !b.MenuAuthCreate || ValidName(name) != "" || b.Guard.NameDenied(name):
		return nil, store.ErrNotFound
	}
	ok, backend, err := b.MenuAuth.Check(name, pw)
	if err != nil {
		return nil, fmt.Errorf("dmodem-login's auth socket: %w", err)
	}
	if !ok {
		return nil, store.ErrNotFound
	}
	if u == nil {
		if u, err = b.Store.CreateUser(name, "", "", false); errors.Is(err, store.ErrExists) {
			u, err = b.Store.UserByName(name) // made meanwhile
		}
		if err != nil {
			return nil, err
		}
		b.Log.Printf("%s: new external user %s (dmodem-login, %s)", who, u.Name, backend)
	}
	b.Log.Printf("%s: %s's password by dmodem-login (%s)", who, u.Name, backend)
	b.Store.KeepOSCARKeys(u.ID, pw) // for AIM's digest logins, if kept
	b.Store.KeepCISKey(u.ID, pw)    // and CompuServe's
	b.Store.KeepMSNKey(u.ID, pw)    // and MSN's
	b.Store.KeepNTLMKey(u.ID, pw)   // and MSN Classic's
	b.Store.KeepYMSGKeys(u.ID, pw)  // and Yahoo's
	return u, nil
}

// LoginWith logs in the account check vouches for (how, for the log),
// throttled, delayed and counted as a password login is: check returns
// store.ErrNotFound for a failure.  CompuServe's Secure Login is one.
func (n *Node) LoginWith(name, how string, check func() (*store.User, error)) (*store.User, error) {
	u, err := n.b.authenticate(fmt.Sprintf("node %d", n.Num), n.Caller.Source, name, check)
	if err != nil {
		return nil, err
	}
	return n.loggedIn(u, how)
}

// LoginTrusted logs in a user an upstream menu vouched for (Caller's
// TrustedUser).  With create, a user unknown here gets an external account.
func (n *Node) LoginTrusted(name string, create bool) (*store.User, error) {
	b := n.b
	u, err := b.Store.UserByName(name)
	if errors.Is(err, store.ErrNotFound) && create {
		if msg := ValidName(name); msg != "" {
			return nil, fmt.Errorf("%s: %s", name, msg)
		}
		if b.Guard.NameDenied(name) {
			b.Guard.Hack("%s node %d: new external user %q refused by name_deny_file", n.Caller.Source, n.Num, name)
			return nil, ErrNameDenied
		}
		u, err = b.Store.CreateUser(name, "", "", false)
		if err == nil {
			b.Log.Printf("node %d: new external user %s", n.Num, u.Name)
		}
	}
	if err != nil {
		return nil, err
	}
	if u.Locked {
		return nil, ErrLocked
	}
	how := "upstream"
	if n.Caller.TrustedHow != "" {
		how = n.Caller.TrustedHow
	}
	return n.loggedIn(u, how)
}

// loggedIn makes u the node's user once let in (how, for the log): it records
// the login and the call, starts the call's clock and counts it.
func (n *Node) loggedIn(u *store.User, how string) (*store.User, error) {
	if err := n.b.Store.LoggedIn(u.ID); err != nil {
		return nil, err
	}
	n.SetUser(u)
	n.DeliverKept()
	n.startClock(u)
	if u.GeoShare && n.b.Conf().GeoUsers {
		if err := n.keepGeo(u.ID); err != nil {
			n.b.Log.Printf("node %d: where %s calls from: %v", n.Num, u.Name, err)
		}
	}
	if err := n.b.Store.AddCall(&store.Call{UserID: u.ID, Name: u.Name, Location: u.Location,
		Via: n.Caller.Via, Node: n.Num}); err != nil {
		n.b.Log.Printf("node %d: the last callers: %v", n.Num, err)
	}
	n.b.Stats.Logins.Add(1)
	n.Doing("Main menu")
	n.b.Log.Printf("node %d: %s logged in (%s, %s from %s)", n.Num, u.Name, how,
		n.Caller.Describe(), n.Caller.Remote)
	return u, nil
}

// CheckNewName says what is wrong with a new account's name for the
// node's caller ("": nothing but perhaps that it is taken).
func (n *Node) CheckNewName(name string) string {
	if msg := ValidName(name); msg != "" {
		return msg
	}
	if n.b.Guard.NameDenied(name) {
		n.b.Guard.Hack("%s node %d: new user %q refused by name_deny_file", n.Caller.Source, n.Num, Clean(name, MaxNameLen))
		return "That name is not allowed here."
	}
	return ""
}

// Register makes a new account for the node's caller and logs it in.
func (n *Node) Register(name, pw, location string) (*store.User, error) {
	b := n.b
	if !b.Conf().NewUsers {
		return nil, ErrNoNew
	}
	if msg := ValidName(name); msg != "" {
		return nil, errors.New(msg)
	}
	if msg := ValidPassword(pw, name); msg != "" {
		return nil, errors.New(msg)
	}
	if b.Guard.NameDenied(name) {
		b.Log.Printf("node %d: new user %q refused by name_deny_file", n.Num, Clean(name, MaxNameLen))
		b.Guard.Hack("%s node %d: new user %q refused by name_deny_file", n.Caller.Source, n.Num, Clean(name, MaxNameLen))
		return nil, ErrNameDenied
	}
	if b.throttled(n.Caller.Source) {
		return nil, ErrThrottled
	}
	u, err := b.Store.CreateUser(name, pw, Clean(location, MaxLocationLen), false)
	if errors.Is(err, store.ErrExists) {
		return nil, errors.New("that name is taken")
	}
	if err != nil {
		return nil, err
	}
	if err := b.Store.SetLevel(u.ID, b.Conf().NewUserLevel); err != nil {
		return nil, err
	}
	u.Level = b.Conf().NewUserLevel
	// a new account counts against the source like a failure, so that
	// one caller cannot make thousands
	b.failed(n.Caller.Source)
	b.Log.Printf("node %d: new user %s", n.Num, u.Name)
	return n.loggedIn(u, "new user")
}

// MOTDText is the message of the day: MOTD, then MOTDFile.
func (b *BBS) MOTDText() string {
	text := b.Conf().MOTD
	if b.Conf().MOTDFile != "" {
		if data, err := os.ReadFile(b.Conf().MOTDFile); err == nil {
			if len(data) > 8192 {
				data = data[:8192]
			}
			if text != "" {
				text += "\n"
			}
			text += string(data)
		}
	}
	return text
}

// Post cleans and posts a message.
func (n *Node) Post(a *store.Area, to, subject string, body []string, replyTo int64) (int64, error) {
	return n.PostWith(a, to, subject, body, replyTo, PostOpts{})
}

// PostOpts are a post's choices: under the poster's alias (where the area
// allows), a poll's answers.
type PostOpts struct {
	Alias bool
	Poll  []string
}

// MaxPollAnswers is the most answers a poll has.
const MaxPollAnswers = 10

// PostWith is Post with choices.
func (n *Node) PostWith(a *store.Area, to, subject string, body []string, replyTo int64, o PostOpts) (int64, error) {
	u := n.User()
	if u == nil {
		return 0, errors.New("not logged in")
	}
	var answers []string
	for _, p := range o.Poll {
		if p = Clean(p, 60); p != "" {
			answers = append(answers, p)
		}
	}
	if o.Poll != nil && (len(answers) < 2 || len(answers) > MaxPollAnswers) {
		return 0, fmt.Errorf("a poll has 2 to %d answers", MaxPollAnswers)
	}
	from := u.Name
	if o.Alias {
		if !a.Aliases {
			return 0, errors.New("this area takes no aliases")
		}
		if u.Alias == "" {
			return 0, errors.New("you have no alias (set one in your profile)")
		}
		from = u.Alias
	}
	if !n.b.CanPost(u, a) {
		if a.SysopOnly {
			return 0, errors.New("only the sysop posts here")
		}
		return 0, errors.New("your access does not allow posting here")
	}
	m := &store.Message{AreaID: a.ID, FromID: u.ID, From: from,
		To: Clean(to, MaxNameLen), Subject: Clean(subject, MaxSubjectLen),
		Body: CleanBody(body), ReplyTo: replyTo, Country: n.Place().Country}
	if m.To == "" {
		m.To = "All"
	}
	if m.Subject == "" {
		return 0, errors.New("a message needs a subject")
	}
	if m.Body == "" {
		return 0, errors.New("the message is empty")
	}
	n.b.MakeArticle(u, a, m)
	id, err := n.b.Store.Post(m)
	if err == nil && answers != nil {
		err = n.b.Store.SetPoll(id, answers)
	}
	if err == nil {
		n.b.Stats.Posts.Add(1)
		as := ""
		if o.Alias {
			as = " as " + from
		}
		n.b.Log.Printf("node %d: %s posted #%d in %s%s", n.Num, u.Name, id, a.Name, as)
	}
	return id, err
}

// SendMail cleans and sends a private message.
func (n *Node) SendMail(to, subject string, body []string, replyTo int64) error {
	u := n.User()
	if u == nil {
		return errors.New("not logged in")
	}
	mail := n.b.LevelOf(u).Mail
	if name, addr, ok := SplitNetmail(to); ok {
		if !mail {
			return errors.New("your access allows mail only to the sysop")
		}
		return n.sendNetmail(u, name, addr, subject, body, replyTo)
	}
	if IsEmailAddress(to) {
		return n.sendEmail(u, strings.TrimSpace(to), subject, body, replyTo)
	}
	rcpt, err := n.b.Store.UserByName(strings.TrimSpace(to))
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("there is no user %q", Clean(to, MaxNameLen))
	}
	if err != nil {
		return err
	}
	// a user who may not mail may still write to the sysop (to be validated)
	if !mail && !rcpt.Sysop {
		return errors.New("your access allows mail only to the sysop")
	}
	m := &store.Message{FromID: u.ID, From: u.Name, ToID: rcpt.ID, To: rcpt.Name,
		Subject: Clean(subject, MaxSubjectLen), Body: CleanBody(body), ReplyTo: replyTo}
	if m.Subject == "" {
		return errors.New("a message needs a subject")
	}
	if m.Body == "" {
		return errors.New("the message is empty")
	}
	if _, err := n.b.Store.SendMail(m); err != nil {
		return err
	}
	n.b.Stats.Mail.Add(1)
	n.b.tellMail(rcpt.ID, u.Name, m.Subject)
	n.b.Log.Printf("node %d: %s sent mail to %s", n.Num, u.Name, rcpt.Name)
	return nil
}

// ChangePassword checks the old password and sets the new.
func (n *Node) ChangePassword(old, pw string) error {
	u := n.User()
	if u == nil {
		return errors.New("not logged in")
	}
	if u.External {
		return errors.New("your password is kept by the system you came from")
	}
	if _, err := n.b.Store.CheckPassword(u.Name, old); err != nil {
		time.Sleep(n.b.Conf().FailDelay)
		return errors.New("that is not your password")
	}
	if msg := ValidPassword(pw, u.Name); msg != "" {
		return errors.New(msg)
	}
	if err := n.b.Store.SetPassword(u.ID, pw); err != nil {
		return err
	}
	n.b.Log.Printf("node %d: %s changed their password", n.Num, u.Name)
	return nil
}

// Refresh rereads the node's user (post counts, sysop rights).
func (n *Node) Refresh() *store.User {
	u := n.User()
	if u == nil {
		return nil
	}
	if fresh, err := n.b.Store.UserByID(u.ID); err == nil {
		n.SetUser(fresh)
		return fresh
	}
	return u
}

// DeleteMessage removes a message: its author's, or any for a sysop.
func (n *Node) DeleteMessage(m *store.Message) error {
	u := n.User()
	if u == nil || !(u.Sysop || u.ID == m.FromID) {
		return errors.New("only its author or the sysop deletes a message")
	}
	if err := n.b.Store.DeleteMessage(m.ID); err != nil {
		return err
	}
	n.b.Log.Printf("node %d: %s deleted message #%d", n.Num, u.Name, m.ID)
	return nil
}

// AreaNew is an area with the user's count of new messages.
type AreaNew struct {
	*store.Area
	New int
}

// AreasFor lists the areas with u's new counts.
func (b *BBS) AreasFor(u *store.User) ([]AreaNew, error) {
	areas, err := b.Store.Areas()
	if err != nil {
		return nil, err
	}
	out := make([]AreaNew, 0, len(areas))
	for _, a := range areas {
		if !b.CanRead(u, a) {
			continue
		}
		n, err := b.Store.NewCount(u.ID, a.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, AreaNew{a, n})
	}
	return out, nil
}

// FeedStatus is how a news feed's reading has gone.
type FeedStatus struct {
	Name, Area string
	Last, Next time.Time // zero: not yet
	Posted     int       // since the BBS started
	Err        string    // the last reading's failure ("": it worked)
}
