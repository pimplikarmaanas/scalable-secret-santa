package draw

import (
	crand "crypto/rand"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

const MinParticipants = 3

var (
	ErrTooFewParticipants = fmt.Errorf("need at least %d participants", MinParticipants)
	ErrDuplicateID        = errors.New("participant is listed twice")
	ErrUnknownID          = errors.New("participant is not in the draw")
	ErrBrokenAssignment   = errors.New("current pairs are not one full circle")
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

// Redraw keeps the circle and changes as few pairs as it can, so most
// message threads and videos survive. A removed person's santa takes over
// their santee. A new person is put between a random santa and their santee.
func Redraw(r *rand.Rand, current models.SanteeBySanta, remove, add []string) (models.SanteeBySanta, error) {
	if !isOneCircle(current) {
		return nil, ErrBrokenAssignment
	}
	if id, ok := firstDuplicate(slices.Concat(remove, add)); ok {
		return nil, fmt.Errorf("%w: %s", ErrDuplicateID, id)
	}
	for _, id := range remove {
		if _, ok := current[id]; !ok {
			return nil, fmt.Errorf("%w: %s", ErrUnknownID, id)
		}
	}
	for _, id := range add {
		if _, ok := current[id]; ok {
			return nil, fmt.Errorf("%w: %s", ErrDuplicateID, id)
		}
	}
	if len(current)-len(remove)+len(add) < MinParticipants {
		return nil, ErrTooFewParticipants
	}

	pairs := maps.Clone(current)
	santaOf := make(map[string]string, len(pairs))
	for santa, santee := range pairs {
		santaOf[santee] = santa
	}

	for _, id := range remove {
		santa, santee := santaOf[id], pairs[id]
		delete(pairs, id)
		delete(santaOf, id)
		if santa == id {
			continue
		}
		pairs[santa] = santee
		santaOf[santee] = santa
	}

	santas := slices.Sorted(maps.Keys(pairs))
	for _, id := range add {
		if len(santas) == 0 {
			pairs[id], santaOf[id] = id, id
		} else {
			santa := santas[r.IntN(len(santas))]
			santee := pairs[santa]
			pairs[santa], pairs[id] = id, santee
			santaOf[id], santaOf[santee] = santa, id
		}
		santas = append(santas, id)
	}
	return pairs, nil
}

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
