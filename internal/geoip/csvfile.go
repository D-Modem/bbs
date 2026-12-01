package geoip

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"errors"
	"io"
	"net"
	"os"
	"sort"
)

// chunkLines is the number of ranges in one chunk of an indexed CSV.
// The index keeps the start of each chunk. A lookup reads one chunk
// from the file.
const chunkLines = 64

// csvFile is a CSV of ranges that stays on the disk. It keeps only an
// index in memory: where each chunk of chunkLines ranges starts, and
// its first address. For DB-IP's city list (7.8 million ranges, 690
// MB), the index is some 6 MB.
type csvFile struct {
	f  *os.File
	v4 csvIndex // the ranges of IPv4 addresses
	v6 csvIndex // the ranges of IPv6 addresses
}

// csvIndex is the index of the ranges of one address family.
type csvIndex struct {
	first [][2]uint64 // the first address of each chunk
	from  []int64     // where each chunk starts in the file
	to    []int64     // where each chunk ends in the file

	n    int       // the ranges in the last chunk
	end  [2]uint64 // the last address of the last range
	open bool      // the last chunk can take more ranges
}

// errUnsorted is the error when a CSV's ranges are not in order of
// their addresses, or overlap. Such a CSV is read into memory.
var errUnsorted = errors.New("the ranges are not in order")

// indexCSV reads the CSV in f one time, and makes its index. The ranges
// of each address family must be in order of their addresses, and must
// not overlap; if not, it returns errUnsorted.
func indexCSV(f *os.File) (*csvFile, error) {
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	r := csv.NewReader(bufio.NewReaderSize(io.NewSectionReader(f, 0, fi.Size()), 256<<10))
	r.FieldsPerRecord, r.LazyQuotes, r.ReuseRecord = -1, true, true
	db := &csvFile{f: f}
	places := false
	for {
		at := r.InputOffset()
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			var pe *csv.ParseError
			if errors.As(err, &pe) {
				continue
			}
			return nil, err
		}
		start, end, l, ok := parseLine(rec)
		if !ok {
			continue
		}
		places = places || l.valid()
		this, other := &db.v6, &db.v4
		if _, _, ok := four(start, end); ok {
			this, other = &db.v4, &db.v6
		}
		s, e := split(start), split(end)
		if less6(e, s) || len(this.first) > 0 && !less6(this.end, s) {
			return nil, errUnsorted
		}
		if !this.open || this.n == chunkLines {
			this.first = append(this.first, s)
			this.from = append(this.from, at)
			this.to = append(this.to, 0)
			this.n, this.open = 0, true
		}
		this.n++
		this.end = e
		this.to[len(this.to)-1] = r.InputOffset()
		// A line of the other family ends its chunk, so that its chunks
		// do not hold the lines of this family.
		other.open = false
	}
	if !places {
		return nil, errors.New("not a MaxMind DB, nor a CSV of ranges (start,end,country)")
	}
	return db, nil
}

// lookup is ip's place: the place of the range that holds it (IPv4 in
// IPv6 looked up as IPv4); Location{} if no range holds it.
func (db *csvFile) lookup(ip net.IP) Location {
	ip = embedded(ip)
	var a [16]byte
	copy(a[:], ip.To16())
	ix := &db.v6
	if ip.To4() != nil {
		ix = &db.v4
	}
	want := split(a)
	i := sort.Search(len(ix.first), func(i int) bool { return less6(want, ix.first[i]) })
	if i == 0 {
		return Location{}
	}
	from, to := ix.from[i-1], ix.to[i-1]
	if to <= from || to-from > 64<<20 {
		return Location{}
	}
	buf := make([]byte, to-from)
	if err := readFull(db.f, buf, from); err != nil {
		return Location{}
	}
	r := csv.NewReader(bytes.NewReader(buf))
	r.FieldsPerRecord, r.LazyQuotes, r.ReuseRecord = -1, true, true
	for {
		rec, err := r.Read()
		if err == io.EOF {
			return Location{}
		}
		if err != nil {
			continue
		}
		start, end, l, ok := parseLine(rec)
		if !ok {
			continue
		}
		s, e := split(start), split(end)
		if less6(want, s) {
			return Location{} // in a gap: the ranges are in order
		}
		if !less6(e, want) {
			if !l.valid() {
				return Location{}
			}
			return l
		}
	}
}
