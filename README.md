# smidprom

smidprom is an experimental Go library for parsing Prometheus text and
OpenMetrics 1.0 expositions. It supports byte slices and buffered readers,
with optional SIMD acceleration on amd64. It has no third-party dependencies.

## Quick start

Requires Go 1.27.5. From your Go module, install the package with:

```sh
go get github.com/saromanov/smidprom
```

Import `github.com/saromanov/smidprom` to iterate over the bytes from a
Prometheus scrape and decode values on demand.

```go
p := smidprom.NewParser(data)
for p.Next() {
    if method, ok := p.RawLabel("method"); ok {
        value, err := p.Value()
        if err != nil {
            return err
        }
        consume(method, value)
    }
}
return p.Err()
```

Use `NewReader(r)` for incremental Prometheus text parsing. The reader path
buffers a line at a time, including lines larger than the internal buffer.
Returned slices from a reader are valid until the next call to `Next`.

Use `NewOpenMetrics(data)` or `NewOpenMetricsReader(r)` for OpenMetrics 1.0
text. Read `Exemplar()` on each sample and always check `Err()` after the loop,
including for a missing `# EOF` or content after it.

The parser checks legacy ASCII identifiers, UTF-8, numeric syntax, label
escapes, duplicate labels, and metadata directive syntax. It skips metadata
after validation. It does not enforce metric-family semantics such as metadata
ordering, sample uniqueness across lines, or histogram consistency. Quoted
UTF-8 identifiers and OpenMetrics 2.0 are outside the current scope.
`RawLabel` preserves backslash escapes.

## SIMD builds

Run `go test ./...` for the standard path and
`GOEXPERIMENT=simd go test ./...` for the optional amd64 SIMD paths
which select AVX-512 or AVX2 at runtime. Reader constructors use buffered I/O.

## Benchmarks

Point the benchmark at a captured Prometheus text exposition.

```sh
export SIMDPROM_BENCH_FILE=/path/to/prometheus.txt
go test -run '^$' -bench '^BenchmarkExposition$' -count=5
GOEXPERIMENT=simd go test -run '^$' -bench '^BenchmarkExposition$' -count=5
GOEXPERIMENT=simd GODEBUG=cpu.avx2=off,cpu.avx512f=off go test -run '^$' -bench '^BenchmarkExposition$' -count=5
```

The benchmark reads the file before timing and decodes each sample value.
The buffer and reader variants share the same input. Only the buffer
variant can use SIMD to find line boundaries and check for ASCII and carriage returns in the same pass. Both APIs can use SIMD for identifier prefixes and quoted label values.


On one pinned AMD EPYC 9V74 core, a 64 MiB corpus assembled from 13 real
Prometheus 3.17.0 scrapes reached 775 MB/s with AVX2. Each pass parsed 516,316
samples and converted their values to float64, with zero measured allocations.
The figure is the median of six runs. AVX-512 compiled successfully and still
needs runtime validation on compatible hardware.

## License

[MIT](LICENSE)
