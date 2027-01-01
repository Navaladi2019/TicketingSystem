# `main.go`

Run with Go 1.27.5 in an empty module.

````go
// Functional check of ADR-033 D9: walk the ZIP directory before archive/zip may open it.
// Throwaway code, not the implementation.
package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
)

const (
	MiB        = 1 << 20
	maxEntries = 1000
	maxDir     = 1 * MiB
)

var le = binary.LittleEndian

// end finds the end record the way archive/zip does: the last signature whose comment fits.
func end(z []byte) int {
	for i := len(z) - 22; i >= 0 && i >= len(z)-22-65535; i-- {
		if le.Uint32(z[i:]) == 0x06054b50 && i+22+int(le.Uint16(z[i+20:])) <= len(z) {
			return i
		}
	}
	return -1
}

// walk allocates nothing per entry.
func walk(z []byte, dirCap uint64) (n int, err error) {
	e := end(z)
	if e < 0 {
		return 0, errors.New("no end record")
	}
	stop, size, off := uint64(e), uint64(le.Uint32(z[e+12:])), uint64(le.Uint32(z[e+16:]))
	if le.Uint16(z[e+10:]) == 0xffff || size == 0xffffffff || off == 0xffffffff {
		if e >= 20 && le.Uint32(z[e-20:]) == 0x07064b50 {
			p := le.Uint64(z[e-20+8:])
			if p > uint64(len(z))-56 || le.Uint32(z[p:]) != 0x06064b50 {
				return 0, errors.New("bad Zip64 record")
			}
			stop, size, off = p, le.Uint64(z[p+40:]), le.Uint64(z[p+48:])
		}
	}
	if off > stop || stop-off != size {
		return 0, errors.New("directory does not end at the end record")
	}
	if size > dirCap {
		return 0, errors.New("directory too large")
	}
	for p := off; p != stop; n++ {
		if n == maxEntries {
			return n + 1, errors.New("1,001st header")
		}
		if stop-p < 46 || le.Uint32(z[p:]) != 0x02014b50 {
			return n, errors.New("headers do not end at the end record")
		}
		p += 46 + uint64(le.Uint16(z[p+28:])) + uint64(le.Uint16(z[p+30:])) + uint64(le.Uint16(z[p+32:]))
		if p > stop {
			return n, errors.New("headers do not end at the end record")
		}
	}
	return n, nil
}

func alloc(f func()) float64 {
	debug.SetGCPercent(-1)
	defer debug.SetGCPercent(100)
	var a, b runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&a)
	f()
	runtime.ReadMemStats(&b)
	return float64(b.TotalAlloc-a.TotalAlloc) / MiB
}

func build(n int, h func(i int) *zip.FileHeader) []byte {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for i := 0; i < n; i++ {
		if _, err := w.CreateHeader(h(i)); err != nil {
			panic(err)
		}
	}
	w.Close()
	return b.Bytes()
}
func small(i int) *zip.FileHeader {
	return &zip.FileHeader{Name: fmt.Sprintf("%x", i), Method: zip.Store}
}

func show(name string, z []byte, dirCap uint64) {
	var n int
	var err error
	a := alloc(func() { n, err = walk(z, dirCap) })
	r := "accepted"
	if err != nil {
		r = "REFUSED: " + err.Error()
	}
	fmt.Printf("%-58s %5.1f MiB  walk: %d headers, %.3f MiB, %s\n", name, float64(len(z))/MiB, n, a, r)
}

func main() {
	fmt.Println(runtime.Version())
	show("10 entries", build(10, small), maxDir)
	show("1,000 entries", build(1000, small), maxDir)
	show("1,001 entries", build(1001, small), maxDir)
	many := build(257003, small)
	show("257,003 entries, no limit on the directory", many, 1<<62)
	show("257,003 entries", many, maxDir)

	var nb bytes.Buffer
	nw := zip.NewWriter(&nb)
	m, _ := nw.Create("inner.zip")
	m.Write(many)
	nw.Close()
	show("the same, nested one level: outer", nb.Bytes(), maxDir)
	show("the same, nested one level: inner", many, maxDir)

	// end record understates the entries by 65,536; Zip64 records hidden (from the re-check, ziplie)
	z := build(66536, small)
	i := bytes.LastIndex(z, []byte{0x50, 0x4b, 5, 6})
	j := bytes.LastIndex(z[:i], []byte{0x50, 0x4b, 6, 6})
	size, off := le.Uint64(z[j+40:]), le.Uint64(z[j+48:])
	le.PutUint16(z[i+8:], 1000)
	le.PutUint16(z[i+10:], 1000)
	le.PutUint32(z[i+12:], uint32(size))
	le.PutUint32(z[i+16:], uint32(off))
	copy(z[i-20:i-16], []byte{0, 0, 0, 0})
	copy(z[j:j+4], []byte{0, 0, 0, 0})
	show("end record says 1,000, holds 66,536", z, maxDir)

	show("text before the archive", append([]byte("MZ stub"), build(3, small)...), maxDir)

	// few entries, long names and comments
	long := strings.Repeat("n", 65000)
	big := build(135, func(i int) *zip.FileHeader {
		return &zip.FileHeader{Name: fmt.Sprintf("%05d", i) + long[:64000], Comment: long, Method: zip.Store}
	})
	show("135 entries, long names, no limit on the directory", big, 1<<62)
	a := alloc(func() {
		if _, err := zip.NewReader(bytes.NewReader(big), int64(len(big))); err != nil {
			panic(err)
		}
	})
	fmt.Printf("    archive/zip then allocates %.1f MiB for it\n", a)
	show("135 entries, long names, directory limit 1 MiB", big, maxDir)
	ok := build(1000, func(i int) *zip.FileHeader {
		return &zip.FileHeader{Name: fmt.Sprintf("%05d", i) + long[:990], Method: zip.Store}
	})
	show("1,000 entries, names of 995 bytes", ok, maxDir)
	a = alloc(func() {
		if _, err := zip.NewReader(bytes.NewReader(ok), int64(len(ok))); err != nil {
			panic(err)
		}
	})
	fmt.Printf("    archive/zip then allocates %.1f MiB for it\n", a)
}
````
