# smidprom

[![Go CI](https://github.com/saromanov/smidprom/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/saromanov/smidprom/actions/workflows/ci.yml)
[![Go package documentation](https://pkg.go.dev/badge/github.com/saromanov/smidprom.svg)](https://pkg.go.dev/github.com/saromanov/smidprom)

An experimental Go parser for Prometheus text and OpenMetrics 1.0 expositions.
It iterates over samples from a byte slice or an `io.Reader`, decodes values
on demand, and supports optional AVX2 and AVX-512 acceleration on amd64.
It has no third-party dependencies.

## Install

Requires Go 1.27.5. Run this from your Go module.

```sh
go get github.com/saromanov/smidprom
```

## Usage

```go
package main

import (
	"fmt"
	"log"

	"github.com/saromanov/smidprom"
)

func main() {
	data := []byte("http_requests_total{method=\"GET\"} 42\n")
	p := smidprom.NewParser(data)
	for p.Next() {
		value, err := p.Value()
		if err != nil {
			log.Fatal(err)
		}
		method, _ := p.RawLabel("method")
		fmt.Printf("%s %s %g\n", p.Name(), method, value)
	}
	if err := p.Err(); err != nil {
		log.Fatal(err)
	}
}
```

| Input | Prometheus text | OpenMetrics 1.0 |
| --- | --- | --- |
| Byte slice | `NewParser(data)` | `NewOpenMetrics(data)` |
| Reader | `NewReader(r)` | `NewOpenMetricsReader(r)` |

Treat returned slices as read-only. With the reader APIs, copy slices you
need to retain past the next call to `Next()`. `RawLabel` preserves backslash
escapes. Use `Exemplar()` to access an OpenMetrics sample's exemplar.

The parser validates sample syntax and metadata directives, skips metadata
after validation, and checks for the OpenMetrics `# EOF` marker. Metric-family
semantics such as histogram consistency and sample uniqueness across lines,
quoted UTF-8 identifiers, and OpenMetrics 2.0 are outside its scope.

## SIMD

Build or test with `GOEXPERIMENT=simd` to enable runtime selection of AVX-512,
AVX2, or scalar code on amd64. A standard build uses the scalar implementation.
Both APIs can use SIMD for identifier prefixes and quoted label values. The
byte-slice API also uses SIMD to find line endings and check for non-ASCII
bytes and carriage returns in the same pass.

## Benchmarks

`BenchmarkExposition` validates the input and converts every sample value to
`float64`. It loads the corpus before timing. `Buffer` parses the byte slice
directly and `Reader` uses an in-memory `bytes.Reader`.

Median throughput from six paired repeats per configuration on one pinned AMD
EPYC 9V45 logical CPU using Go 1.27.5. Each pass parsed 523,271 samples from a
67,636,774-byte corpus built by repeating 13 Prometheus 3.17.0 scrapes.
[GitHub Actions run and benchmark commands](https://github.com/saromanov/smidprom/actions/runs/49747680584)

| Build | Buffer before → after (MB/s) | Reader before → after (MB/s) |
| --- | ---: | ---: |
| Standard | 1,286.01 → 1,311.40 (+2.0%) | 1,201.03 → 1,238.44 (+3.1%) |
| SIMD build, scalar fallback | 1,091.91 → 1,120.62 (+2.6%) | 1,085.63 → 1,120.92 (+3.3%) |
| AVX2 | 1,596.92 → 1,699.64 (+6.4%) | 1,286.19 → 1,299.14 (+1.0%) |
| AVX-512 | 1,641.85 → 1,713.43 (+4.4%) | 1,291.50 → 1,300.88 (+0.7%) |

Each percentage compares the unescaped label optimization (`425c5e9`) with
its baseline (`bbe8dcf`) in the same build configuration. The Reader median
gains are small relative to the spread of repeated measurements. All runs
recorded 0 allocations per pass for Buffer and 3 allocations (4,240 bytes) for
Reader.

To benchmark your own scrape, run these commands from the repository root.
Use the same file for each build. The second command selects the best
available SIMD path at runtime. The third caps it at AVX2.

```sh
export SIMDPROM_BENCH_FILE=/absolute/path/to/prometheus.txt
GOEXPERIMENT= go test -run '^$' -bench '^BenchmarkExposition$' -benchmem -count=6 -cpu=1
GOEXPERIMENT=simd go test -run '^$' -bench '^BenchmarkExposition$' -benchmem -count=6 -cpu=1
GOEXPERIMENT=simd GODEBUG=cpu.avx512f=off go test -run '^$' -bench '^BenchmarkExposition$' -benchmem -count=6 -cpu=1
```

## License

[MIT](LICENSE)
