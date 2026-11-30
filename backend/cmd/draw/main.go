package main

import (
	"flag"
	"fmt"
	"maps"
	"os"
	"slices"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/draw"
)

// Prints a draw for the names given, to try the draw by hand.
func main() {
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: go run ./cmd/draw name1 name2 name3 ...")
	}
	flag.Parse()

	pairs, err := draw.Assign(draw.NewRand(), flag.Args())
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	fmt.Println("Draw:")
	for _, santa := range slices.Sorted(maps.Keys(pairs)) {
		fmt.Printf("  %s → %s\n", santa, pairs[santa])
	}
}
