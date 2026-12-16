package smidprom

import "bytes"

func digit(c byte) bool { return '0' <= c && c <= '9' }

// A colon belongs only to metric names. Digits are legal after byte zero.
var metricByte = func() [256]bool {
	var table [256]bool
	for i := range table {
		c := byte(i)
		table[i] = c == '_' || c == ':' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || digit(c)
	}
	return table
}()

// metricEnd validates the identifier while locating its delimiter.
func metricEnd(s []byte) int {
	if len(s) == 0 || digit(s[0]) {
		return 0
	}
	n := identifierPrefix(s, true)
	for i, c := range s[n:] {
		if !metricByte[c] {
			return n + i
		}
	}
	return len(s)
}

func validLabelName(s []byte) bool {
	if len(s) == 0 || digit(s[0]) {
		return false
	}
	for _, c := range s[identifierPrefix(s, false):] {
		if !metricByte[c] || c == ':' {
			return false
		}
	}
	return true
}

func validDecimal(s []byte) bool {
	end := decimalEnd(s)
	return end != 0 && end == len(s)
}

func numberToken(s []byte) (value, tail []byte) {
	if end := decimalEnd(s); end != 0 {
		if end == len(s) || space(s[end]) {
			return s[:end], skipSpace(s[end:])
		}
		return nil, nil
	}
	value, tail = token(s)
	switch string(value) {
	case "NaN", "Inf", "+Inf", "-Inf":
		return value, tail
	}
	return nil, nil
}

func decimalEnd(s []byte) int {
	i := 0
	if len(s) > 0 && (s[0] == '-' || s[0] == '+') {
		i++
	}
	start := i
	for i < len(s) && digit(s[i]) {
		i++
	}
	digits := i - start
	if i < len(s) && s[i] == '.' {
		i++
		start := i
		for i < len(s) && digit(s[i]) {
			i++
		}
		digits += i - start
	}
	if digits == 0 {
		return 0
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '-' || s[i] == '+') {
			i++
		}
		start := i
		for i < len(s) && digit(s[i]) {
			i++
		}
		if i == start {
			return 0
		}
	}
	return i
}

func validMetadata(row []byte, om bool) bool {
	kind, tail := token(trim(row[1:]))
	switch string(kind) {
	case "HELP", "TYPE":
	case "UNIT":
		if !om {
			return true
		}
	default:
		return !om
	}
	end := metricEnd(tail)
	if end == 0 || end < len(tail) && !space(tail[end]) {
		return false
	}
	name, body := tail[:end], trim(tail[end:])
	switch string(kind) {
	case "HELP":
		for {
			i := bytes.IndexByte(body, '\\')
			if i < 0 {
				return true
			}
			body = body[i+1:]
			if len(body) == 0 || (body[0] != '\\' && body[0] != 'n' && (!om || body[0] != '"')) {
				return false
			}
			body = body[1:]
		}
	case "UNIT":
		return len(body) == 0 || validLabelName(body) && len(name) > len(body) && name[len(name)-len(body)-1] == '_' && bytes.HasSuffix(name, body)
	default:
		switch string(body) {
		case "counter", "gauge", "histogram", "summary":
			return true
		case "untyped":
			return !om
		case "unknown", "info", "stateset", "gaugehistogram":
			return om
		}
		return false
	}
}

// Exemplar exposes the raw fields of an OpenMetrics exemplar.
type Exemplar struct {
	labels                 []byte
	RawValue, RawTimestamp []byte
}

func (e Exemplar) RawLabel(key string) ([]byte, bool) { return lookupLabel(e.labels, key) }
func (p *Parser) Exemplar() (Exemplar, bool)          { return p.exemplar, p.hasExemplar }

func parseExemplar(s []byte) (Exemplar, bool) {
	labels, tail, ok := labelSet(s)
	if !ok || len(tail) == 0 || (tail[0] != ' ' && tail[0] != '\t') {
		return Exemplar{}, false
	}
	value, tail := numberToken(skipSpace(tail))
	timestamp, extra := token(tail)
	if len(value) == 0 || len(extra) > 0 || len(timestamp) > 0 && !validDecimal(timestamp) {
		return Exemplar{}, false
	}
	return Exemplar{labels: labels, RawValue: value, RawTimestamp: timestamp}, true
}
