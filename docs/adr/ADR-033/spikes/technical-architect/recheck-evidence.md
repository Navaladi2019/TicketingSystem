# RFC-067 rev 1: Technical Architect re-check evidence (TA-1, TA-2)

Date 2027-01-01. Environment: Docker 29.9.3 linux/amd64, `golang:1.27.5-alpine` (go1.27.5), `versity/versitygw:v1.12.0` (sha256:6c597c8e9f7a...). Functional checks only; no load or timing runs. All containers were removed afterwards. Credentials are placeholders.

## Raw output

### `ziprev` (memory bound and the 1 MiB floor), go1.27.5
```
archive 24.9 MiB, 257003 entries (EOCD says 257003, directory 12.4 MiB)
zip.NewReader allocated 59.3 MiB; retained 47.6 MiB for 257003 File structs (check 'entries > 1000' can run only now)
io.ReadAll of 25 MiB allocated 52.8 MiB
pre-sized buffer (cap = size) + ReadFrom allocated 75.0 MiB
make(size) + io.ReadFull allocated 25.0 MiB
floor: archive 1.09 MiB holds 1000 x 1 MiB members, each ratio 1014:1 (under the floor, so not refused by ratio)
floor: total cap stops it after 101 members (101 MiB counted)
```

### `ziplie` (end record claims fewer entries than the directory holds)
```
archive 6.3 MiB; end record now claims 1000 entries
zip.NewReader accepted it with 66536 File entries
```

### Versity `--fsync`: strace of one PUT, then a DELETE (`posix --fsync`, xattr metadata)
```
fsync(11)                         = 0      <- object data + inode (xattrs)
renameat(AT_FDCWD, "files/.sgwtmp/0853a1...", 11, "b2e9b7aa5f228088") = 0
fsync(11)                         = 0      <- directories: t/tenantC, t, files
fsync(13)                         = 0
fsync(14)                         = 0
unlinkat(AT_FDCWD, "files/t/tenantC/b2e9b7aa5f228088", 0) = 0   <- DELETE: no fsync follows
unlinkat(AT_FDCWD, "files/t/tenantC", AT_REMOVEDIR) = 0
unlinkat(AT_FDCWD, "files/t", AT_REMOVEDIR) = 0
```
Source: `backend/posix/fsync.go@v1.12.0` (syncData, syncNamespace, syncObjectMeta; "With sidecar metadata the attributes live in other files, which this does not flush"); `DeleteObject` in `backend/posix/posix.go@v1.12.0` calls `os.Remove` with no sync.

### Versity `--admin-port /run/vgw/admin.sock`
```
TCP listeners: :::7070 only; unix /run/vgw/admin.sock (srwxr-xr-x root root)
admin CLI over https://127.0.0.1:7070  -> MethodNotAllowed
admin CLI with endpoint unix:/run/vgw/admin.sock -> unsupported protocol scheme "unix"
curl --unix-socket ... --aws-sigv4 PATCH /list-users  -> HTTP 200
curl ... PATCH /create-user (XML Account body)         -> HTTP 201
S3 PUT/DELETE/HEAD with --fsync on                     -> OK / OK / NotFound
```

## Code

<details><summary><code>ziprev/main.go</code></summary>

```go
// Re-check of RFC-067 rev 1 §4.3 memory bound (throwaway).
package main

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"fmt"
	"io"
	"runtime"
	"runtime/debug"
)

func heap() uint64 { runtime.GC(); var m runtime.MemStats; runtime.ReadMemStats(&m); return m.HeapAlloc }

func peakDuring(f func()) (peak uint64) {
	debug.SetGCPercent(-1) // measure everything f allocates, no collection in between
	defer debug.SetGCPercent(100)
	var m0, m1 runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m0)
	f()
	runtime.ReadMemStats(&m1)
	return m1.TotalAlloc - m0.TotalAlloc
}

const MiB = 1 << 20

// manyEntries builds a <=25 MiB zip with as many empty stored entries as fit.
func manyEntries(limit int) ([]byte, int) {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	n := 0
	for n < limit/102 {
		h := &zip.FileHeader{Name: fmt.Sprintf("%x", n), Method: zip.Store}
		if _, err := w.CreateHeader(h); err != nil {
			panic(err)
		}
		n++
	}
	w.Close()
	return b.Bytes(), n
}

// eocdCount reads the entry count from the end-of-central-directory record
// without parsing the directory: the pre-check the fix needs.
func eocdCount(z []byte) (entries uint64, dirSize uint64, ok bool) {
	for i := len(z) - 22; i >= 0 && i >= len(z)-22-65535; i-- {
		if binary.LittleEndian.Uint32(z[i:]) == 0x06054b50 {
			entries = uint64(binary.LittleEndian.Uint16(z[i+10:]))
			dirSize = uint64(binary.LittleEndian.Uint32(z[i+12:]))
			// Zip64 locator just before the EOCD
			if i >= 20 && binary.LittleEndian.Uint32(z[i-20:]) == 0x07064b50 {
				off := binary.LittleEndian.Uint64(z[i-20+8:])
				if off+56 <= uint64(len(z)) && binary.LittleEndian.Uint32(z[off:]) == 0x06064b50 {
					entries = binary.LittleEndian.Uint64(z[off+32:])
					dirSize = binary.LittleEndian.Uint64(z[off+40:])
				}
			}
			return entries, dirSize, true
		}
	}
	return 0, 0, false
}

func main() {
	fmt.Println(runtime.Version())

	// 1. zip.NewReader cost on a 25 MiB archive full of entries
	z, n := manyEntries(25 * MiB)
	e, ds, _ := eocdCount(z)
	fmt.Printf("archive %.1f MiB, %d entries (EOCD says %d, directory %.1f MiB)\n", float64(len(z))/MiB, n, e, float64(ds)/MiB)
	var r *zip.Reader
	base := heap()
	a := peakDuring(func() {
		var err error
		r, err = zip.NewReader(bytes.NewReader(z), int64(len(z)))
		if err != nil {
			panic(err)
		}
	})
	fmt.Printf("zip.NewReader allocated %.1f MiB; retained %.1f MiB for %d File structs (check 'entries > 1000' can run only now)\n", float64(a)/MiB, float64(heap()-base)/MiB, len(r.File))
	r = nil

	// 2. reading a 25 MiB object with io.ReadAll vs a buffer sized from Content-Length
	src := bytes.Repeat([]byte{7}, 25*MiB)
	a = peakDuring(func() { b, _ := io.ReadAll(io.MultiReader(bytes.NewReader(src))); _ = b })
	fmt.Printf("io.ReadAll of 25 MiB allocated %.1f MiB\n", float64(a)/MiB)
	a = peakDuring(func() {
		b := make([]byte, 0, 25*MiB)
		buf := bytes.NewBuffer(b)
		buf.ReadFrom(io.MultiReader(bytes.NewReader(src)))
	})
	fmt.Printf("pre-sized buffer (cap = size) + ReadFrom allocated %.1f MiB\n", float64(a)/MiB)
	a = peakDuring(func() {
		b := make([]byte, 25*MiB)
		io.ReadFull(io.MultiReader(bytes.NewReader(src)), b)
	})
	fmt.Printf("make(size) + io.ReadFull allocated %.1f MiB\n", float64(a)/MiB)

	// 3. the 1 MiB floor: a 1 MiB member of zeros, and 1000 of them
	var zb bytes.Buffer
	w := zip.NewWriter(&zb)
	w.RegisterCompressor(zip.Deflate, func(o io.Writer) (io.WriteCloser, error) { return flate.NewWriter(o, 9) })
	zero := make([]byte, MiB)
	for i := 0; i < 1000; i++ {
		f, _ := w.Create(fmt.Sprintf("p%d.xml", i))
		f.Write(zero)
	}
	w.Close()
	zr, _ := zip.NewReader(bytes.NewReader(zb.Bytes()), int64(zb.Len()))
	f0 := zr.File[0]
	fmt.Printf("floor: archive %.2f MiB holds 1000 x 1 MiB members, each ratio %d:1 (under the floor, so not refused by ratio)\n", float64(zb.Len())/MiB, f0.UncompressedSize64/f0.CompressedSize64)
	// counting while unpacking: stop at the 100 MiB total
	var total int64
	stopped := -1
	for i, f := range zr.File {
		rc, _ := f.Open()
		k, _ := io.Copy(io.Discard, io.LimitReader(rc, 25*MiB+1))
		rc.Close()
		total += k
		if total > 100*MiB {
			stopped = i + 1
			break
		}
	}
	fmt.Printf("floor: total cap stops it after %d members (%.0f MiB counted)\n", stopped, float64(total)/MiB)
}
```
</details>

<details><summary><code>ziplie/main.go</code></summary>

```go
package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
)

func main() {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for i := 0; i < 66536; i++ {
		w.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("%x", i), Method: zip.Store})
	}
	w.Close()
	z := b.Bytes()
	i := bytes.LastIndex(z, []byte{0x50, 0x4b, 0x05, 0x06}) // classic EOCD
	// find the zip64 EOCD record and read the real size/offset
	j := bytes.LastIndex(z[:i], []byte{0x50, 0x4b, 0x06, 0x06})
	size := binary.LittleEndian.Uint64(z[j+40:])
	off := binary.LittleEndian.Uint64(z[j+48:])
	// lie: classic record says 1000 entries, real 32-bit size/offset; hide the zip64 locator
	binary.LittleEndian.PutUint16(z[i+8:], 1000)
	binary.LittleEndian.PutUint16(z[i+10:], 1000)
	binary.LittleEndian.PutUint32(z[i+12:], uint32(size))
	binary.LittleEndian.PutUint32(z[i+16:], uint32(off))
	copy(z[i-20:i-16], []byte{0, 0, 0, 0}) // zip64 locator signature gone
	copy(z[j:j+4], []byte{0, 0, 0, 0})     // zip64 record signature gone
	fmt.Printf("archive %.1f MiB; end record now claims %d entries\n", float64(len(z))/(1<<20), binary.LittleEndian.Uint16(z[i+10:]))
	r, err := zip.NewReader(bytes.NewReader(z), int64(len(z)))
	if err != nil {
		fmt.Println("NewReader error:", err)
		return
	}
	fmt.Printf("zip.NewReader accepted it with %d File entries\n", len(r.File))
}
```
</details>

<details><summary><code>spf1/compose.fsync.yaml</code></summary>

```yaml
name: spfsync
services:
  versity:
    image: versity/versitygw:v1.12.0
    entrypoint: ["sh", "-c", "mkdir -p /data/vol /data/iam /run/vgw && exec versitygw --access ROOTKEY --secret CHANGE_ME-root --cert /tls/srv.crt --key /tls/srv.key --admin-port /run/vgw/admin.sock --iam-dir /data/iam posix --fsync /data/vol"]
    volumes: ["./tls:/tls:ro", "adm:/run/vgw"]
volumes: {adm: {}}
```
</details>

strace: `docker run --pid=container:<versity> --cap-add SYS_PTRACE alpine:3.21` with `strace -f -p 1 -e trace=fsync,fdatasync,linkat,renameat,renameat2,unlinkat,openat`, then `spf1 putdel` from the round-1 harness.
