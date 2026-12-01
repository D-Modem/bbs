package geoip

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"math/rand"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// testCSV returns a DB-IP country CSV with n ranges of IPv4 and n of
// IPv6. The families alternate in blocks, there are gaps, and some
// ranges have an unknown country (ZZ). A header line is first.
func testCSV(n int) string {
	var b strings.Builder
	b.WriteString("start,end,country\n")
	codes := []string{"AU", "NZ", "ZZ", "DE", "JP", "FR", "US"}
	for i := 0; i < n; i++ {
		// IPv4: 10.x.y.0/24 ranges, every third one left out (a gap)
		if i%3 != 2 {
			fmt.Fprintf(&b, "10.%d.%d.0,10.%d.%d.255,%s\n", i>>8, i&255, i>>8, i&255, codes[i%len(codes)])
		}
		if i%100 == 99 {
			for j := i - 99; j <= i; j++ {
				fmt.Fprintf(&b, "2001:db8:%x::,2001:db8:%x:ffff:ffff:ffff:ffff:ffff,%s\n", j, j, codes[(j+1)%len(codes)])
			}
		}
	}
	return b.String()
}

// TestCSVOnDisk: a CSV in order stays on the disk (an index of it is in
// memory), and each lookup gives the same place as the CSV read into
// memory, for addresses in ranges, in gaps, and out of all ranges.
func TestCSVOnDisk(t *testing.T) {
	text := testCSV(1000)
	p := writeTemp(t, "big.csv", []byte(text))
	disk, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer disk.Close()
	if disk.disk == nil {
		t.Fatal("not indexed")
	}
	if n := len(disk.disk.v4.first); n < 1000*2/3/chunkLines {
		t.Errorf("%d IPv4 chunks", n)
	}
	mem, err := readCSV(strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 20000; i++ {
		var ip net.IP
		if i%2 == 0 {
			ip = net.IPv4(10, byte(rng.Intn(5)), byte(rng.Intn(256)), byte(rng.Intn(256)))
		} else {
			ip = net.ParseIP(fmt.Sprintf("2001:db8:%x::%x", rng.Intn(1100), rng.Intn(65536)))
		}
		got, _ := disk.Lookup(ip)
		want, _ := (&Reader{csv: mem}).Lookup(ip)
		if got != want {
			t.Fatalf("%s: %+v, want %+v", ip, got, want)
		}
	}
	for _, a := range []string{"9.255.255.255", "11.0.0.0", "0.0.0.0", "::1", "ffff::1"} {
		if l, ok := disk.Lookup(net.ParseIP(a)); ok {
			t.Errorf("%s: %+v", a, l)
		}
	}
	disk.Close()
	if _, ok := disk.Lookup(net.ParseIP("10.0.0.1")); ok {
		t.Error("a closed reader found a place")
	}
}

// TestCSVUnsorted: a CSV with ranges out of order, or that overlap, is
// read into memory, and lookups in it are correct.
func TestCSVUnsorted(t *testing.T) {
	for name, text := range map[string]string{
		"order":   "1.0.0.0,1.0.0.255,AU\n203.0.113.0,203.0.113.255,NZ\n8.8.8.0,8.8.8.255,US\n",
		"overlap": "1.0.0.0,1.0.0.255,AU\n1.0.0.128,203.0.112.255,ZZ\n203.0.113.0,203.0.113.255,NZ\n8.8.8.0,8.8.8.255,US\n",
	} {
		r, err := Open(writeTemp(t, name+".csv", []byte(text)))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if r.csv == nil || r.f != nil {
			t.Errorf("%s: not read into memory", name)
		}
		for a, want := range map[string]string{"1.0.0.1": "AU", "203.0.113.9": "NZ"} {
			if code, _, _ := r.Country(net.ParseIP(a)); code != want {
				t.Errorf("%s: %s: %q", name, a, code)
			}
		}
	}
}

// TestFileChanged: a database file that another file is written over
// (shorter, or not a database) while it is open gives no panic. Its
// lookups find nothing, or a place.
func TestFileChanged(t *testing.T) {
	city, err := os.ReadFile(filepath.Join("testdata", "test-city.mmdb"))
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"x.mmdb": city, "x.csv": []byte(testCSV(300))} {
		for _, cut := range []int{0, 10, len(data) / 3, len(data) / 2, len(data) - 10} {
			p := writeTemp(t, name, data)
			r, err := Open(p)
			if err != nil {
				t.Fatal(err)
			}
			if r.f == nil {
				t.Fatalf("%s: not read from the disk", name)
			}
			if err := os.WriteFile(p, data[:cut], 0o644); err != nil {
				t.Fatal(err)
			}
			for _, c := range cases {
				r.Lookup(net.ParseIP(c.ip))
			}
			for i := 0; i < 300; i++ {
				r.Lookup(net.IPv4(10, byte(i>>8), byte(i), 1))
			}
			r.Close()
		}
	}
}

// TestMMDBGzipped: a gzipped MaxMind DB is read into memory, and gives
// the same places as the plain file.
func TestMMDBGzipped(t *testing.T) {
	city, err := os.ReadFile(filepath.Join("testdata", "test-city.mmdb"))
	if err != nil {
		t.Fatal(err)
	}
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	zw.Write(city)
	zw.Close()
	r, err := Open(writeTemp(t, "city.mmdb.gz", gz.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if r.f != nil || r.mmdb.p.mem == nil {
		t.Error("not in memory")
	}
	l, ok := r.Lookup(net.ParseIP("81.2.69.160"))
	if want := (Location{"GB", "United Kingdom", "England", "London"}); !ok || l != want {
		t.Errorf("%+v %v", l, ok)
	}
}

// TestPager: reads across pages, and at the end of the file, give the
// bytes of the file; reads past its end give errData.
func TestPager(t *testing.T) {
	data := make([]byte, 3*pageSize+100)
	rand.New(rand.NewSource(2)).Read(data)
	p := writeTemp(t, "pages", data)
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	pg := filePager(f, uint(len(data)))
	for _, c := range [][2]uint{{0, 1}, {pageSize - 3, 10}, {10, 2*pageSize + 50}, {uint(len(data)) - 5, 5}, {5, 0}} {
		b, err := pg.read(c[0], c[1])
		if err != nil || !bytes.Equal(b, data[c[0]:c[0]+c[1]]) {
			t.Errorf("%v: %v", c, err)
		}
	}
	if _, err := pg.read(uint(len(data))-5, 6); err != errData {
		t.Errorf("past the end: %v", err)
	}
}
