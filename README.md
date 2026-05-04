# spec-analyze

A small Go tool for tracking SPEC CPU2017 results: parse `.rsf` files into a
local database, record each binary's size, and compute runtime / binary size
/ code size overheads between configurations.

## Build

```
go build
```

Produces a `spec-analyze` binary in the working directory.

## Commands

### `import`

```
spec-analyze import --db <path> [--result-dir DIR] [--cpu2017 DIR] [--copy-binaries] <run>...
```

For each run number, finds every `CPU2017.<NNN>.<suite>.<size>.rsf` in
`--result-dir` (default `~/cpu2017/result`), parses it, groups iterations
under the rsf's `spec.cpu2017.label`, and inspects each referenced binary
under `<cpu2017>/benchspec/CPU/<bench>/exe/` to record its file size, code
size, and sha256. The binary basename is read from each benchmark's
`Spec/object.pm` (`$exename`), so the few benchmarks that diverge from
their directory suffix (`502.gcc_r` → `cpugcc_r`, `523.xalancbmk_r` →
`cpuxalan_r`, etc.) are handled correctly.

Pass `--copy-binaries` to also copy each binary into
`<db>/<label>/binaries/<benchmark>`. Without it, only the recorded metadata
is stored — sufficient for `size` / `codesize` / `overhead` but no help if
you later need the executables themselves (e.g. for new measurements after
the originals have been rebuilt).

Re-imports of the same rsf file are deduped by sha256.

### `list`

```
spec-analyze list --db <path>
```

Prints the labels stored in the database with iteration and binary counts.

### `overhead` / `size` / `codesize`

```
spec-analyze overhead --db <path> --baseline <label> [target-label...]
spec-analyze size     --db <path> --baseline <label> [target-label...]
spec-analyze codesize --db <path> --baseline <label> [target-label...]
```

All three share the same shape. Each prints a CSV table of per-benchmark
percent overheads vs the baseline, with a `geomean` row at the end. With no
target labels, every non-baseline label in the DB is used. With a single
target, output collapses to bare `<bench>,<pct>` lines (no header).

- `overhead`: mean `reported_time` across base-tune iterations whose
  per-iteration `valid == "S"`.
- `size`: total binary file size.
- `codesize`: sum of ELF sections with `SHF_ALLOC | SHF_EXECINSTR` (`.text`,
  `.init`, `.fini`, etc.) — i.e. actually executable code, excluding rodata,
  data, and alignment padding.

The geomean is computed as `exp(mean(log(ratio_i))) − 1`, expressed as a
percentage, where `ratio_i = target_value_i / baseline_value_i`. Benchmarks
missing from a target (or with no valid iterations) are excluded from that
target's geomean and listed on stderr.

The benchmark suffix (`_r`, `_s`, `_fr`, `_fs`, `_ir`, `_is`) is stripped in
output.

## Database layout

```
<db>/
  <label>/
    data.json         {sources, iterations, binaries}
    binaries/         only present if --copy-binaries was used
      <benchmark>     copied executable
```

`data.json` stores the parsed rsf data plus, per binary, the source path,
file size, sha256, and ELF code size.

## Example

```
$ spec-analyze import --db ./db 184 185 186
$ spec-analyze list --db ./db
$ spec-analyze overhead --db ./db --baseline native-clang-64
$ spec-analyze codesize --db ./db --baseline native-clang-64 lfi-large-clang-64
```

# AI

This tool was written by Claude.
