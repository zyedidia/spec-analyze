package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Iteration is one run of one benchmark within an .rsf file.
type Iteration struct {
	Benchmark    string  `json:"benchmark"`
	Tune         string  `json:"tune"`
	Iter         int     `json:"iter"`
	Copies       int     `json:"copies"`
	ReportedTime float64 `json:"reported_time"`
	Ratio        float64 `json:"ratio"`
	Valid        string  `json:"valid"`
	ExeHash      string  `json:"exehash,omitempty"`
	Selected     bool    `json:"selected"`
	Source       string  `json:"source"`
}

// RSF is a parsed .rsf file (one SPEC harness invocation).
type RSF struct {
	Label      string
	Size       string
	Tune       string
	Runmode    string
	Valid      string
	Iterations []Iteration
}

var resultKeyRE = regexp.MustCompile(`^spec\.cpu2017\.results\.([^.]+)\.([^.]+)\.([^.]+)\.(.+)$`)

func parseRSF(r io.Reader) (*RSF, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<20)

	rsf := &RSF{}
	type iterKey struct{ bench, tune, iter string }
	iters := map[iterKey]*Iteration{}

	for sc.Scan() {
		line := sc.Text()
		i := strings.Index(line, ": ")
		if i < 0 {
			continue
		}
		key, val := line[:i], line[i+2:]

		switch key {
		case "spec.cpu2017.label":
			rsf.Label = val
			continue
		case "spec.cpu2017.size":
			rsf.Size = val
			continue
		case "spec.cpu2017.tune":
			rsf.Tune = val
			continue
		case "spec.cpu2017.runmode":
			rsf.Runmode = val
			continue
		case "spec.cpu2017.valid":
			rsf.Valid = val
			continue
		}

		m := resultKeyRE.FindStringSubmatch(key)
		if m == nil {
			continue
		}
		bench, tune, iter, field := m[1], m[2], m[3], m[4]
		k := iterKey{bench, tune, iter}
		it := iters[k]
		if it == nil {
			n, _ := strconv.Atoi(iter)
			it = &Iteration{Tune: tune, Iter: n}
			iters[k] = it
		}
		switch field {
		case "benchmark":
			it.Benchmark = val
		case "copies":
			it.Copies, _ = strconv.Atoi(val)
		case "reported_time":
			it.ReportedTime, _ = strconv.ParseFloat(val, 64)
		case "ratio":
			it.Ratio, _ = strconv.ParseFloat(val, 64)
		case "valid":
			it.Valid = val
		case "exehash":
			it.ExeHash = val
		case "selected":
			it.Selected = val == "1"
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}

	for _, it := range iters {
		if it.Benchmark == "" {
			continue
		}
		rsf.Iterations = append(rsf.Iterations, *it)
	}
	sort.Slice(rsf.Iterations, func(i, j int) bool {
		a, b := rsf.Iterations[i], rsf.Iterations[j]
		if a.Benchmark != b.Benchmark {
			return a.Benchmark < b.Benchmark
		}
		if a.Tune != b.Tune {
			return a.Tune < b.Tune
		}
		return a.Iter < b.Iter
	})
	return rsf, nil
}

func parseRSFFile(path string) (*RSF, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()
	return parseRSF(f)
}
