package store

import (
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// hard is a password with every character a URL or a DSN gives a meaning.
const hard = `s3cr^t:@/?#&=%+ ;'"\()[]`

// TestConnAddress: [database]'s parts make the address Open takes, the
// password read back from it as it was typed.
func TestConnAddress(t *testing.T) {
	pg := Conn{Driver: "postgres", Host: "db.example.org", Port: "5433", User: "bbs", Password: hard,
		Database: "bbs", Options: "sslmode=disable search_path=bbs"}
	a, err := pg.Address()
	if err != nil {
		t.Fatal(err)
	}
	pc, err := pgx.ParseConfig(a)
	if err != nil {
		t.Fatalf("%s: %v", a, err)
	}
	if pc.Password != hard || pc.User != "bbs" || pc.Host != "db.example.org" || pc.Port != 5433 || pc.Database != "bbs" ||
		pc.RuntimeParams["search_path"] != "bbs" {
		t.Errorf("%s: %+v", a, pc)
	}
	if d := Describe(a); strings.Contains(d, "s3cr") {
		t.Errorf("Describe shows the password: %s", d)
	}

	sock := Conn{Driver: "postgresql", Socket: "/run/postgresql", User: "bbs", Password: "x^y", Database: "bbs"}
	a, err = sock.Address()
	if err != nil {
		t.Fatal(err)
	}
	if pc, err = pgx.ParseConfig(a); err != nil || pc.Host != "/run/postgresql" || pc.Password != "x^y" {
		t.Errorf("%s: %v %+v", a, err, pc)
	}

	for _, drv := range []string{"mysql", "mariadb"} {
		my := Conn{Driver: drv, Host: "db.example.org:3307", User: "bbs", Password: hard, Database: "bbs", Options: "tls=skip-verify"}
		a, err = my.Address()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(a, drv+":") {
			t.Errorf("%s: not %s:", a, drv)
		}
		mc, err := mysqlConfig(a)
		if err != nil || mc.Passwd != hard || mc.Addr != "db.example.org:3307" || mc.Net != "tcp" || mc.TLSConfig != "skip-verify" {
			t.Errorf("%s: %v %+v", a, err, mc)
		}
		if d := Describe(a); strings.Contains(d, "s3cr") {
			t.Errorf("Describe shows the password: %s", d)
		}
	}
	a, err = Conn{Driver: "mysql", Socket: "/run/mysqld/mysqld.sock", User: "bbs", Password: "p", Database: "bbs"}.Address()
	if mc, e := mysqlConfig(a); err != nil || e != nil || mc.Net != "unix" || mc.Addr != "/run/mysqld/mysqld.sock" {
		t.Errorf("%s: %v %v %+v", a, err, e, mc)
	}

	if a, err = (Conn{Driver: "sqlite", Database: "/var/lib/bbs/bbs.db"}).Address(); err != nil || a != "/var/lib/bbs/bbs.db" {
		t.Errorf("sqlite: %q %v", a, err)
	}

	for _, bad := range []Conn{
		{},
		{Driver: "oracle", Database: "x"},
		{Driver: "postgres"},
		{Driver: "postgres", Host: "h", Socket: "/s", Database: "x"},
		{Driver: "sqlite", Database: "x", Password: "p"},
		{Driver: "mysql", Host: "h:1", Port: "2", Database: "x"},
		{Driver: "mysql", Database: "x", Options: "novalue"},
	} {
		if a, err := bad.Address(); err == nil {
			t.Errorf("%+v: %s, not an error", bad, a)
		}
	}
}

// TestEscapeUserinfo: an old database = URL whose password is not
// escaped is read as the sysop meant it.
func TestEscapeUserinfo(t *testing.T) {
	u, err := url.Parse(escapeUserinfo("postgres://bbs:pa^ss/w#rd@db.example.org/bbs?sslmode=disable"))
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := u.User.Password(); p != "pa^ss/w#rd" || u.Host != "db.example.org" || u.Query().Get("sslmode") != "disable" {
		t.Errorf("%s: %q", u, p)
	}
	// escaped already: not changed
	if a := "postgres://bbs:pa%5Ess@db/bbs"; escapeUserinfo(a) != a {
		t.Errorf("%s changed: %s", a, escapeUserinfo(a))
	}
	cfg, err := mysqlConfig(escapeUserinfo("mysql://bbs:x^y@db:3306/bbs"))
	if err != nil || cfg.Passwd != "x^y" {
		t.Errorf("mysql: %v %+v", err, cfg)
	}
}
