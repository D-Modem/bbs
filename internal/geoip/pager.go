package geoip

import (
	"errors"
	"io"
	"os"
	"sync"
)

// pageSize is the size of one page of the file in the cache.
const pageSize = 4 << 10

// maxPages is the largest number of pages that the cache keeps (4 MB).
const maxPages = 1024

// pager reads parts of a database. It reads them from a slice in memory
// (mem), or from an open file (f). When it reads from a file, it keeps
// the pages that it read most recently in a small cache. Thus the
// database does not have to be in memory, and the operating system
// does not have to keep its pages either.
type pager struct {
	mem  []byte   // the database in memory (nil: read from f)
	f    *os.File // the database file (nil: read from mem)
	size uint     // the size of the database

	mu    sync.Mutex
	pages map[uint][]byte // the cached pages, by their number
}

// memPager returns a pager that reads from b.
func memPager(b []byte) *pager {
	return &pager{mem: b, size: uint(len(b))}
}

// filePager returns a pager that reads from f, which has size bytes.
func filePager(f *os.File, size uint) *pager {
	return &pager{f: f, size: size, pages: map[uint][]byte{}}
}

// read returns n bytes at offset off. Do not change the bytes: they can
// be a part of a cached page. If the bytes are not all in the database,
// read returns errData.
func (p *pager) read(off, n uint) ([]byte, error) {
	if off > p.size || n > p.size-off {
		return nil, errData
	}
	if p.mem != nil {
		return p.mem[off : off+n], nil
	}
	if n == 0 {
		return []byte{}, nil
	}
	first, last := off/pageSize, (off+n-1)/pageSize
	if first == last {
		pg, err := p.page(first)
		if err != nil {
			return nil, err
		}
		o := off - first*pageSize
		if o+n > uint(len(pg)) {
			return nil, errData
		}
		return pg[o : o+n], nil
	}
	if n > 1<<20 {
		// A large value: read it directly, and do not fill the cache.
		return p.readNew(off, n)
	}
	buf := make([]byte, 0, n)
	for i := first; i <= last; i++ {
		pg, err := p.page(i)
		if err != nil {
			return nil, err
		}
		lo, hi := uint(0), uint(len(pg))
		if i == first {
			lo = off - first*pageSize
		}
		if i == last {
			hi = off + n - last*pageSize
		}
		if lo > hi || hi > uint(len(pg)) {
			return nil, errData
		}
		buf = append(buf, pg[lo:hi]...)
	}
	return buf, nil
}

// readNew returns a new copy of n bytes at offset off. It does not use
// the cache.
func (p *pager) readNew(off, n uint) ([]byte, error) {
	if off > p.size || n > p.size-off {
		return nil, errData
	}
	if p.mem != nil {
		return append([]byte(nil), p.mem[off:off+n]...), nil
	}
	buf := make([]byte, n)
	if err := readFull(p.f, buf, int64(off)); err != nil {
		return nil, err
	}
	return buf, nil
}

// page returns page i of the file: from the cache, or else from the
// file. When the cache is full, it removes a page that it chooses
// without order. A page is not changed after it is read, so a slice of
// a removed page stays correct.
func (p *pager) page(i uint) ([]byte, error) {
	p.mu.Lock()
	pg, ok := p.pages[i]
	p.mu.Unlock()
	if ok {
		return pg, nil
	}
	n := min(pageSize, p.size-i*pageSize)
	pg = make([]byte, n)
	if err := readFull(p.f, pg, int64(i*pageSize)); err != nil {
		return nil, err
	}
	p.mu.Lock()
	if len(p.pages) >= maxPages {
		for k := range p.pages {
			delete(p.pages, k)
			break
		}
	}
	p.pages[i] = pg
	p.mu.Unlock()
	return pg, nil
}

// errShort is the error when the file became shorter after it was
// opened (for example, a new file was written over it).
var errShort = errors.New("the file became shorter while it was in use")

// readFull fills buf from f at offset off. If the file ends first, it
// returns errShort.
func readFull(f *os.File, buf []byte, off int64) error {
	n, err := f.ReadAt(buf, off)
	if n == len(buf) {
		return nil
	}
	if err == nil || err == io.EOF {
		return errShort
	}
	return err
}
