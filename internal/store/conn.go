package store

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"

	"github.com/go-sql-driver/mysql"
)

// Conn is a database given by its parts, as [database] gives them: the
// driver, the server (host and port, or a unix socket), the login, and
// the database's name (for SQLite, the file's path). Each part is as
// the sysop typed it: Address escapes what the address needs escaped.
type Conn struct {
	Driver   string // sqlite, postgres, mysql or mariadb
	Host     string // a name or address, with ":port" or not
	Port     string // the port, if Host has none
	Socket   string // a unix socket's path (PostgreSQL: its directory or path)
	User     string
	Password string
	Database string // the database's name; SQLite: the file's path
	Options  string // more of the driver's options: key=value, by spaces or &
}

// ConnKeys are [database]'s keys, in the order the sample has them.
var ConnKeys = []string{"driver", "host", "port", "socket", "username", "password", "database", "options"}

// Drivers are the names Conn's Driver takes, each to its engine.
var Drivers = map[string]string{
	"sqlite": "sqlite", "sqlite3": "sqlite",
	"postgres": "postgres", "postgresql": "postgres", "pgsql": "postgres",
	"mysql": "mysql", "mariadb": "mariadb",
}

// Address is the address Open takes for the connection: a path for
// SQLite, a postgres:// URL, or mysql: (mariadb:) and the DSN of
// go-sql-driver. The user, password, socket and options are escaped
// here, so any character in them is kept as it is.
func (c Conn) Address() (string, error) {
	drv, ok := Drivers[strings.ToLower(strings.TrimSpace(c.Driver))]
	if !ok {
		if c.Driver == "" {
			return "", errors.New("driver: not set (sqlite, postgres, mysql or mariadb)")
		}
		return "", fmt.Errorf("driver: %q (sqlite, postgres, mysql or mariadb)", c.Driver)
	}
	if c.Database == "" {
		if drv == "sqlite" {
			return "", errors.New("database: the SQLite file's path, for example /var/lib/bbs/bbs.db")
		}
		return "", errors.New("database: the name of the database on the server, for example bbs")
	}
	if drv == "sqlite" {
		if c.Host != "" || c.Port != "" || c.Socket != "" || c.User != "" || c.Password != "" {
			return "", errors.New("sqlite: a file has no host, port, socket, username or password (set database to its path)")
		}
		if IsFile(c.Database) {
			return c.Database, nil
		}
		return "sqlite:" + c.Database, nil
	}
	host, port := c.Host, c.Port
	socket := c.Socket
	if strings.HasPrefix(host, "/") { // a socket given as the host
		if socket != "" {
			return "", errors.New("host and socket: set one of them")
		}
		socket, host = host, ""
	}
	if host != "" && socket != "" {
		return "", errors.New("host and socket: set one of them")
	}
	if h, p, err := net.SplitHostPort(host); err == nil {
		if port != "" && port != p {
			return "", fmt.Errorf("host %s and port %s: two ports", c.Host, port)
		}
		host, port = h, p
	}
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	opts, err := parseOptions(c.Options)
	if err != nil {
		return "", err
	}
	if drv == "postgres" {
		return c.postgres(host, port, socket, opts), nil
	}
	return c.mysql(drv, host, port, socket, opts)
}

// postgres is a postgres:// URL with every part escaped; a socket goes
// in its host option, as pgx reads it.
func (c Conn) postgres(host, port, socket string, opts [][2]string) string {
	u := url.URL{Scheme: "postgres", Path: "/" + c.Database}
	switch {
	case c.Password != "":
		u.User = url.UserPassword(c.User, c.Password)
	case c.User != "":
		u.User = url.User(c.User)
	}
	q := url.Values{}
	if socket != "" {
		q.Set("host", socket)
		if port != "" {
			q.Set("port", port)
		}
	} else {
		if host == "" {
			host = "localhost"
		}
		u.Host = host
		if strings.Contains(host, ":") {
			u.Host = "[" + host + "]"
		}
		if port != "" {
			u.Host = net.JoinHostPort(host, port)
		}
	}
	for _, o := range opts {
		q.Add(o[0], o[1])
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// mysql is mysql: (or mariadb:) and go-sql-driver's DSN: tcp(host:port)
// or unix(socket).
func (c Conn) mysql(drv, host, port, socket string, opts [][2]string) (string, error) {
	if strings.Contains(c.User, ":") {
		return "", errors.New("username: MySQL's may not have a colon")
	}
	cfg := mysql.NewConfig()
	cfg.User, cfg.Passwd, cfg.DBName = c.User, c.Password, c.Database
	if socket != "" {
		cfg.Net, cfg.Addr = "unix", socket
	} else {
		if host == "" {
			host = "localhost"
		}
		if port == "" {
			port = "3306"
		}
		cfg.Net, cfg.Addr = "tcp", net.JoinHostPort(host, port)
	}
	for _, o := range opts {
		if cfg.Params == nil {
			cfg.Params = map[string]string{}
		}
		cfg.Params[o[0]] = o[1]
	}
	// the options go-sql-driver knows by name (tls, timeout...) are read
	// back as such by ParseDSN
	dsn := cfg.FormatDSN()
	if _, err := mysql.ParseDSN(dsn); err != nil {
		return "", fmt.Errorf("options: %w", err)
	}
	return drv + ":" + dsn, nil
}

// parseOptions reads key=value pairs, by spaces or &.
func parseOptions(s string) ([][2]string, error) {
	var out [][2]string
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '\t' || r == '&' }) {
		k, v, ok := strings.Cut(f, "=")
		if !ok || k == "" {
			return nil, fmt.Errorf("options: %q is not key=value", f)
		}
		out = append(out, [2]string{k, v})
	}
	return out, nil
}

// escapeUserinfo mends an address of the old form (database =
// scheme://user:password@host/...) whose user or password has
// characters a URL must escape (^ % # / ? and others): they are escaped
// here, so the sysop does not have to. An address that parses as it is,
// or that has no user, is not changed. The user and password end at the
// last @.
func escapeUserinfo(addr string) string {
	scheme, rest, ok := strings.Cut(addr, "://")
	if !ok {
		return addr
	}
	if _, err := url.Parse(addr); err == nil {
		return addr
	}
	at := strings.LastIndex(rest, "@")
	if at < 0 {
		return addr
	}
	userinfo, tail := rest[:at], rest[at+1:]
	user, pass, hasPass := strings.Cut(userinfo, ":")
	user, pass = unescapeLoose(user), unescapeLoose(pass)
	ui := url.User(user)
	if hasPass {
		ui = url.UserPassword(user, pass)
	}
	return scheme + "://" + ui.String() + "@" + tail
}

// unescapeLoose undoes %XX escapes where they are whole, and keeps a %
// that starts none as a %.
func unescapeLoose(s string) string {
	if v, err := url.PathUnescape(s); err == nil {
		return v
	}
	return s
}
