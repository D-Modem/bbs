package server

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/D-Modem/bbs/internal/acme"
	"github.com/D-Modem/bbs/internal/aol"
	"github.com/D-Modem/bbs/internal/api"
	"github.com/D-Modem/bbs/internal/certs"

	"github.com/D-Modem/bbs/internal/bbs"
	"github.com/D-Modem/bbs/internal/config"
	"github.com/D-Modem/bbs/internal/dnsd"
	"github.com/D-Modem/bbs/internal/door"
	"github.com/D-Modem/bbs/internal/email"
	"github.com/D-Modem/bbs/internal/events"
	"github.com/D-Modem/bbs/internal/feeds"
	"github.com/D-Modem/bbs/internal/fido"
	"github.com/D-Modem/bbs/internal/finger"
	"github.com/D-Modem/bbs/internal/ftp"
	"github.com/D-Modem/bbs/internal/gemini"
	"github.com/D-Modem/bbs/internal/gopher"
	"github.com/D-Modem/bbs/internal/guard"
	"github.com/D-Modem/bbs/internal/imageboard"
	"github.com/D-Modem/bbs/internal/ircd"
	"github.com/D-Modem/bbs/internal/irclink"
	"github.com/D-Modem/bbs/internal/logo"
	"github.com/D-Modem/bbs/internal/marvel"
	"github.com/D-Modem/bbs/internal/mrc"
	"github.com/D-Modem/bbs/internal/msn"
	"github.com/D-Modem/bbs/internal/nntp"
	"github.com/D-Modem/bbs/internal/oscar"
	"github.com/D-Modem/bbs/internal/phone"
	"github.com/D-Modem/bbs/internal/qwk"
	"github.com/D-Modem/bbs/internal/qwknet"
	"github.com/D-Modem/bbs/internal/screens"
	"github.com/D-Modem/bbs/internal/sockets"
	"github.com/D-Modem/bbs/internal/store"
	"github.com/D-Modem/bbs/internal/uiblock"
	"github.com/D-Modem/bbs/internal/weather"
	"github.com/D-Modem/bbs/internal/ymsg"
)

// Config is the whole configuration.
type Config struct {
	Settings bbs.Settings
	Graphics uiblock.Graphics
	LogoFile string // [general] logo: a PNG, for sixel terminals and 3270s

	FilesDir     string // file areas' files
	MaxFileSize  int64
	UploadQuota  int64         // a user's uploads a day (0: no limit)
	ZmodemZstd   bool          // ZMODEM compresses with zstd where the caller's program can
	FTP          *ftp.Settings // nil: no FTP server
	FTPAdvertise string        // the FTP server's address, as users are told it

	News        bbs.NewsSettings
	MaxArticle  int64
	NNTP        *nntp.ServerSettings // nil: no NNTP server
	Peers       []*nntp.Peer
	Mail        *email.Settings // [mail]; nil: no e-mail
	MailServers []*MailServer
	Fido        *fido.Settings // nil: not on FidoNet
	QWKNets     []*qwknet.Net  // [qwknet NAME]: QWK networks this is a node of
	Binkp       *BinkpSettings // nil: no binkp answering
	Doors       []*door.Door
	Finger      *finger.Settings  // nil: no finger server
	IRC         *ircd.Settings    // nil: no IRC server
	OSCAR       *oscar.Settings   // nil: no AIM/ICQ server
	AOL         *aol.Settings     // nil: no host for AOL clients
	MSN         *msn.Settings     // nil: no MSN Messenger server
	Marvel      *marvel.Settings  // nil: no host for the MSN (1995) client over TCP
	YMSG        *ymsg.Settings    // nil: no Yahoo! Messenger server
	ACME        *acme.Settings    // nil: no ACME client; certificates are the sysop's files
	MRC         *mrc.Settings     // nil: not on Multi Relay Chat
	IRCLink     *irclink.Settings // nil: not linked to an IRC network
	Screens     *screens.Set      // nil: no screens of the sysop's
	ScriptsDir  string            // "": no scripts
	Menus       map[string]*bbs.Menu
	Text        map[string]string // [strings]
	HTTP        *api.Settings     // nil: no HTTP API
	Chan        imageboard.Settings
	Gopher      *gopher.Settings  // nil: no gopher server
	Gemini      *gemini.Settings  // nil: no Gemini server
	Feeds       *feeds.Settings   // nil: no news feeds
	Weather     *weather.Settings // nil: no weather
	// WeatherAtLogin: callers are told of serious weather warnings where
	// they are when they log in
	WeatherAtLogin  bool
	Quotes          *QuoteSettings // nil: no stock quotes
	Time            *TimeSettings  // nil: no [time], [ntp], [nts] or [ptp]
	DNS             *dnsd.Settings // nil: no DNS server
	Database        string
	Log             string // syslog, stderr, none, or a file
	Listeners       []*Listener
	Warnings        []string
	Guard           *guard.Guard     // [security]
	KeepNTLM        bool             // [security] ntlm: keep the hashes NTLM sign-ins check
	RunAs           *sockets.Account // [general] user and group: who serve becomes, its ports bound (nil: as it is started)
	MenuAuth        *MenuAuth        // [dmodem-login]: passwords asked of dmodem-login (nil: none)
	Events          []*events.Event
	acmeHTTPDefault bool // [acme] has no http_address: acmeHTTP settles it
}

// DefaultListeners are used when the file has no [listen] section: telnet
// (and TN3270 and TN5250) for everyone, and app_dmodem's [bbs] default, a raw port on
// 127.0.0.1:2323, for modem callers.
func DefaultListeners() []*Listener {
	return []*Listener{
		{Name: "telnet", Kind: "telnet", Address: ":2300", Via: "telnet", TN3270: true, TN5250: true,
			ANSI: "auto", UTF8: "auto", Sixel: "auto", RIP: "auto", PETSCII: "no", VT: "auto", MaxPerIP: 4},
		{Name: "modem", Kind: "raw", Address: "127.0.0.1:2323", Via: "modem",
			ANSI: "auto", UTF8: "no", Sixel: "no", RIP: "auto", PETSCII: "no", VT: "auto", HeaderTimeout: 10 * time.Second},
	}
}

// Load reads the configuration file (path "" for none: the defaults).
func Load(path string) (*Config, error) {
	cf := &config.File{}
	if path != "" {
		var err error
		if cf, err = config.Load(path); err != nil {
			return nil, err
		}
	}
	return load(cf)
}

// Parse reads a configuration from a file's contents, as Load would: for
// checking a file before it is written.
func Parse(data []byte) (*Config, error) {
	cf, err := config.Parse(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return load(cf)
}

// load is the configuration a parsed file says, every section read and
// checked; with sections but no [listen], an error; with no file at all,
// the default listeners. Unknown keys and unknown sections are warnings:
// the BBS starts without them.
func load(cf *config.File) (*Config, error) {
	c := &Config{Settings: bbs.Defaults(), Database: "bbs.db", Log: "stderr", FilesDir: "files"}
	if err := c.general(cf.Get("general", "")); err != nil {
		return nil, fmt.Errorf("[general] %w", err)
	}
	if err := c.files(cf.Get("general", "")); err != nil {
		return nil, fmt.Errorf("[general] %w", err)
	}
	if err := c.databaseSection(cf); err != nil {
		return nil, fmt.Errorf("[database] %w", err)
	}
	if err := c.acmeSection(cf); err != nil {
		return nil, err
	}
	if err := c.newsSections(cf); err != nil {
		return nil, err
	}
	if err := c.fidoSections(cf); err != nil {
		return nil, err
	}
	if err := c.mailSections(cf); err != nil {
		return nil, err
	}
	if err := c.qwkNets(cf); err != nil {
		return nil, err
	}
	if err := c.ircSection(cf); err != nil {
		return nil, err
	}
	if err := c.oscarSection(cf); err != nil {
		return nil, err
	}
	if err := c.aolSection(cf); err != nil {
		return nil, err
	}
	if err := c.ymsgSection(cf); err != nil {
		return nil, err
	}
	if err := c.msnSection(cf); err != nil {
		return nil, err
	}
	if err := c.marvelSection(cf); err != nil {
		return nil, err
	}
	if err := c.mrcSection(cf); err != nil {
		return nil, err
	}
	if err := c.irclinkSection(cf); err != nil {
		return nil, err
	}
	if err := c.timeSections(cf); err != nil {
		return nil, err
	}
	if err := c.feedSections(cf); err != nil {
		return nil, err
	}
	if err := c.infoSections(cf); err != nil {
		return nil, err
	}
	if err := c.levelSections(cf); err != nil {
		return nil, err
	}
	if err := c.doorSections(cf); err != nil {
		return nil, err
	}
	if err := c.chanSection(cf.Get("chan", "")); err != nil {
		return nil, fmt.Errorf("[chan] %w", err)
	}
	if err := c.httpSection(cf.Get("http", "")); err != nil {
		return nil, fmt.Errorf("[http] %w", err)
	}
	if err := c.customSections(cf); err != nil {
		return nil, err
	}
	if err := c.ftpSection(cf.Get("ftp", "")); err != nil {
		return nil, fmt.Errorf("[ftp] %w", err)
	}
	if err := c.securitySection(cf.Get("security", "")); err != nil {
		return nil, fmt.Errorf("[security] %w", err)
	}
	if err := c.backupSection(cf.Get("backup", "")); err != nil {
		return nil, fmt.Errorf("[backup] %w", err)
	}
	if err := c.loginSection(cf.Get("dmodem-login", "")); err != nil {
		return nil, fmt.Errorf("[dmodem-login] %w", err)
	}
	for _, sec := range cf.All("event") {
		e, err := c.event(sec)
		if err != nil {
			return nil, fmt.Errorf("[event %s] %w", sec.Name, err)
		}
		for _, o := range c.Events {
			if o.Name == e.Name {
				return nil, fmt.Errorf("[event %s] given twice", e.Name)
			}
		}
		c.Events = append(c.Events, e)
	}
	names := map[string]bool{}
	for _, sec := range cf.All("listen") {
		l, err := listener(sec, c.acmeNames())
		if err != nil {
			return nil, fmt.Errorf("[listen %s] %w", sec.Name, err)
		}
		if names[l.Name] {
			return nil, fmt.Errorf("[listen %s] given twice", l.Name)
		}
		names[l.Name] = true
		if l.Kind == "ssh" && len(l.HostKeys) == 0 {
			l.HostKeys = DefaultHostKeys(c.DataDir())
		}
		c.Listeners = append(c.Listeners, l)
		c.warn(l)
	}
	if len(cf.Sections) > 0 && len(c.Listeners) == 0 {
		return nil, errors.New("no [listen ...] section: nothing to answer")
	}
	if len(c.Listeners) == 0 {
		c.Listeners = DefaultListeners()
	}
	c.acmeHTTP()
	if err := c.dnsSection(cf); err != nil {
		return nil, err
	}
	if err := c.sharedPortsCheck(); err != nil {
		return nil, err
	}
	for _, s := range cf.Sections {
		if !KnownSection(s.Kind) {
			s.MarkUsed() // its keys are not each a warning too
			head := s.Kind
			if s.Name != "" {
				head += " " + s.Name
			}
			c.Warnings = append(c.Warnings, fmt.Sprintf("line %d: unknown section [%s]: the BBS does not use it", s.Line, head))
		}
	}
	for _, u := range cf.Unused() {
		c.Warnings = append(c.Warnings, "unknown option "+u)
	}
	return c, nil
}

// knownSections are the kinds of section the BBS reads.
var knownSections = map[string]bool{}

// init fills knownSections.
func init() {
	for _, k := range strings.Fields(`general database security acme backup dmodem-login event listen ftp
		news nntp peer qwknet fido binkp link door finger gopher gemini time ntp nts ptp
		dns dnsrecord irc oscar aol msn marvel ymsg mrc irclink ircpeer menu strings http
		level chan feeds feed weather quotes mail smarthost pop3 imap smtp mx lmtp`) {
		knownSections[k] = true
	}
}

// KnownSection reports whether the BBS reads sections of this kind
// (bbs.ConfigTools' Known). The BBS starts with a section it does not
// know, and warns of it.
func KnownSection(kind string) bool {
	return knownSections[kind]
}

// DataDir is where the BBS keeps what it makes (host keys): beside an
// SQLite database, or here for a server's.
func (c *Config) DataDir() string {
	if store.IsFile(c.Database) {
		return filepath.Dir(strings.TrimPrefix(c.Database, "sqlite:"))
	}
	return "."
}

// databaseSection reads [database]: the database by its parts (driver,
// host and port or socket, username, password, database, options), made
// into the address the store opens, with every part escaped as it must
// be. With [database], [general] database is not used: a warning if
// both are set.
func (c *Config) databaseSection(cf *config.File) error {
	d := cf.Get("database", "")
	if d == nil {
		return nil
	}
	conn := store.Conn{Driver: d.String("driver", ""), Host: d.String("host", ""), Port: d.String("port", ""),
		Socket: d.String("socket", ""), User: d.String("username", ""), Password: d.String("password", ""),
		Database: d.String("database", ""), Options: d.String("options", "")}
	addr, err := conn.Address()
	if err != nil {
		return err
	}
	if cf.Get("general", "").Has("database") {
		c.Warnings = append(c.Warnings, "[general] database and [database] are both set: the BBS uses [database] (remove database from [general])")
	}
	c.Database = addr
	return nil
}

// general reads [general]: the database, log, the BBS's name and texts,
// user and group to run as, the logos and 3270 graphics, and the limits and
// timeouts.  Files it names (banner_file, motd_file, logos) are read now.
func (c *Config) general(g *config.Section) error {
	s := &c.Settings
	var err error
	c.Database = g.String("database", c.Database)
	c.Log = g.String("log", c.Log)
	s.Name = g.String("name", s.Name)
	s.Sysop = g.String("sysop", s.Sysop)
	s.Location = g.String("location", s.Location)
	s.PostalAddress = g.String("postal_address", "")
	s.Phone = g.String("phone", "")
	s.Addresses = g.String("addresses", "")
	s.Banner = g.String("banner", s.Banner)
	if f := g.String("banner_file", ""); f != "" {
		data, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		s.Banner = strings.TrimRight(string(data), "\n")
	}
	s.MOTD = g.String("motd", s.MOTD)
	s.MOTDFile = g.String("motd_file", s.MOTDFile)
	s.Goodbye = g.String("goodbye", s.Goodbye)
	if s.GeoIP = g.String("geoip", ""); s.GeoIP != "" {
		if _, err := os.Stat(s.GeoIP); err != nil {
			c.Warnings = append(c.Warnings, fmt.Sprintf("geoip: %v: callers' countries are not known until it is there", err))
		}
	}
	s.GeoCredit, s.GeoCreditURL = g.String("geoip_credit", ""), g.String("geoip_credit_url", "")
	if u := s.GeoCreditURL; u != "" && !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
		return fmt.Errorf("geoip_credit_url: an http(s) address, not %q", u)
	}
	if s.GeoUsers, err = g.Bool("geoip_users", s.GeoUsers); err != nil {
		return err
	}
	if s.GeoPrefill, err = g.Bool("geoip_prefill", s.GeoPrefill); err != nil {
		return err
	}
	if s.PhoneCountry = strings.ToUpper(g.String("phone_country", "")); s.PhoneCountry != "" && !phone.Known(s.PhoneCountry) {
		return fmt.Errorf("phone_country: %q is not a country with a calling code (an ISO 3166 code: US, GB, DE)", s.PhoneCountry)
	}
	if u := g.String("user", ""); u != "" {
		if c.RunAs, err = sockets.Lookup(u, g.String("group", "")); err != nil {
			return err
		}
	} else if g.Has("group") {
		return errors.New("group: with user only")
	}
	s.QWKID = strings.ToUpper(g.String("qwk_id", s.QWKID))
	if s.QWKID != "" && !qwk.ValidID(s.QWKID) {
		return errors.New("qwk_id: 1 to 8 letters and digits")
	}
	if s.PageCommand, err = door.Split(g.String("page_command", "")); err != nil {
		return fmt.Errorf("page_command: %w", err)
	}
	if s.NewUsers, err = g.Bool("new_users", s.NewUsers); err != nil {
		return err
	}
	if s.LineSpeeds, err = g.Bool("line_speeds", true); err != nil {
		return err
	}
	if v := g.String("line_speed", "off"); v != "" {
		bps, ok := bbs.ParseLineSpeed(v)
		if !ok {
			return fmt.Errorf("line_speed: %q is not one of off, %s", v, lineSpeedList())
		}
		s.LineSpeedDefault = bps
	}
	if s.LineSpeedAsk, err = g.Bool("line_speed_ask", false); err != nil {
		return err
	}
	if c.Graphics.Symbols, err = g.Bool("tn3270_symbols", true); err != nil {
		return err
	}
	if c.Graphics.Vector, err = g.Bool("tn3270_vector", true); err != nil {
		return err
	}
	c.LogoFile = g.String("logo", "")
	// 3270s may have a logo of their own (one-color, cut into cells)
	c.Graphics.LogoFile = g.String("tn3270_logo", c.LogoFile)
	for _, f := range []string{c.LogoFile, c.Graphics.LogoFile} {
		if f != "" {
			if _, err := logo.Load(f); err != nil {
				return fmt.Errorf("logo %s: %w", f, err)
			}
		}
	}
	ints := []struct {
		key      string
		p        *int
		min, max int
	}{
		{"max_nodes", &s.MaxNodes, 1, 1000},
		{"attempts", &s.Attempts, 1, 10},
		{"throttle_failures", &s.ThrottleFails, 0, 1000},
		{"account_lock_failures", &s.AccountLockFails, 0, 1000},
	}
	for _, i := range ints {
		if *i.p, err = g.Int(i.key, *i.p, i.min, i.max); err != nil {
			return err
		}
	}
	durs := []struct {
		key      string
		p        *time.Duration
		min, max int
	}{
		{"fail_delay", &s.FailDelay, 0, 60},
		{"login_timeout", &s.LoginTimeout, 10, 3600},
		{"idle_timeout", &s.IdleTimeout, 30, 86400},
		{"throttle_time", &s.ThrottleTime, 1, 86400},
		{"account_lock_time", &s.AccountLockTime, 1, 3600},
	}
	for _, d := range durs {
		if *d.p, err = g.Seconds(d.key, int(*d.p/time.Second), d.min, d.max); err != nil {
			return err
		}
	}
	return nil
}

// event reads an [event NAME]: a program run daily at a time, or every so
// many minutes.
func (c *Config) event(sec *config.Section) (*events.Event, error) {
	if sec.Name == "" {
		return nil, errors.New("an event needs a name: [event backup]")
	}
	e := &events.Event{Name: strings.ToLower(sec.Name), At: sec.String("at", "")}
	cmd, err := events.Split(sec.String("command", ""))
	if err != nil {
		return nil, fmt.Errorf("command: %v", err)
	}
	if len(cmd) == 0 {
		return nil, errors.New("command: none given (a program and its arguments; no shell)")
	}
	if _, err := exec.LookPath(cmd[0]); err != nil {
		c.Warnings = append(c.Warnings, fmt.Sprintf("[event %s] command: %v", e.Name, err))
	}
	e.Command = cmd
	mins, err := sec.Int("every", 0, 0, 7*24*60)
	if err != nil {
		return nil, err
	}
	e.Every = events.Minutes(mins)
	switch {
	case e.At != "" && e.Every > 0:
		return nil, errors.New("at or every, not both")
	case e.At != "":
		if err := events.ParseAt(e.At); err != nil {
			return nil, fmt.Errorf("at: %v", err)
		}
	case e.Every <= 0:
		return nil, errors.New("at = HH:MM (daily) or every = MINUTES")
	}
	if e.Timeout, err = sec.Seconds("timeout", 600, 1, 24*3600); err != nil {
		return nil, err
	}
	return e, nil
}

// MenuAuth is [dmodem-login]'s: dmodem-login's auth socket, asked for the
// passwords of the accounts it logs in.
type MenuAuth struct {
	Socket  string
	Create  bool          // a user dmodem-login knows and the BBS does not gets an account
	Timeout time.Duration // for its answer
}

// loginSection reads [dmodem-login].
func (c *Config) loginSection(sec *config.Section) error {
	if sec == nil {
		return nil
	}
	m := &MenuAuth{Socket: sec.String("auth_socket", "")}
	if m.Socket == "" {
		return nil
	}
	if !strings.HasPrefix(m.Socket, "/") {
		return fmt.Errorf("auth_socket: %q: a unix socket's path", m.Socket)
	}
	var err error
	if m.Create, err = sec.Bool("create_users", true); err != nil {
		return err
	}
	if m.Timeout, err = sec.Seconds("timeout", 15, 1, 300); err != nil {
		return err
	}
	c.MenuAuth = m
	return nil
}

// backupSection reads [backup]: where backups go (beside an SQLite
// database by default), when, how many are kept.
func (c *Config) backupSection(sec *config.Section) error {
	b := &c.Settings.Backup
	def := "" // a server's database: none, said when one is made
	if store.IsFile(c.Database) {
		def = filepath.Join(c.DataDir(), "backups")
	}
	b.Dir = sec.String("dir", def)
	if b.At = sec.String("at", ""); b.At != "" {
		if err := events.ParseAt(b.At); err != nil {
			return fmt.Errorf("at: %w", err)
		}
	}
	var err error
	if b.Keep, err = sec.Int("keep", 7, 0, 10000); err != nil {
		return err
	}
	if b.Files, err = sec.Bool("files", true); err != nil {
		return err
	}
	return nil
}

// securitySection reads [security]: the deny files, the hack log, bans.
func (c *Config) securitySection(sec *config.Section) error {
	g := &guard.Guard{}
	c.Guard = g
	if sec == nil {
		return nil
	}
	g.DenyFile = sec.String("deny_file", "")
	g.NameDenyFile = sec.String("name_deny_file", "")
	g.HackLog = sec.String("hack_log", "")
	mins, err := sec.Int("ban_minutes", 0, 0, 7*24*60)
	if err != nil {
		return err
	}
	g.BanTime = time.Duration(mins) * time.Minute
	if c.KeepNTLM, err = sec.Bool("ntlm", false); err != nil {
		return err
	}
	for _, w := range g.Check() {
		c.Warnings = append(c.Warnings, "[security] "+w)
	}
	return nil
}

// listener reads a [listen NAME]: its type, address and options, refusing
// those its type cannot have and a tls_cert whose key does not load.
func listener(sec *config.Section, acmeNames []string) (*Listener, error) {
	if sec.Name == "" {
		return nil, errors.New("a listener needs a name: [listen NAME]")
	}
	l := &Listener{Name: sec.Name, Kind: strings.ToLower(sec.String("type", "telnet"))}
	switch l.Kind {
	case "telnet", "raw", "rlogin", "ssh":
	default:
		return nil, fmt.Errorf("type: %q is not telnet, raw, rlogin or ssh", l.Kind)
	}
	l.Address = sec.String("address", "")
	if l.Address == "" {
		return nil, errors.New("address: none given")
	}
	if !l.Unix() {
		if _, _, err := net.SplitHostPort(l.Address); err != nil {
			return nil, fmt.Errorf("address: %v", err)
		}
	}
	if l.Kind == "ssh" && l.Unix() {
		return nil, errors.New("address: ssh is for a TCP port")
	}
	via := map[string]string{"telnet": "telnet", "raw": "modem", "rlogin": "rlogin", "ssh": "ssh"}[l.Kind]
	l.Via = sec.String("via", via)
	var err error
	if l.TN3270, err = sec.Bool("tn3270", l.Kind == "telnet"); err != nil {
		return nil, err
	}
	if sec.Has("tn3270") && l.Kind != "telnet" {
		return nil, errors.New("tn3270: only for type = telnet")
	}
	if l.TN5250, err = sec.Bool("tn5250", l.Kind == "telnet"); err != nil {
		return nil, err
	}
	if sec.Has("tn5250") && l.Kind != "telnet" {
		return nil, errors.New("tn5250: only for type = telnet")
	}
	for _, o := range []struct {
		key string
		p   *string
		def string
	}{{"ansi", &l.ANSI, "auto"}, {"utf8", &l.UTF8, map[bool]string{true: "auto", false: "no"}[l.Kind == "telnet" || l.Kind == "ssh"]},
		{"sixel", &l.Sixel, map[bool]string{true: "auto", false: "no"}[l.Kind == "telnet" || l.Kind == "ssh"]},
		{"petscii", &l.PETSCII, "no"}, {"rip", &l.RIP, "auto"}, {"vt", &l.VT, "auto"}} {
		*o.p = strings.ToLower(sec.String(o.key, o.def))
		switch *o.p {
		case "auto", "yes", "no":
		default:
			return nil, fmt.Errorf("%s: %q is not auto, yes or no", o.key, *o.p)
		}
	}
	if l.Header, err = sec.Bool("header", false); err != nil {
		return nil, err
	}
	if l.HeaderTimeout, err = sec.Seconds("header_timeout", 10, 1, 300); err != nil {
		return nil, err
	}
	if l.Handoff, err = sec.Bool("handoff", false); err != nil {
		return nil, err
	}
	if l.Handoff && (!l.Unix() || !l.Header || l.Kind != "raw") {
		return nil, errors.New("handoff: needs type = raw on a unix socket, and header = yes")
	}
	if l.TrustUser, err = sec.Bool("trust_user", false); err != nil {
		return nil, err
	}
	if l.TrustUser && !l.Header && l.Kind != "rlogin" {
		return nil, errors.New("trust_user: needs header = yes (or type = rlogin)")
	}
	if l.CreateUsers, err = sec.Bool("create_users", false); err != nil {
		return nil, err
	}
	if l.Kind == "ssh" && (l.Header || l.TrustUser) {
		return nil, errors.New("header, trust_user: not for ssh (SSH logs its users in itself)")
	}
	if l.HostKeys = strings.Fields(sec.String("host_keys", "")); len(l.HostKeys) > 0 && l.Kind != "ssh" {
		return nil, errors.New("host_keys: only for type = ssh")
	}
	if l.Legacy, err = sec.Bool("legacy", false); err != nil {
		return nil, err
	}
	l.CertFile, l.KeyFile = sec.String("tls_cert", ""), sec.String("tls_key", "")
	if (l.CertFile == "") != (l.KeyFile == "") && !certs.IsACME(l.CertFile) {
		return nil, errors.New("tls_cert and tls_key: both, or neither (or tls_cert = acme)")
	}
	if l.CertFile != "" && (l.Kind != "telnet" && l.Kind != "raw" || l.Unix()) {
		return nil, errors.New("tls_cert: only for telnet and raw listeners on a TCP port")
	}
	if l.CertFile != "" {
		if err := certs.Check(l.CertFile, l.KeyFile, acmeNames); err != nil {
			return nil, fmt.Errorf("tls_cert, tls_key: %v", err)
		}
	}
	if sec.Has("legacy") && l.Kind != "ssh" {
		return nil, errors.New("legacy: only for type = ssh")
	}
	if l.CreateUsers && !l.TrustUser {
		return nil, errors.New("create_users: only with trust_user = yes")
	}
	if l.MaxPerIP, err = sec.Int("max_per_ip", 4, 0, 1000); err != nil {
		return nil, err
	}
	switch l.Frontend = strings.ToLower(sec.String("frontend", "bbs")); l.Frontend {
	case "bbs":
		l.Frontend = ""
	case "compuserve":
		if l.Kind != "telnet" && l.Kind != "raw" {
			return nil, errors.New("frontend: compuserve is for telnet and raw listeners")
		}
		if sec.Has("tn3270") && l.TN3270 {
			return nil, errors.New("tn3270: not with frontend = compuserve")
		}
		if sec.Has("tn5250") && l.TN5250 {
			return nil, errors.New("tn5250: not with frontend = compuserve")
		}
		l.TN3270, l.TN5250 = false, false
	case "marvel":
		if l.Kind != "telnet" && l.Kind != "raw" {
			return nil, errors.New("frontend: marvel is for telnet and raw listeners")
		}
		if sec.Has("tn3270") && l.TN3270 {
			return nil, errors.New("tn3270: not with frontend = marvel")
		}
		if sec.Has("tn5250") && l.TN5250 {
			return nil, errors.New("tn5250: not with frontend = marvel")
		}
		l.TN3270, l.TN5250 = false, false
	default:
		return nil, fmt.Errorf("frontend: %q is not bbs, compuserve or marvel", l.Frontend)
	}
	l.Connect = sec.String("connect", map[bool]string{true: "9600", false: ""}[l.Kind == "telnet"])
	if sec.Has("connect") && l.Frontend != "compuserve" {
		return nil, errors.New("connect: only for frontend = compuserve")
	}
	mode := sec.String("socket_mode", "0660")
	m, err := strconv.ParseUint(mode, 8, 32)
	if err != nil || m > 0777 {
		return nil, fmt.Errorf("socket_mode: %q is not an octal mode", mode)
	}
	l.SocketMode = os.FileMode(m)
	l.SocketGroup = sec.String("socket_group", "")
	if (sec.Has("socket_mode") || l.SocketGroup != "") && !l.Unix() {
		return nil, errors.New("socket_mode, socket_group: only for a unix socket")
	}
	return l, nil
}

// warn notes what is dangerous in a listener.
func (c *Config) warn(l *Listener) {
	w := func(s string) { c.Warnings = append(c.Warnings, fmt.Sprintf("[listen %s] %s", l.Name, s)) }
	if l.TrustUser {
		switch {
		case l.Unix() && l.SocketMode&0007 != 0:
			w("trust_user with a socket anyone can connect to: anyone logs in as anyone")
		case !l.Unix() && !loopback(l.Address):
			w("trust_user on a port others can reach: anyone logs in as anyone; keep it to 127.0.0.1 or a unix socket")
		case !l.Unix():
			w("trust_user on a TCP port: every local user can log in as anyone; a unix socket's permissions are safer")
		}
	}
	if l.Kind == "ssh" && l.Legacy {
		w("legacy offers ciphers and a key exchange that are weak (CBC, 1024-bit DH): only for clients that need them")
	}
	if l.Kind == "rlogin" && !l.TrustUser && !l.Unix() && !loopback(l.Address) {
		w("rlogin sends the password in the clear")
	}
}

// loopback reports whether addr (host:port) is on localhost or a loopback
// address.
func loopback(addr string) bool {
	h, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// lineSpeedList is the line speeds there are, for an error.
func lineSpeedList() string {
	var out []string
	for _, bps := range bbs.LineSpeeds {
		out = append(out, strconv.Itoa(bps))
	}
	return strings.Join(out, ", ")
}
