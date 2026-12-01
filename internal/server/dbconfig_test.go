package server

import (
	"strings"
	"testing"
)

// TestDatabaseSection: [database]'s parts make the address, the
// password escaped; [general] database is used without [database], and
// is a warning with it.
func TestDatabaseSection(t *testing.T) {
	const listen = "[listen telnet]\ntype = telnet\naddress = :2300\n"
	c, err := Parse([]byte(listen + "[database]\ndriver = postgres\nhost = db.example.org\nport = 5433\n" +
		"username = bbs\npassword = s3cr^t\ndatabase = bbs\noptions = sslmode=disable\n"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "postgres://bbs:s3cr%5Et@db.example.org:5433/bbs?sslmode=disable"; c.Database != want {
		t.Errorf("database %q, not %q", c.Database, want)
	}
	if len(c.Warnings) != 0 {
		t.Errorf("warnings: %q", c.Warnings)
	}

	c, err = Parse([]byte("[general]\ndatabase = old.db\n" + listen + "[database]\ndriver = sqlite\ndatabase = new.db\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Database != "new.db" || !strings.Contains(strings.Join(c.Warnings, "\n"), "both set") {
		t.Errorf("database %q, warnings %q", c.Database, c.Warnings)
	}

	if c, err = Parse([]byte("[general]\ndatabase = old.db\n" + listen)); err != nil || c.Database != "old.db" {
		t.Errorf("old form: %v %+v", err, c)
	}

	if _, err = Parse([]byte(listen + "[database]\ndriver = postgres\n")); err == nil || !strings.Contains(err.Error(), "[database]") {
		t.Errorf("no database name: %v", err)
	}
}
