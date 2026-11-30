package draw

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

func seeded(seed uint64) *rand.Rand {
	return rand.New(rand.NewPCG(seed, seed))
}

func people(n int) []string {
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprintf("p%d", i)
	}
	return ids
}

func requireOneCircle(t *testing.T, pairs models.SanteeBySanta, want []string) {
	t.Helper()
	if len(pairs) != len(want) {
		t.Fatalf("got %d santas, want %d", len(pairs), len(want))
	}
	for _, id := range want {
		santee, ok := pairs[id]
		if !ok {
			t.Fatalf("%s has no santee", id)
		}
		if santee == id {
			t.Fatalf("%s drew themselves", id)
		}
		if pairs[santee] == id {
			t.Fatalf("%s and %s drew each other", id, santee)
		}
	}
	if !isOneCircle(pairs) {
		t.Fatalf("pairs are not one circle: %v", pairs)
	}
}

func TestAssignMakesOneCircle(t *testing.T) {
	for n := MinParticipants; n <= 30; n++ {
		for seed := range uint64(20) {
			ids := people(n)
			pairs, err := Assign(seeded(seed), ids)
			if err != nil {
				t.Fatal(err)
			}
			requireOneCircle(t, pairs, ids)
		}
	}
}

func TestAssignNeedsThreePeople(t *testing.T) {
	for n := range MinParticipants {
		if _, err := Assign(seeded(1), people(n)); !errors.Is(err, ErrTooFewParticipants) {
			t.Fatalf("n=%d: got %v, want ErrTooFewParticipants", n, err)
		}
	}
}

func TestAssignRejectsDuplicates(t *testing.T) {
	if _, err := Assign(seeded(1), []string{"a", "b", "a"}); !errors.Is(err, ErrDuplicateID) {
		t.Fatalf("got %v, want ErrDuplicateID", err)
	}
}

func TestAssignLeavesInputAlone(t *testing.T) {
	ids := people(10)
	before := slices.Clone(ids)
	if _, err := Assign(seeded(1), ids); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids, before) {
		t.Fatalf("input changed: %v", ids)
	}
}

func TestAssignIsRandom(t *testing.T) {
	seen := map[string]bool{}
	for seed := range uint64(200) {
		pairs, err := Assign(seeded(seed), people(3))
		if err != nil {
			t.Fatal(err)
		}
		seen[pairs["p0"]] = true
	}
	if !seen["p1"] || !seen["p2"] {
		t.Fatalf("p0 should sometimes draw p1 and sometimes p2, saw %v", seen)
	}
}

func TestNewRandWorks(t *testing.T) {
	ids := people(5)
	pairs, err := Assign(NewRand(), ids)
	if err != nil {
		t.Fatal(err)
	}
	requireOneCircle(t, pairs, ids)
}
