package main

import (
	"flag"
	"fmt"
	"sort"
)

func runList(args []string) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	var dbPath string
	fs.StringVar(&dbPath, "db", "", "database directory (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if dbPath == "" {
		return fmt.Errorf("--db is required")
	}

	db, err := openDB(dbPath)
	if err != nil {
		return err
	}

	labels, err := db.labels()
	if err != nil {
		return err
	}
	sort.Strings(labels)

	if len(labels) == 0 {
		fmt.Println("(empty)")
		return nil
	}

	for _, l := range labels {
		ld, err := db.loadLabel(l)
		if err != nil {
			return err
		}
		benches := map[string]int{}
		for _, it := range ld.Iterations {
			benches[it.Benchmark]++
		}
		fmt.Printf("%s\n", l)
		fmt.Printf("  sources    %d\n", len(ld.Sources))
		fmt.Printf("  benches    %d\n", len(benches))
		fmt.Printf("  iters      %d\n", len(ld.Iterations))
		fmt.Printf("  binaries   %d\n", len(ld.Binaries))
	}
	return nil
}
