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

Median throughput from six repeats per configuration on one pinned AMD EPYC
9V74 logical CPU using Go 1.27.5. The 67,609,280-byte corpus was built by
repeating 13 Prometheus 3.17.0 scrapes and contains 523,271 samples per pass.
[GitHub Actions run and benchmark commands](https://github.com/saromanov/smidprom/actions/runs/49742326407)

| Build | Buffer (MB/s) | Reader (MB/s) |
| --- | ---: | ---: |
| Standard | 1,010.56 | 966.22 |
| AVX2 | 1,327.55 (+31.4%) | 1,024.70 (+6.1%) |
| AVX-512 | 1,394.01 (+37.9%) | 1,046.24 (+8.3%) |

Percentages compare builds of the same revision. In all three builds,
`Buffer` recorded 0 allocations per pass and `Reader` recorded 3 allocations
and 4,240 bytes per pass.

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
