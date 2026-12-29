package portalsession

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// spikeRows is what case 6 reads for a person in 10 groups with 20 types each,
// 20 states of 50 bytes a right, all different: the cap of RFC-059 section 6.
func spikeRows() []string {
	var rows []string
	for g := range 10 {
		for t := range 20 {
			var states []string
			for s := range 20 {
				h := sha256.Sum256(fmt.Appendf(nil, "%d/%d/%d", g, t, s))
				states = append(states, hex.EncodeToString(h[:])[:50])
			}
			rows = append(rows, uuid.NewSHA1(uuid.Nil, fmt.Appendf(nil, "%d", t)).String()+"|"+fmt.Sprint(g == 3)+"|"+strings.Join(states, "\x1f"))
		}
	}
	return rows
}

func TestSpikeRightsAddUp(t *testing.T) {
	got, err := spikeRights(spikeRows())
	if err != nil || len(got) != 20 {
		t.Fatalf("%d types, %v; want 20", len(got), err)
	}
	for id, r := range got {
		if !r.Reply || len(r.Move) != 200 {
			t.Errorf("%s: reply %v, %d states; want true, 200", id, r.Reply, len(r.Move))
		}
	}
	a := uuid.New().String()
	got, err = spikeRights([]string{a + "|false|x\x1fy", a + "|false|y\x1fz", a + "|false|"})
	if err != nil {
		t.Fatal(err)
	}
	if r := got[uuid.MustParse(a)]; r.Reply || !slices.Equal(r.Move, []string{"x", "y", "z"}) {
		t.Errorf("got %+v; want no reply and x, y, z once each", r)
	}
}

func BenchmarkSpikeRights(b *testing.B) {
	rows := spikeRows()
	for b.Loop() {
		if _, err := spikeRights(rows); err != nil {
			b.Fatal(err)
		}
	}
}
