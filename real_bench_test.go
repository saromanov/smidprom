package smidprom

import (
	"bytes"
	"os"
	"testing"
)

// BenchmarkExposition measures parsing a captured Prometheus exposition.
func BenchmarkExposition(b *testing.B) {
	path := os.Getenv("SIMDPROM_BENCH_FILE")
	if path == "" {
		b.Skip("set SIMDPROM_BENCH_FILE to a Prometheus text capture")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	for _, stream := range []bool{false, true} {
		name := "Buffer"
		if stream {
			name = "Reader"
		}
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			count := 0
			for b.Loop() {
				var p *Parser
				if stream {
					p = NewReader(bytes.NewReader(data))
				} else {
					p = NewParser(data)
				}
				count = 0
				for p.Next() {
					if _, err := p.Value(); err != nil {
						b.Fatal(err)
					}
					count++
				}
				if p.Err() != nil {
					b.Fatal(p.Err())
				}
			}
			if count == 0 {
				b.Fatal("no samples")
			}
			b.ReportMetric(float64(count), "samples/op")
		})
	}
}
