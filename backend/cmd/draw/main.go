package main

import (
	"flag"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/draw"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

func main() {
	remove := flag.String("remove", "", "comma-separated names to remove in a redraw")
	add := flag.String("add", "", "comma-separated names to add in a redraw")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: go run ./cmd/draw [-remove a,b] [-add c,d] name1 name2 name3 ...")
		flag.PrintDefaults()
	}
	flag.Parse()

	r := draw.NewRand()
	pairs, err := draw.Assign(r, flag.Args())
	if err != nil {
		fail(err)
	}
	fmt.Println("Draw:")
	printPairs(pairs, nil)

	if *remove == "" && *add == "" {
		return
	}
	redrawn, err := draw.Redraw(r, pairs, split(*remove), split(*add))
	if err != nil {
		fail(err)
	}
	fmt.Println("\nRedraw (* = changed):")
	printPairs(redrawn, pairs)
}

func printPairs(pairs, before models.SanteeBySanta) {
	for _, santa := range slices.Sorted(maps.Keys(pairs)) {
		mark := ""
		if old, ok := before[santa]; before != nil && (!ok || old != pairs[santa]) {
			mark = " *"
		}
		fmt.Printf("  %s → %s%s\n", santa, pairs[santa], mark)
	}
}

func split(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, ",")
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}
