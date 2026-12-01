// Package geoip finds the country of an address, and with a city
// database its region and city, from a database the sysop has: a MaxMind
// DB file (.mmdb: MaxMind's GeoLite2 and GeoIP2 Country and City, DB-IP's
// IP to Country Lite and IP to City Lite, IPinfo's and others in its
// format), or a CSV of ranges (DB-IP's "start,end,CC" and its city
// lite's "start,end,continent,CC,region,city,lat,lon"; IP2Location
// LITE's "from","to","CC","Country"[,"Region","City",...], by addresses
// or by their numbers), plain or gzipped.  It reads them itself: nothing
// is fetched, nothing else is needed.
package geoip

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"net"
	"os"
	"strings"
)

// Reader is a country database.
type Reader struct {
	mmdb *mmdb
	csv  *csvDB
	disk *csvFile
	f    *os.File // the open file that lookups read (nil: all is in memory)
}

// Location is where an address is, as far as the database says.
type Location struct {
	Code   string // ISO 3166-1 (upper case)
	Name   string // the country's name in English
	Region string // the state, province or the like ("": not said)
	City   string // ("": not said)
}

// maxFile is the largest gzipped MaxMind DB that Open reads into memory
// (a City database is some 130 MB). A plain (not gzipped) file has no
// limit, because Open does not read it into memory.
const maxFile = 512 << 20

// Open opens a database file: a MaxMind DB, or a CSV of ranges.
//
// A plain file stays on the disk. Open keeps the file open, and each
// lookup reads only the parts of the file that it needs. For a CSV,
// Open reads the file one time and keeps a small index of it in memory.
// A CSV that is not in order of addresses is read into memory, as is a
// gzipped file (a gzipped file cannot be read at a given position).
func Open(path string) (*Reader, error) {
	f, err := openShared(path)
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			f.Close()
		}
	}()
	b := bufio.NewReaderSize(f, 64<<10)
	gzipped := false
	if magic, _ := b.Peek(2); bytes.Equal(magic, []byte{0x1f, 0x8b}) {
		gzipped = true
		zr, err := gzip.NewReader(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		defer zr.Close()
		b = bufio.NewReaderSize(zr, 64<<10)
	}
	head, _ := b.Peek(512)
	if len(head) == 0 {
		return nil, fmt.Errorf("%s: empty", path)
	}
	if text(head) {
		if !gzipped {
			db, err := indexCSV(f)
			if err == nil {
				keep = true
				return &Reader{disk: db, f: f}, nil
			}
			if err != errUnsorted {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
			// Not in order: read it into memory, from the start.
			b = bufio.NewReaderSize(io.NewSectionReader(f, 0, 1<<62), 64<<10)
		}
		db, err := readCSV(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		return &Reader{csv: db}, nil
	}
	var p *pager
	if gzipped {
		data, err := io.ReadAll(io.LimitReader(b, maxFile+1))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if len(data) > maxFile {
			return nil, fmt.Errorf("%s: bigger than %d MB", path, maxFile>>20)
		}
		p = memPager(data)
	} else {
		fi, err := f.Stat()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if uint64(fi.Size()) > uint64(^uint(0)>>1) {
			return nil, fmt.Errorf("%s: too big", path)
		}
		p = filePager(f, uint(fi.Size()))
	}
	m, err := openMMDB(p)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	r := &Reader{mmdb: m}
	if !gzipped {
		keep = true
		r.f = f
	}
	return r, nil
}

// Close closes the database file, if the reader keeps one open. After
// Close, lookups find nothing.
func (r *Reader) Close() error {
	if r == nil || r.f == nil {
		return nil
	}
	return r.f.Close()
}

// text says whether the start of a file is text (a CSV), not a MaxMind
// DB's binary search tree.
func text(b []byte) bool {
	for _, c := range b {
		if c < 0x20 && c != '\t' && c != '\r' && c != '\n' || c == 0x7f {
			return false
		}
	}
	return true
}

// Country is an address's country: its ISO 3166 code (upper case) and
// name in English; ok false if the database does not say.
func (r *Reader) Country(ip net.IP) (code, name string, ok bool) {
	l, ok := r.Lookup(ip)
	return l.Code, l.Name, ok
}

// Lookup is where an address is: its country, and the region and city
// where the database has them (a City database); ok false if it does not
// say the country.
func (r *Reader) Lookup(ip net.IP) (Location, bool) {
	var l Location
	if r == nil || ip == nil {
		return l, false
	}
	if r.mmdb != nil {
		v, err := r.mmdb.lookup(ip)
		if err != nil || v == nil {
			return l, false
		}
		l = locationOf(v)
	} else if r.disk != nil {
		l = r.disk.lookup(ip)
	} else {
		l = r.csv.lookup(ip)
	}
	l.Code = strings.ToUpper(l.Code)
	if c := l.Code; unknown[c] || len(c) != 2 || c[0] < 'A' || c[0] > 'Z' || c[1] < 'A' || c[1] > 'Z' {
		return Location{}, false
	}
	if l.Name == "" {
		l.Name = Names[l.Code]
	}
	if l.Name == "" {
		l.Name = l.Code
	}
	return l, true
}

// unknown are the codes that say no country: ZZ (DB-IP's reserved and
// unknown ranges), XX, and --.
var unknown = map[string]bool{"ZZ": true, "XX": true, "--": true}

// locationOf is a record's place: its country (or, without one, its
// registered country), and its first subdivision and city if it has them
// (GeoIP2's and its likes' shape).
func locationOf(v any) Location {
	rec, _ := v.(map[string]any)
	var l Location
	for _, key := range []string{"country", "registered_country"} {
		c, _ := rec[key].(map[string]any)
		if code, _ := c["iso_code"].(string); code != "" {
			l.Code, l.Name = code, english(c)
			break
		}
	}
	if l.Code == "" {
		// flat ones: {"country_code": "NZ", "country_name": "...",
		// "region": "...", "city": "..."} (IPinfo's)
		for _, key := range []string{"country_code", "country", "iso_code"} {
			if code, _ := rec[key].(string); code != "" {
				l.Code = code
				l.Name, _ = rec["country_name"].(string)
				l.Region, _ = rec["region"].(string)
				l.City, _ = rec["city"].(string)
				return l
			}
		}
		return Location{}
	}
	if subs, _ := rec["subdivisions"].([]any); len(subs) > 0 {
		s, _ := subs[0].(map[string]any)
		l.Region = english(s)
	}
	c, _ := rec["city"].(map[string]any)
	l.City = english(c)
	return l
}

// english is a GeoIP2 record's English name.
func english(rec map[string]any) string {
	names, _ := rec["names"].(map[string]any)
	n, _ := names["en"].(string)
	return n
}

// Flag is a country's flag as an emoji: its code's two regional
// indicator symbols ("" for no code).
func Flag(code string) string {
	if len(code) != 2 {
		return ""
	}
	code = strings.ToUpper(code)
	return string([]rune{0x1F1E6 + rune(code[0]-'A'), 0x1F1E6 + rune(code[1]-'A')})
}

// ---- MaxMind DB ----

var metaMarker = []byte("\xab\xcd\xefMaxMind.com")

type mmdb struct {
	p          *pager // the file: the search tree is at its start
	data       decoder
	nodeCount  uint
	recordSize uint
	ipVersion  uint
	ipv4Start  uint // the node the IPv4 addresses begin at, in an IPv6 tree
}

// metaSearch is how far from the end of a MaxMind DB its metadata can
// start.
const metaSearch = 128 << 10

// openMMDB opens the MaxMind DB that p reads. It reads the metadata
// after the last marker, in the end of the file. The metadata gives the
// size of the search tree and of its records, which openMMDB checks
// against the size of the file. In an IPv6 tree, it also finds the node
// where IPv4 starts.
func openMMDB(p *pager) (*mmdb, error) {
	tailAt := p.size - min(p.size, metaSearch)
	tail, err := p.readNew(tailAt, p.size-tailAt)
	if err != nil {
		return nil, err
	}
	i := bytes.LastIndex(tail, metaMarker)
	if i < 0 {
		return nil, errors.New("not a MaxMind DB, nor a CSV of ranges (start,end,country)")
	}
	at := tailAt + uint(i)
	meta := tail[i+len(metaMarker):]
	d := decoder{p: memPager(meta), size: uint(len(meta))}
	mv, _, err := d.decode(0, 0)
	if err != nil {
		return nil, fmt.Errorf("its metadata: %w", err)
	}
	mm, ok := mv.(map[string]any)
	if !ok {
		return nil, errors.New("its metadata is not a map")
	}
	num := func(k string) uint {
		v, _ := mm[k].(uint64)
		return uint(v)
	}
	m := &mmdb{p: p, nodeCount: num("node_count"), recordSize: num("record_size"), ipVersion: num("ip_version")}
	if m.recordSize != 24 && m.recordSize != 28 && m.recordSize != 32 {
		return nil, fmt.Errorf("a record size of %d", m.recordSize)
	}
	if m.ipVersion != 4 && m.ipVersion != 6 {
		return nil, fmt.Errorf("IP version %d", m.ipVersion)
	}
	if m.nodeCount == 0 || m.nodeCount > at {
		return nil, errors.New("its search tree is bigger than it is")
	}
	treeSize := m.nodeCount * m.recordSize / 4
	if treeSize+16 > at {
		return nil, errors.New("its search tree is bigger than it is")
	}
	m.data = decoder{p: p, base: treeSize + 16, size: at - treeSize - 16}
	if m.ipVersion == 6 {
		// IPv4 is ::a.b.c.d: 96 zero bits in
		node := uint(0)
		for i := 0; i < 96 && node < m.nodeCount; i++ {
			if node, err = m.record(node, 0); err != nil {
				return nil, err
			}
		}
		m.ipv4Start = node
	}
	return m, nil
}

// record returns the left (bit 0) or right (bit 1) record of a node.
func (m *mmdb) record(node, bit uint) (uint, error) {
	n := m.recordSize / 4 // the bytes in a node
	b, err := m.p.read(node*n, n)
	if err != nil {
		return 0, err
	}
	switch m.recordSize {
	case 24:
		b = b[bit*3:]
		return uint(b[0])<<16 | uint(b[1])<<8 | uint(b[2]), nil
	case 28:
		if bit == 0 {
			return uint(b[3]&0xf0)<<20 | uint(b[0])<<16 | uint(b[1])<<8 | uint(b[2]), nil
		}
		return uint(b[3]&0x0f)<<24 | uint(b[4])<<16 | uint(b[5])<<8 | uint(b[6]), nil
	default:
		return uint(binary.BigEndian.Uint32(b[bit*4:])), nil
	}
}

// lookup is ip's record, decoded; nil and no error if the database has
// none for it (or it is IPv6 in an IPv4 database), an error if the tree
// or data is broken.
func (m *mmdb) lookup(ip net.IP) (any, error) {
	var bits []byte
	node := uint(0)
	if v4 := ip.To4(); v4 != nil {
		bits = v4
		if m.ipVersion == 6 {
			node = m.ipv4Start
		}
	} else if m.ipVersion == 4 {
		return nil, nil // an IPv4 database: no IPv6 in it
	} else {
		bits = ip.To16()
	}
	var err error
	for i := 0; i < len(bits)*8 && node < m.nodeCount; i++ {
		if node, err = m.record(node, uint(bits[i/8]>>(7-i%8)&1)); err != nil {
			return nil, err
		}
	}
	switch {
	case node == m.nodeCount:
		return nil, nil // not there
	case node < m.nodeCount:
		return nil, errors.New("the search tree ends in a node")
	}
	off := node - m.nodeCount - 16
	if off >= m.data.size {
		return nil, errors.New("a record past the data")
	}
	v, _, err := m.data.decode(off, 0)
	return v, err
}

// decoder reads the values of a MaxMind DB section (the data, or the
// metadata). The section is size bytes at offset base of p. Offsets
// that decode takes are from the start of the section.
type decoder struct {
	p    *pager
	base uint
	size uint
}

var errData = errors.New("the data is broken")

const maxDepth = 32

// at returns n bytes at offset off of the section, or errData if they
// are not all in it.
func (d decoder) at(off, n uint) ([]byte, error) {
	if off > d.size || n > d.size-off {
		return nil, errData
	}
	return d.p.read(d.base+off, n)
}

// decode reads the value at off: it, and where the next begins.
func (d decoder) decode(off uint, depth int) (any, uint, error) {
	if depth > maxDepth {
		return nil, 0, errData
	}
	b, err := d.at(off, 1)
	if err != nil {
		return nil, 0, err
	}
	ctrl := b[0]
	off++
	typ := uint(ctrl >> 5)
	if typ == 1 { // a pointer
		ss, vvv := uint(ctrl>>3&3), uint(ctrl&7)
		n := ss + 1
		b, err := d.at(off, n)
		if err != nil {
			return nil, 0, err
		}
		var p uint
		switch ss {
		case 0:
			p = vvv<<8 | uint(b[0])
		case 1:
			p = (vvv<<16 | uint(b[0])<<8 | uint(b[1])) + 2048
		case 2:
			p = (vvv<<24 | uint(b[0])<<16 | uint(b[1])<<8 | uint(b[2])) + 526336
		default:
			p = uint(binary.BigEndian.Uint32(b))
		}
		v, _, err := d.decode(p, depth+1)
		return v, off + n, err
	}
	if typ == 0 { // extended
		b, err := d.at(off, 1)
		if err != nil {
			return nil, 0, err
		}
		typ = 7 + uint(b[0])
		off++
	}
	size := uint(ctrl & 0x1f)
	if size >= 29 {
		n := size - 28
		b, err := d.at(off, n)
		if err != nil {
			return nil, 0, err
		}
		switch size {
		case 29:
			size = 29 + uint(b[0])
		case 30:
			size = 285 + (uint(b[0])<<8 | uint(b[1]))
		default:
			size = 65821 + (uint(b[0])<<16 | uint(b[1])<<8 | uint(b[2]))
		}
		off += n
	}
	bytesOf := func() ([]byte, error) { return d.at(off, size) }
	switch typ {
	case 2, 4: // a string, bytes
		b, err := bytesOf()
		if err != nil {
			return nil, 0, err
		}
		if typ == 2 {
			return string(b), off + size, nil
		}
		return append([]byte(nil), b...), off + size, nil
	case 3, 15: // a double, a float
		if (typ == 3 && size != 8) || (typ == 15 && size != 4) {
			return nil, 0, errData
		}
		b, err := bytesOf()
		if err != nil {
			return nil, 0, err
		}
		if typ == 3 {
			return math.Float64frombits(binary.BigEndian.Uint64(b)), off + size, nil
		}
		return float64(math.Float32frombits(binary.BigEndian.Uint32(b))), off + size, nil
	case 5, 6, 8, 9, 10: // unsigned (and signed 32) integers
		if size > 16 {
			return nil, 0, errData
		}
		b, err := bytesOf()
		if err != nil {
			return nil, 0, err
		}
		var v uint64
		for _, c := range b {
			v = v<<8 | uint64(c)
		}
		return v, off + size, nil
	case 7: // a map
		m := make(map[string]any, min(size, 64))
		for i := uint(0); i < size; i++ {
			k, next, err := d.decode(off, depth+1)
			if err != nil {
				return nil, 0, err
			}
			ks, ok := k.(string)
			if !ok {
				return nil, 0, errData
			}
			v, next2, err := d.decode(next, depth+1)
			if err != nil {
				return nil, 0, err
			}
			m[ks] = v
			off = next2
		}
		return m, off, nil
	case 11: // an array
		a := make([]any, 0, min(size, 64))
		for i := uint(0); i < size; i++ {
			v, next, err := d.decode(off, depth+1)
			if err != nil {
				return nil, 0, err
			}
			a = append(a, v)
			off = next
		}
		return a, off, nil
	case 14: // a boolean, in its size
		return size != 0, off, nil
	}
	return nil, 0, fmt.Errorf("a value of type %d", typ)
}

// embedded is the IPv4 address an IPv6 one carries, where it is one that
// does (6to4, 2002::/16; Teredo, 2001::/32, the client's inverted), as a
// MaxMind DB's tree has them; else the address as it is.
func embedded(ip net.IP) net.IP {
	if ip.To4() != nil {
		return ip
	}
	b := ip.To16()
	switch {
	case b[0] == 0x20 && b[1] == 0x02:
		return net.IPv4(b[2], b[3], b[4], b[5])
	case b[0] == 0x20 && b[1] == 0x01 && b[2] == 0 && b[3] == 0:
		return net.IPv4(^b[12], ^b[13], ^b[14], ^b[15])
	}
	return ip
}

// ---- CSV ----

// address is an address, or an address's number (IPv4 under 2^32, else
// IPv6), as 16 bytes.
func address(s string) ([16]byte, bool) {
	var a [16]byte
	if ip := net.ParseIP(s); ip != nil {
		copy(a[:], ip.To16())
		return a, true
	}
	n, ok := new(big.Int).SetString(s, 10)
	if !ok || n.Sign() < 0 || n.BitLen() > 128 {
		return a, false
	}
	if n.BitLen() <= 32 && !strings.HasPrefix(s, "00") {
		ip := net.IPv4(byte(n.Uint64()>>24), byte(n.Uint64()>>16), byte(n.Uint64()>>8), byte(n.Uint64()))
		copy(a[:], ip.To16())
		return a, true
	}
	n.FillBytes(a[:])
	return a, true
}
