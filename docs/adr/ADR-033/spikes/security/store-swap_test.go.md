# `store-swap_test.go`

Run with `go test` in an empty module.

````go
package poc

// A compromised store answers tenant A's GET with tenant B's object.
// RFC-067 rev 0 hashes while streaming and cuts the connection at the end.
import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

const size, chunk = 25 << 20, 1 << 20

func get(t *testing.T, h http.HandlerFunc, secret []byte) (status, leaked int) {
	s := httptest.NewServer(h)
	defer s.Close()
	r, err := http.Get(s.URL)
	if err != nil {
		return 0, 0
	}
	defer r.Body.Close()
	got, _ := io.ReadAll(r.Body)
	for leaked < len(got) && leaked < len(secret) && got[leaked] == secret[leaked] {
		leaked++
	}
	return r.StatusCode, leaked
}

func TestSwap(t *testing.T) {
	own, other := make([]byte, size), make([]byte, size)
	rand.Read(own)
	rand.Read(other)
	whole := sha256.Sum256(own)
	var sums [][32]byte
	for i := 0; i < size; i += chunk {
		sums = append(sums, sha256.Sum256(own[i:i+chunk]))
	}
	rev0 := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "26214400")
		h, src, buf := sha256.New(), bytes.NewReader(other), make([]byte, 32<<10)
		for sent := 0; sent < size; {
			n, _ := src.Read(buf)
			h.Write(buf[:n])
			sent += n
			if sent == size && !bytes.Equal(h.Sum(nil), whole[:]) {
				panic(http.ErrAbortHandler) // last block withheld
			}
			w.Write(buf[:n])
		}
	}
	chunked := func(w http.ResponseWriter, _ *http.Request) {
		src, buf := bytes.NewReader(other), make([]byte, chunk)
		for i := range sums {
			io.ReadFull(src, buf)
			if sha256.Sum256(buf) != sums[i] {
				if i == 0 {
					w.WriteHeader(503)
					return
				}
				panic(http.ErrAbortHandler)
			}
			w.Write(buf)
		}
	}
	st, n := get(t, rev0, other)
	t.Logf("rev 0, cut at the end:   status %d, %d of %d bytes of B's file reached A", st, n, size)
	if n < size/2 {
		t.Error("expected the leak to reproduce")
	}
	st, n = get(t, chunked, other)
	t.Logf("checked per 1 MiB block: status %d, %d bytes of B's file reached A", st, n)
	if n != 0 {
		t.Error("leak")
	}
}
````
