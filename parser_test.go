package smidprom

import (
	"bytes"
	"strings"
	"testing"
	"testing/iotest"
)

func TestParser(t *testing.T) {
	p := NewParser([]byte("# TYPE requests counter\r\n\nrequests{path=\"/a,b}c\",note=\"a\\\"b\"} 42 100\r\nup 1"))
	if !p.Next() || string(p.Name()) != "requests" || string(p.RawTimestamp()) != "100" {
		t.Fatalf("first sample: %v", p.Err())
	}
	if label, ok := p.RawLabel("note"); !ok || string(label) != `a\"b` {
		t.Fatalf("note = %q", label)
	}
	if n, err := p.Value(); n != 42 || err != nil {
		t.Fatalf("value = %v, %v", n, err)
	}
	if !p.Next() || string(p.Name()) != "up" || p.RawTimestamp() != nil || p.Next() || p.Err() != nil {
		t.Fatalf("second sample: %v", p.Err())
	}
}

func TestLabelBoundaries(t *testing.T) {
	p := NewParser([]byte(`m{ a = "b=1,\"}", b_2 = "ok" , } 1`))
	if !p.Next() {
		t.Fatal(p.Err())
	}
	if got, ok := p.RawLabel("b_2"); !ok || string(got) != "ok" {
		t.Fatalf("b_2 = %q, found = %t", got, ok)
	}
	if _, ok := p.RawLabel("b"); ok {
		t.Fatal("matched a name inside a quoted value")
	}
	for _, name := range []string{"a:b", "a b", "1a", "a"} {
		p := NewParser([]byte(`m{a="1", ` + name + ` = "2"} 1`))
		if p.Next() || p.Err() == nil {
			t.Errorf("accepted invalid or duplicate label %q", name)
		}
	}
}

func TestNumberTokenBoundaries(t *testing.T) {
	for _, value := range []string{"-.5e+2", "1.", "+Inf", "-Inf", "NaN"} {
		p := NewParser([]byte("m " + value + "\t123\n"))
		if !p.Next() || string(p.RawValue()) != value || string(p.RawTimestamp()) != "123" {
			t.Errorf("value %q: got %q with timestamp %q, err=%v", value, p.RawValue(), p.RawTimestamp(), p.Err())
		}
	}
	for _, value := range []string{"1e+", "1#x", "1.2.3", "NaN0", "+Inf0"} {
		p := NewParser([]byte("m " + value + "\n"))
		if p.Next() || p.Err() == nil {
			t.Errorf("accepted malformed number %q", value)
		}
	}
}

func TestMalformed(t *testing.T) {
	p := NewParser([]byte("metric{bad=\"unterminated} 1\n"))
	if p.Next() || p.Err() == nil {
		t.Fatal("expected parse error")
	}
}

func TestIndexLF(t *testing.T) {
	for i := 0; i <= 100; i++ {
		data := bytes.Repeat([]byte{'a'}, 100)
		if i < len(data) {
			data[i] = '\n'
		}
		got, _ := scanLine(data)
		if want := bytes.IndexByte(data, '\n'); got != want {
			t.Fatalf("offset %d: got %d want %d", i, got, want)
		}
	}
}

func BenchmarkParser(b *testing.B) {
	data := bytes.Repeat([]byte("http_requests_total{method=\"GET\",path=\"/api/v1/items\",status=\"200\"} 12345\n"), 1024)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	count := 0
	for b.Loop() {
		p := NewParser(data)
		for p.Next() {
			if _, ok := p.RawLabel("status"); ok {
				count++
			}
		}
		if p.Err() != nil {
			b.Fatal(p.Err())
		}
	}
	if count != b.N*1024 {
		b.Fatalf("parsed %d samples", count)
	}
}

func TestReader(t *testing.T) {
	label := strings.Repeat("x", 9000)
	p := NewReader(iotest.OneByteReader(strings.NewReader("first{long=\"" + label + "\"} 1\r\nlast 2")))
	if !p.Next() {
		t.Fatal(p.Err())
	}
	if raw, ok := p.RawLabel("long"); !ok || string(raw) != label {
		t.Fatal("long label lost")
	}
	if !p.Next() || string(p.Name()) != "last" || p.Next() || p.Err() != nil {
		t.Fatalf("final sample: %v", p.Err())
	}
}

func TestOpenMetrics(t *testing.T) {
	input := "# HELP latency_seconds Example\n# TYPE latency_seconds histogram\n# UNIT latency_seconds seconds\nlatency_seconds_bucket{le=\"1\"} 3 1.25 # {trace_id=\"abc\"} 0.5 1.125\n# EOF\n"
	for _, p := range []*Parser{NewOpenMetrics([]byte(input)), NewOpenMetricsReader(strings.NewReader(input))} {
		if !p.Next() || string(p.RawTimestamp()) != "1.25" {
			t.Fatalf("sample: %v", p.Err())
		}
		e, ok := p.Exemplar()
		trace, labelOK := e.RawLabel("trace_id")
		if !ok || !labelOK || string(trace) != "abc" || string(e.RawValue) != "0.5" || string(e.RawTimestamp) != "1.125" {
			t.Fatalf("exemplar: %+v", e)
		}
		if p.Next() || p.Err() != nil {
			t.Fatalf("end: %v", p.Err())
		}
	}
}

func TestInvalidGrammar(t *testing.T) {
	for _, input := range []string{"9name 1", "name{bad-label=\"v\"} 1", "name{x=\"a\",x=\"b\"} 1", "name 1e", "name 0x1p0", "name 1 1.5", "# TYPE name invalid", "name 1 # {id=\"a\"} 2"} {
		p := NewParser([]byte(input))
		if p.Next() || p.Err() == nil {
			t.Errorf("accepted %q", input)
		}
	}
	for _, input := range []string{"name 1\n", "name 1 # {} 0x1p0\n# EOF\n", "# EOF\nname 1\n"} {
		p := NewOpenMetrics([]byte(input))
		for p.Next() {
		}
		if p.Err() == nil {
			t.Errorf("accepted %q", input)
		}
	}
}

func TestLineValidation(t *testing.T) {
	prefix := "metric{value=\"" + strings.Repeat("x", 64)
	for _, tc := range []struct {
		suffix string
		valid  bool
	}{
		{"é\"} 1\r\nnext 2\n", true},
		{"\"} 1\nnext 2\n", true},
		{"\xff\"} 1\n", false},
		{"\r\"} 1\n", false},
		{"\"} 1\nnext{value=\"\xff\"} 2\n", false},
	} {
		p := NewParser([]byte(prefix + tc.suffix))
		for p.Next() {
		}
		if (p.Err() == nil) != tc.valid {
			t.Errorf("suffix %q: %v", tc.suffix, p.Err())
		}
	}
}

func TestMetricDelimiters(t *testing.T) {
	for _, input := range []string{"a-foo 1", "foo! 2", "# HELP bad.name text", "# TYPE bad-name counter", "x{a:b=\"v\"} 1", "# HELP x bad\\q"} {
		p := NewParser([]byte(input))
		if p.Next() || p.Err() == nil {
			t.Errorf("accepted %q", input)
		}
	}
	p := NewParser([]byte("# HELP :a_1 escaped\\nline\\\\end\n:a_1\t9\n"))
	if !p.Next() || string(p.Name()) != ":a_1" {
		t.Fatalf("valid sample: %v", p.Err())
	}
	if v, err := p.Value(); err != nil || v != 9 {
		t.Fatalf("value %v, error %v", v, err)
	}
}

func TestVectorTokenBoundaries(t *testing.T) {
	for _, n := range []int{31, 32, 33, 63, 64, 65, 129} {
		name := strings.Repeat("a", n)
		valid := name + "{" + name + "=\"" + name + "\\\"end\"} 1\n"
		p := NewParser([]byte(valid))
		if !p.Next() || string(p.Name()) != name {
			t.Fatalf("length %d: %v", n, p.Err())
		}
		if label, ok := p.RawLabel(name); !ok || string(label) != name+"\\\"end" {
			t.Fatalf("length %d: label %q", n, label)
		}
		for _, input := range []string{
			name + "-bad 1",
			name + "{" + name + ":bad=\"value\"} 1",
			name + "{" + name + "=\"" + name + "\\q\"} 1",
		} {
			p := NewParser([]byte(input))
			if p.Next() || p.Err() == nil {
				t.Errorf("accepted %q", input)
			}
		}
	}
}
