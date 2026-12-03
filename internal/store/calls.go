package store

import (
	"database/sql"
	"errors"
	"time"
)

// Call is a login, for the last callers and the statistics.
type Call struct {
	ID       int64
	UserID   int64
	Name     string
	Location string
	Via      string
	Node     int
	At       time.Time
}

// keepCalls is how many calls are kept.
const keepCalls = 10000

// AddCall records a login, forgetting the oldest beyond keepCalls.
func (s *Store) AddCall(c *Call) error {
	id, err := s.db.insertID(`INSERT INTO calls (user_id, name, location, via, node, at) VALUES (?, ?, ?, ?, ?, ?)`,
		c.UserID, c.Name, c.Location, c.Via, c.Node, now())
	if err != nil {
		return err
	}
	if id%100 == 0 {
		_, err = s.db.Exec(`DELETE FROM calls WHERE id <= ?`, id-keepCalls)
	}
	return err
}

// LastCalls are the latest calls, newest first.
func (s *Store) LastCalls(limit int) ([]*Call, error) {
	rows, err := s.db.Query(`SELECT id, user_id, name, location, via, node, at FROM calls
		ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Call
	for rows.Next() {
		var c Call
		var at int64
		if err := rows.Scan(&c.ID, &c.UserID, &c.Name, &c.Location, &c.Via, &c.Node, &at); err != nil {
			return nil, err
		}
		c.At = unix(at)
		out = append(out, &c)
	}
	return out, rows.Err()
}

// CallStat is the end of a call of a user, for the user's call
// statistics: how it came (Via: telnet, ssh, tn3270, modem...), the
// connect rate and the modulation (a modem's; "" if not known), the bytes
// from the caller (In) and to the caller (Out), whether the bytes were
// counted, and when the call started and ended.
type CallStat struct {
	Via        string
	Rate       string
	Modulation string
	BytesIn    int64
	BytesOut   int64
	Counted    bool
	Start      time.Time
	End        time.Time
}

// CallTotal is the totals of a user's calls by one way in (Via): the
// calls, the connected seconds, the bytes each way, and the seconds whose
// bytes were not counted.
type CallTotal struct {
	Via       string
	Calls     int64
	Seconds   int64
	BytesIn   int64
	BytesOut  int64
	Uncounted int64
}

// keepCallLog is how many calls of each user the call log keeps.
const keepCallLog = 5

// AddCallStat adds a call to the totals of user by its Via and to the
// user's call log, which keeps the last keepCallLog calls.
func (s *Store) AddCallStat(user int64, c *CallStat) error {
	secs := int64(c.End.Sub(c.Start) / time.Second)
	if secs < 0 {
		secs = 0
	}
	uncounted := int64(0)
	if !c.Counted {
		uncounted = secs
	}
	if _, err := s.db.Exec(`INSERT INTO call_totals (user_id, via, calls, seconds, bytes_in, bytes_out, uncounted)
		VALUES (?, ?, 1, ?, ?, ?, ?)
		ON CONFLICT (user_id, via) DO UPDATE SET calls = call_totals.calls + 1,
			seconds = call_totals.seconds + excluded.seconds, bytes_in = call_totals.bytes_in + excluded.bytes_in,
			bytes_out = call_totals.bytes_out + excluded.bytes_out, uncounted = call_totals.uncounted + excluded.uncounted`,
		user, c.Via, secs, c.BytesIn, c.BytesOut, uncounted); err != nil {
		return err
	}
	if _, err := s.db.Exec(`INSERT INTO call_log (user_id, via, rate, modulation, bytes_in, bytes_out, counted, started, ended)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, user, c.Via, c.Rate, c.Modulation, c.BytesIn, c.BytesOut, c.Counted,
		c.Start.Unix(), c.End.Unix()); err != nil {
		return err
	}
	// the calls before the last keepCallLog go
	var oldest int64
	err := s.db.QueryRow(`SELECT id FROM call_log WHERE user_id = ? ORDER BY id DESC LIMIT 1 OFFSET ?`,
		user, keepCallLog).Scan(&oldest)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`DELETE FROM call_log WHERE user_id = ? AND id <= ?`, user, oldest)
	return err
}

// CallTotals are the totals of user's calls, by Via.
func (s *Store) CallTotals(user int64) ([]*CallTotal, error) {
	rows, err := s.db.Query(`SELECT via, calls, seconds, bytes_in, bytes_out, uncounted FROM call_totals
		WHERE user_id = ? ORDER BY via`, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*CallTotal
	for rows.Next() {
		var t CallTotal
		if err := rows.Scan(&t.Via, &t.Calls, &t.Seconds, &t.BytesIn, &t.BytesOut, &t.Uncounted); err != nil {
			return nil, err
		}
		out = append(out, &t)
	}
	return out, rows.Err()
}

// RecentCalls are the last calls of user (up to keepCallLog), newest
// first.
func (s *Store) RecentCalls(user int64) ([]*CallStat, error) {
	rows, err := s.db.Query(`SELECT via, rate, modulation, bytes_in, bytes_out, counted, started, ended FROM call_log
		WHERE user_id = ? ORDER BY id DESC LIMIT ?`, user, keepCallLog)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*CallStat
	for rows.Next() {
		var c CallStat
		var start, end int64
		if err := rows.Scan(&c.Via, &c.Rate, &c.Modulation, &c.BytesIn, &c.BytesOut, &c.Counted, &start, &end); err != nil {
			return nil, err
		}
		c.Start, c.End = unix(start), unix(end)
		out = append(out, &c)
	}
	return out, rows.Err()
}
