package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	cmd := os.Args[1]
	args := os.Args[2:]

	var err error
	switch cmd {
	case "import":
		err = runImport(args)
	case "list":
		err = runList(args)
	case "overhead":
		err = runOverhead(args)
	case "size":
		err = runSize(args)
	case "codesize":
		err = runCodeSize(args)
	case "help", "-h", "--help":
		usage()
		return
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n\n", cmd)
		usage()
		os.Exit(2)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", cmd, err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `Usage: spec-analyze <command> [args...]

Commands:
  import --db <path> [--result-dir <dir>] [--cpu2017 <dir>] <run>...
      Parse the .rsf files for the given run numbers in <result-dir> and
      copy each referenced binary into <db>/<label>/binaries/.

  list --db <path>
      List labels stored in the database.

  overhead --db <path> --baseline <label> [target-label...]
      Per-benchmark runtime overhead and geomean vs the baseline. With one
      target the output collapses to "<bench>,<pct>" lines plus "geomean,<pct>".

  size --db <path> --baseline <label> [target-label...]
      Same as overhead, but using copied binary file sizes.

  codesize --db <path> --baseline <label> [target-label...]
      Same as size, but using only ELF code sections (ALLOC + EXECINSTR).`)
}
