package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type rsfFileInfo struct {
	path      string
	runNumber int
	suite     string
	size      string
}

var runFilenameRE = regexp.MustCompile(`^CPU2017\.(\d+)\.([^.]+)\.([^.]+)\.rsf$`)

func runImport(args []string) error {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: spec-analyze import --db <path> [--result-dir <dir>] [--cpu2017 <dir>] [--copy-binaries] <run>...")
		fs.PrintDefaults()
	}
	var dbPath, resultDir, cpuDir string
	var copyBins bool
	fs.StringVar(&dbPath, "db", "", "database directory (required)")
	fs.StringVar(&resultDir, "result-dir", expandHome("~/cpu2017/result"), "SPEC result directory")
	fs.StringVar(&cpuDir, "cpu2017", expandHome("~/cpu2017"), "SPEC CPU2017 root (for binaries)")
	fs.BoolVar(&copyBins, "copy-binaries", false, "copy each referenced binary into <db>/<label>/binaries/")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if dbPath == "" {
		return fmt.Errorf("--db is required")
	}
	if fs.NArg() == 0 {
		return fmt.Errorf("expected one or more run numbers")
	}

	var runNums []int
	for _, a := range fs.Args() {
		n, err := strconv.Atoi(a)
		if err != nil {
			return fmt.Errorf("invalid run number %q: %w", a, err)
		}
		runNums = append(runNums, n)
	}

	db, err := openDB(dbPath)
	if err != nil {
		return err
	}

	for _, run := range runNums {
		files, err := findRunRSF(resultDir, run)
		if err != nil {
			return fmt.Errorf("scan %s: %w", resultDir, err)
		}
		if len(files) == 0 {
			fmt.Fprintf(os.Stderr, "warning: no .rsf files for run %d in %s\n", run, resultDir)
			continue
		}
		for _, info := range files {
			if err := importRSF(db, info, cpuDir, copyBins); err != nil {
				fmt.Fprintf(os.Stderr, "error: %s: %v\n", info.path, err)
			}
		}
	}
	return nil
}

func findRunRSF(dir string, run int) ([]rsfFileInfo, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []rsfFileInfo
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		m := runFilenameRE.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		if n != run {
			continue
		}
		out = append(out, rsfFileInfo{
			path:      filepath.Join(dir, e.Name()),
			runNumber: n,
			suite:     m[2],
			size:      m[3],
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })
	return out, nil
}

func importRSF(db *DB, info rsfFileInfo, cpuDir string, copyBins bool) error {
	rsf, err := parseRSFFile(info.path)
	if err != nil {
		return err
	}
	if rsf.Label == "" {
		return fmt.Errorf("missing spec.cpu2017.label in %s", info.path)
	}

	sum, _, err := sha256File(info.path)
	if err != nil {
		return err
	}
	sourceID := fmt.Sprintf("%s:%s", filepath.Base(info.path), sum[:8])

	ld, err := db.loadLabel(rsf.Label)
	if err != nil {
		return err
	}
	for _, s := range ld.Sources {
		if s.Sha256 == sum {
			fmt.Fprintf(os.Stderr, "skip already imported: %s (label %s)\n", info.path, rsf.Label)
			return nil
		}
	}

	for _, it := range rsf.Iterations {
		it.Source = sourceID
		ld.Iterations = append(ld.Iterations, it)
	}
	ld.Sources = append(ld.Sources, Source{
		Path:       info.path,
		Sha256:     sum,
		ImportedAt: time.Now(),
		RunNumber:  info.runNumber,
		Suite:      info.suite,
		Size:       info.size,
		ID:         sourceID,
	})

	seen := map[string]bool{}
	for _, it := range rsf.Iterations {
		seen[it.Benchmark] = true
	}
	benches := make([]string, 0, len(seen))
	for b := range seen {
		benches = append(benches, b)
	}
	sort.Strings(benches)

	var recorded, missing int
	for _, bench := range benches {
		if _, have := ld.Binaries[bench]; have {
			continue
		}
		binPath, err := binaryPath(cpuDir, bench, rsf.Label)
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: %v\n", err)
			missing++
			continue
		}
		if _, err := os.Stat(binPath); err != nil {
			fmt.Fprintf(os.Stderr, "warning: missing binary %s\n", binPath)
			missing++
			continue
		}
		var b Binary
		if copyBins {
			b, err = db.copyBinary(rsf.Label, bench, binPath)
		} else {
			b, err = inspectBinary(binPath)
		}
		if err != nil {
			return fmt.Errorf("record binary %s: %w", binPath, err)
		}
		ld.Binaries[bench] = b
		recorded++
	}

	if err := db.saveLabel(ld); err != nil {
		return err
	}

	verb := "recorded"
	if copyBins {
		verb = "copied"
	}
	fmt.Printf("%s -> %s (%d iterations, %d binaries %s, %d missing)\n",
		info.path, rsf.Label, len(rsf.Iterations), recorded, verb, missing)
	return nil
}

// binaryPath returns the conventional location of a SPEC binary for a given
// benchmark + label, e.g.
// <cpu2017>/benchspec/CPU/505.mcf_r/exe/mcf_r_base.lfi-clang-64
//
// The basename comes from $exename in <bench>/Spec/object.pm, which is usually
// — but not always — the suffix of the benchmark directory. Examples of the
// exceptions: 502.gcc_r → cpugcc_r, 523.xalancbmk_r → cpuxalan_r,
// 602.gcc_s → sgcc, 654.roms_s → sroms.
func binaryPath(cpuDir, benchmark, label string) (string, error) {
	exe, err := readExeName(cpuDir, benchmark)
	if err != nil {
		return "", err
	}
	name := fmt.Sprintf("%s_base.%s", exe, label)
	return filepath.Join(cpuDir, "benchspec", "CPU", benchmark, "exe", name), nil
}

var exeNameRE = regexp.MustCompile(`^\$exename\s*=\s*'([^']+)'`)

func readExeName(cpuDir, benchmark string) (string, error) {
	path := filepath.Join(cpuDir, "benchspec", "CPU", benchmark, "Spec", "object.pm")
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read object.pm for %s: %w", benchmark, err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if m := exeNameRE.FindStringSubmatch(line); m != nil {
			return m[1], nil
		}
	}
	return "", fmt.Errorf("no $exename in %s", path)
}

func expandHome(p string) string {
	if p == "~" {
		h, err := os.UserHomeDir()
		if err != nil {
			return p
		}
		return h
	}
	if strings.HasPrefix(p, "~/") {
		h, err := os.UserHomeDir()
		if err != nil {
			return p
		}
		return filepath.Join(h, p[2:])
	}
	return p
}
