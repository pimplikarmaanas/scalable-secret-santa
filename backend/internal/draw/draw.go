package draw

import (
	crand "crypto/rand"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

const MinParticipants = 3

var (
	ErrTooFewParticipants = fmt.Errorf("need at least %d participants", MinParticipants)
	ErrDuplicateID        = errors.New("participant is listed twice")
)

func NewRand() *rand.Rand {
	var seed [32]byte
	crand.Read(seed[:])
	return rand.New(rand.NewChaCha8(seed))
}

// Assign puts everyone in one random circle, each giving to the next.
// Nobody can draw themselves, and no two people draw each other.
func Assign(r *rand.Rand, ids []string) (models.SanteeBySanta, error) {
	if len(ids) < MinParticipants {
		return nil, ErrTooFewParticipants
	}
	if id, ok := firstDuplicate(ids); ok {
		return nil, fmt.Errorf("%w: %s", ErrDuplicateID, id)
	}

	order := slices.Clone(ids)
	r.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })

	pairs := make(models.SanteeBySanta, len(order))
	for i, santa := range order {
		pairs[santa] = order[(i+1)%len(order)]
	}
	return pairs, nil
}

// isOneCircle checks that following santa → santee visits everyone once (used by the tests).
func isOneCircle(pairs models.SanteeBySanta) bool {
	if len(pairs) == 0 {
		return false
	}
	var start string
	for start = range pairs {
		break
	}
	at := start
	for steps := 1; steps <= len(pairs); steps++ {
		next, ok := pairs[at]
		if !ok {
			return false
		}
		if next == start {
			return steps == len(pairs)
		}
		at = next
	}
	return false
}

func firstDuplicate(ids []string) (string, bool) {
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			return id, true
		}
		seen[id] = true
	}
	return "", false
}
