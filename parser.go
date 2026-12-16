package smidprom

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"
	"unicode/utf8"
)

// Parser iterates over samples. Treat returned slices as read-only.
// With a reader they are valid until the next call to Next.
type Parser struct {
	rest, name, labels, value, timestamp []byte
	reader                               *bufio.Reader
	asciiLine                            bool
	pending                              error
	openMetrics, eof                     bool
	exemplar                             Exemplar
	hasExemplar                          bool
	line                                 int
	err                                  error
}

func NewParser(data []byte) *Parser { return &Parser{rest: data} }
func (p *Parser) Name() []byte      { return p.name }
func (p *Parser) RawValue() []byte  { return p.value }
func (p *Parser) Value() (float64, error) {
	// Single-digit counters and gauges are common in scrape responses.
	if len(p.value) == 1 && digit(p.value[0]) {
		return float64(p.value[0] - '0'), nil
	}
	return strconv.ParseFloat(string(p.value), 64)
}
func (p *Parser) RawTimestamp() []byte { return p.timestamp }
func (p *Parser) Err() error           { return p.err }

func space(c byte) bool { return c == ' ' || c == '\t' }

func trim(s []byte) []byte {
	for len(s) > 0 && space(s[0]) {
		s = s[1:]
	}
	for len(s) > 0 && space(s[len(s)-1]) {
		s = s[:len(s)-1]
	}
	return s
}

func token(s []byte) ([]byte, []byte) {
	for i, c := range s {
		if space(c) {
			return s[:i], trim(s[i:])
		}
	}
	return s, nil
}

// NewReader parses Prometheus text incrementally.
func NewReader(r io.Reader) *Parser { return &Parser{reader: bufio.NewReader(r)} }

// NewOpenMetrics parses OpenMetrics 1.0 text from a buffer.
func NewOpenMetrics(data []byte) *Parser { return &Parser{rest: data, openMetrics: true} }

// NewOpenMetricsReader parses OpenMetrics 1.0 text incrementally.
func NewOpenMetricsReader(r io.Reader) *Parser {
	return &Parser{reader: bufio.NewReader(r), openMetrics: true}
}

func (p *Parser) readLine() ([]byte, error) {
	if p.reader == nil {
		if len(p.rest) == 0 {
			return nil, io.EOF
		}
		i, clean := scanLine(p.rest)
		p.asciiLine = clean
		if i >= 0 {
			row := p.rest[:i+1]
			p.rest = p.rest[i+1:]
			return row, nil
		}
		row := p.rest
		p.rest = nil
		return row, nil
	}
	if p.pending != nil {
		return nil, p.pending
	}
	row, err := p.reader.ReadSlice('\n')
	if err == bufio.ErrBufferFull {
		full := append([]byte(nil), row...)
		for err == bufio.ErrBufferFull {
			row, err = p.reader.ReadSlice('\n')
			full = append(full, row...)
		}
		row = full
	}
	if len(row) > 0 {
		p.pending = err
		return row, nil
	}
	return nil, err
}

// Next advances to the next sample. Read Err after iteration.
func (p *Parser) Next() bool {
	for p.err == nil {
		row, err := p.readLine()
		if errors.Is(err, io.EOF) {
			if p.openMetrics && !p.eof {
				p.err = fmt.Errorf("openmetrics: missing # EOF after line %d", p.line)
			}
			return false
		}
		if err != nil {
			p.err = fmt.Errorf("line %d: %w", p.line+1, err)
			return false
		}
		p.line++
		if p.eof {
			return p.fail("data after # EOF")
		}
		row = bytes.TrimSuffix(row, []byte("\n"))
		if !p.openMetrics {
			row = bytes.TrimSuffix(row, []byte("\r"))
		}
		if !p.asciiLine && (!utf8.Valid(row) || bytes.IndexByte(row, '\r') >= 0) {
			return p.fail("invalid text")
		}
		if p.openMetrics && bytes.Equal(row, []byte("# EOF")) {
			p.eof = true
			continue
		}
		row = trim(row)
		if len(row) == 0 {
			if p.openMetrics {
				return p.fail("blank OpenMetrics line")
			}
			continue
		}
		if row[0] == '#' {
			if !validMetadata(row, p.openMetrics) {
				return p.fail("malformed metadata")
			}
			continue
		}
		if p.parse(row) {
			return true
		}
		return p.fail("malformed sample")
	}
	return false
}

func (p *Parser) fail(reason string) bool {
	p.err = fmt.Errorf("line %d: %s", p.line, reason)
	return false
}

func (p *Parser) parse(row []byte) bool {
	p.labels, p.timestamp, p.hasExemplar = nil, nil, false
	i := metricEnd(row)
	if i == 0 || i == len(row) || row[i] != '{' && !space(row[i]) {
		return false
	}
	p.name = row[:i]
	tail := row[i:]
	if tail[0] == '{' {
		var ok bool
		p.labels, tail, ok = labelSet(tail)
		if !ok || len(tail) == 0 || (tail[0] != ' ' && tail[0] != '\t') {
			return false
		}
	}
	p.value, tail = token(trim(tail))
	if !validNumber(p.value) {
		return false
	}
	if len(tail) > 0 && tail[0] != '#' {
		p.timestamp, tail = token(tail)
		if p.openMetrics {
			if !validDecimal(p.timestamp) {
				return false
			}
		} else if _, err := strconv.ParseInt(string(p.timestamp), 10, 64); err != nil {
			return false
		}
	}
	if len(tail) == 0 {
		return true
	}
	if !p.openMetrics || !bytes.HasPrefix(tail, []byte("# ")) {
		return false
	}
	p.exemplar, p.hasExemplar = parseExemplar(tail[2:])
	return p.hasExemplar
}

func labelSet(s []byte) (labels, tail []byte, ok bool) {
	if len(s) == 0 || s[0] != '{' {
		return nil, nil, false
	}
	start := s[1:]
	rest := trim(start)
	var seen [8][]byte
	names := seen[:0]
	for len(rest) > 0 && rest[0] != '}' {
		name, _, next, ok := readLabel(rest)
		if !ok || len(next) == 0 {
			return nil, nil, false
		}
		for _, prior := range names {
			if bytes.Equal(name, prior) {
				return nil, nil, false
			}
		}
		names = append(names, name)
		rest = next
		if rest[0] == ',' {
			rest = trim(rest[1:])
			continue
		}
		if rest[0] != '}' {
			return nil, nil, false
		}
	}
	if len(rest) == 0 {
		return nil, nil, false
	}
	return start[:len(start)-len(rest)], rest[1:], true
}

func readLabel(s []byte) (name, value, rest []byte, ok bool) {
	i := bytes.IndexByte(s, '=')
	if i <= 0 {
		return
	}
	name = trim(s[:i])
	if !validLabelName(name) {
		return
	}
	s = trim(s[i+1:])
	if len(s) == 0 || s[0] != '"' {
		return
	}
	s = s[1:]
	offset := 0
	for offset < len(s) {
		next := quoteSpecial(s[offset:])
		if next < 0 {
			return nil, nil, nil, false
		}
		i := offset + next
		if s[i] == '"' {
			return name, s[:i], trim(s[i+1:]), true
		}
		if i+1 >= len(s) || (s[i+1] != 'n' && s[i+1] != '"' && s[i+1] != '\\') {
			return nil, nil, nil, false
		}
		offset = i + 2
	}
	return nil, nil, nil, false
}

func quoteSpecialScalar(s []byte) int {
	for i, c := range s {
		if c == '"' || c == '\\' {
			return i
		}
	}
	return -1
}

// RawLabel returns the quoted value's contents with escapes preserved.
func (p *Parser) RawLabel(key string) ([]byte, bool) {
	return lookupLabel(p.labels, key)
}

func lookupLabel(labels []byte, key string) ([]byte, bool) {
	for s := trim(labels); len(s) > 0; {
		name, value, rest, ok := readLabel(s)
		if !ok {
			break
		}
		if string(name) == key {
			return value, true
		}
		if len(rest) == 0 {
			break
		}
		s = trim(rest[1:])
	}
	return nil, false
}
