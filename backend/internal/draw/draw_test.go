package draw

import (
	"errors"
	"fmt"
	"maps"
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

func changedSantas(before, after models.SanteeBySanta) []string {
	var changed []string
	for santa, santee := range after {
		if old, ok := before[santa]; ok && old != santee {
			changed = append(changed, santa)
		}
	}
	slices.Sort(changed)
	return changed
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

func TestRedrawRemoveChangesOnlyTheirSanta(t *testing.T) {
	ids := people(8)
	before, _ := Assign(seeded(3), ids)
	gone := "p4"
	santaOfGone := ""
	for santa, santee := range before {
		if santee == gone {
			santaOfGone = santa
		}
	}

	after, err := Redraw(seeded(3), before, []string{gone}, nil)
	if err != nil {
		t.Fatal(err)
	}
	requireOneCircle(t, after, slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return id == gone }))
	if got := changedSantas(before, after); !slices.Equal(got, []string{santaOfGone}) {
		t.Fatalf("changed santas %v, want only %s", got, santaOfGone)
	}
	if after[santaOfGone] != before[gone] {
		t.Fatalf("%s should now give to %s", santaOfGone, before[gone])
	}
}

func TestRedrawAddChangesOneSantaEach(t *testing.T) {
	ids := people(6)
	before, _ := Assign(seeded(5), ids)

	after, err := Redraw(seeded(5), before, nil, []string{"new1"})
	if err != nil {
		t.Fatal(err)
	}
	requireOneCircle(t, after, append(slices.Clone(ids), "new1"))
	if got := changedSantas(before, after); len(got) != 1 {
		t.Fatalf("changed santas %v, want exactly one", got)
	}
}

func TestRedrawRemoveAndAdd(t *testing.T) {
	for seed := range uint64(50) {
		ids := people(5)
		before, _ := Assign(seeded(seed), ids)
		after, err := Redraw(seeded(seed), before, []string{"p0", "p1"}, []string{"x", "y", "z"})
		if err != nil {
			t.Fatal(err)
		}
		requireOneCircle(t, after, []string{"p2", "p3", "p4", "x", "y", "z"})
	}
}

func TestRedrawEveryoneReplaced(t *testing.T) {
	before, _ := Assign(seeded(1), people(3))
	after, err := Redraw(seeded(1), before, people(3), []string{"x", "y", "z"})
	if err != nil {
		t.Fatal(err)
	}
	requireOneCircle(t, after, []string{"x", "y", "z"})
}

func TestRedrawLeavesInputAlone(t *testing.T) {
	before, _ := Assign(seeded(1), people(5))
	snapshot := maps.Clone(before)
	if _, err := Redraw(seeded(1), before, []string{"p0"}, []string{"x"}); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(before, snapshot) {
		t.Fatalf("input changed: %v", before)
	}
}

func TestRedrawErrors(t *testing.T) {
	current, _ := Assign(seeded(1), people(4))
	broken := models.SanteeBySanta{"a": "b", "b": "a", "c": "d", "d": "c"}

	cases := []struct {
		name    string
		current models.SanteeBySanta
		remove  []string
		add     []string
		want    error
	}{
		{"too few left", current, []string{"p0", "p1"}, nil, ErrTooFewParticipants},
		{"unknown id", current, []string{"nobody"}, nil, ErrUnknownID},
		{"add someone already in", current, nil, []string{"p0"}, ErrDuplicateID},
		{"remove twice", current, []string{"p0", "p0"}, nil, ErrDuplicateID},
		{"add twice", current, nil, []string{"x", "x"}, ErrDuplicateID},
		{"two circles", broken, nil, []string{"x"}, ErrBrokenAssignment},
		{"empty", models.SanteeBySanta{}, nil, []string{"x", "y", "z"}, ErrBrokenAssignment},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := Redraw(seeded(1), c.current, c.remove, c.add); !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
		})
	}
}
