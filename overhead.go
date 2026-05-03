package main

import (
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func runOverhead(args []string) error {
	return runCompare(args, "overhead", runtimeMeans)
}

func runSize(args []string) error {
	return runCompare(args, "size", binarySizes)
}

func runCodeSize(args []string) error {
	return runCompare(args, "codesize", binaryCodeSizes)
}

// labelMeasure produces a per-benchmark numeric value for one label.
type labelMeasure func(*DB, *LabelData) map[string]float64

// runtimeMeans returns the mean reported_time per benchmark, restricted to
// base-tune iterations whose per-iteration valid status is "S".
func runtimeMeans(_ *DB, ld *LabelData) map[string]float64 {
	sums := map[string]float64{}
	counts := map[string]int{}
	for _, it := range ld.Iterations {
		if it.Tune != "base" || it.Valid != "S" {
			continue
		}
		sums[it.Benchmark] += it.ReportedTime
		counts[it.Benchmark]++
	}
	out := map[string]float64{}
	for b, n := range counts {
		if n > 0 {
			out[b] = sums[b] / float64(n)
		}
	}
	return out
}

// binarySizes returns the copied-binary file size per benchmark.
func binarySizes(_ *DB, ld *LabelData) map[string]float64 {
	out := map[string]float64{}
	for b, bin := range ld.Binaries {
		out[b] = float64(bin.Size)
	}
	return out
}

// binaryCodeSizes returns the ELF code size per benchmark (sum of ALLOC|EXECINSTR
// sections). Falls back to reading the on-disk binary if the DB row is from an
// older import that didn't record the field.
func binaryCodeSizes(db *DB, ld *LabelData) map[string]float64 {
	out := map[string]float64{}
	for b, bin := range ld.Binaries {
		if bin.CodeSize > 0 {
			out[b] = float64(bin.CodeSize)
			continue
		}
		path := filepath.Join(db.labelDir(ld.Label), filepath.FromSlash(bin.Path))
		sz, err := elfCodeSize(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: code size for %s/%s: %v\n", ld.Label, b, err)
			continue
		}
		out[b] = float64(sz)
	}
	return out
}

func runCompare(args []string, cmd string, measure labelMeasure) error {
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(),
			"Usage: spec-analyze %s --db <path> --baseline <label> [target-label...]\n", cmd)
		fs.PrintDefaults()
	}
	var dbPath, baseline string
	fs.StringVar(&dbPath, "db", "", "database directory (required)")
	fs.StringVar(&baseline, "baseline", "", "baseline label (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if dbPath == "" {
		return fmt.Errorf("--db is required")
	}
	if baseline == "" {
		return fmt.Errorf("--baseline is required")
	}

	db, err := openDB(dbPath)
	if err != nil {
		return err
	}

	all, err := db.labels()
	if err != nil {
		return err
	}
	if !contains(all, baseline) {
		return fmt.Errorf("baseline %q not in DB", baseline)
	}

	targets := fs.Args()
	if len(targets) == 0 {
		for _, l := range all {
			if l != baseline {
				targets = append(targets, l)
			}
		}
		sort.Strings(targets)
	}
	if len(targets) == 0 {
		return fmt.Errorf("no target labels")
	}
	for _, t := range targets {
		if !contains(all, t) {
			return fmt.Errorf("target %q not in DB", t)
		}
	}

	base, err := db.loadLabel(baseline)
	if err != nil {
		return err
	}
	baseVals := measure(db, base)
	if len(baseVals) == 0 {
		return fmt.Errorf("baseline %q has no measurable benchmarks", baseline)
	}

	rows := map[string]map[string]float64{} // bench -> target -> percent
	geomeans := map[string]float64{}
	skipped := map[string][]string{}

	for _, t := range targets {
		ld, err := db.loadLabel(t)
		if err != nil {
			return err
		}
		tv := measure(db, ld)

		var logSum float64
		var n int
		for bench, b := range baseVals {
			tval, ok := tv[bench]
			if !ok {
				skipped[t] = append(skipped[t], bench+" (target)")
				continue
			}
			if b == 0 {
				skipped[t] = append(skipped[t], bench+" (baseline=0)")
				continue
			}
			ratio := tval / b
			if rows[bench] == nil {
				rows[bench] = map[string]float64{}
			}
			rows[bench][t] = (ratio - 1) * 100
			logSum += math.Log(ratio)
			n++
		}
		if n > 0 {
			geomeans[t] = (math.Exp(logSum/float64(n)) - 1) * 100
		}
	}

	benches := make([]string, 0, len(baseVals))
	for b := range baseVals {
		benches = append(benches, b)
	}
	sort.Strings(benches)

	printTable(benches, targets, rows, geomeans)

	for _, t := range targets {
		if s := skipped[t]; len(s) > 0 {
			sort.Strings(s)
			fmt.Fprintf(os.Stderr, "skipped for %s: %s\n", t, strings.Join(s, ", "))
		}
	}
	return nil
}

func printTable(benches, targets []string, rows map[string]map[string]float64, geomeans map[string]float64) {
	if len(targets) == 1 {
		t := targets[0]
		for _, b := range benches {
			v, ok := rows[b][t]
			if !ok {
				continue
			}
			fmt.Printf("%s,%.3f\n", stripBenchSuffix(b), v)
		}
		if g, ok := geomeans[t]; ok {
			fmt.Printf("geomean,%.3f\n", g)
		}
		return
	}
	fmt.Print("# benchmark")
	for _, t := range targets {
		fmt.Printf(",%s", t)
	}
	fmt.Println()
	for _, b := range benches {
		fmt.Print(stripBenchSuffix(b))
		for _, t := range targets {
			if v, ok := rows[b][t]; ok {
				fmt.Printf(",%.3f", v)
			} else {
				fmt.Print(",")
			}
		}
		fmt.Println()
	}
	fmt.Print("geomean")
	for _, t := range targets {
		if g, ok := geomeans[t]; ok {
			fmt.Printf(",%.3f", g)
		} else {
			fmt.Print(",")
		}
	}
	fmt.Println()
}

// stripBenchSuffix turns "505.mcf_r" → "505.mcf", "997.specrand_fr" → "997.specrand".
func stripBenchSuffix(name string) string {
	for _, suf := range []string{"_fr", "_fs", "_ir", "_is", "_r", "_s"} {
		if strings.HasSuffix(name, suf) {
			return name[:len(name)-len(suf)]
		}
	}
	return name
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
