//go:build amd64 && goexperiment.simd

package smidprom

import (
	"bytes"
	"math/bits"
	"simd/archsimd"
)

// Scan for LF and verify that the bytes before it are ASCII without CR.
// Non-ASCII and CR rows go through the shared validation path.
func scanLine(data []byte) (int, bool) {
	if archsimd.X86.AVX512() && len(data) >= 64 {
		return scanLine64(data)
	}
	if !archsimd.X86.AVX2() {
		return bytes.IndexByte(data, '\n'), false
	}
	lf := archsimd.BroadcastUint8x32('\n')
	cr := archsimd.BroadcastUint8x32('\r')
	zero := archsimd.BroadcastInt8x32(0)
	clean := true
	offset := 0
	for len(data) >= 32 {
		block := archsimd.LoadUint8x32(data)
		end := block.Equal(lf).ToBits()
		special := block.Equal(cr).ToBits() | block.AsInt8x32().Less(zero).ToBits()
		if end != 0 {
			first := end & -end
			return offset + bits.TrailingZeros32(first), clean && special&(first-1) == 0
		}
		clean = clean && special == 0
		offset += 32
		data = data[32:]
	}
	for i, c := range data {
		if c == '\n' {
			return offset + i, clean
		}
		clean = clean && c != '\r' && c < 128
	}
	return -1, clean
}

func scanLine64(data []byte) (int, bool) {
	lf := archsimd.BroadcastUint8x64('\n')
	cr := archsimd.BroadcastUint8x64('\r')
	zero := archsimd.BroadcastInt8x64(0)
	clean := true
	offset := 0
	for len(data) >= 64 {
		block := archsimd.LoadUint8x64(data)
		end := block.Equal(lf).ToBits()
		special := block.Equal(cr).ToBits() | block.AsInt8x64().Less(zero).ToBits()
		if end != 0 {
			first := end & -end
			return offset + bits.TrailingZeros64(first), clean && special&(first-1) == 0
		}
		clean = clean && special == 0
		offset += 64
		data = data[64:]
	}
	for i, c := range data {
		if c == '\n' {
			return offset + i, clean
		}
		clean = clean && c != '\r' && c < 128
	}
	return -1, clean
}

func identifier32(s []byte, metric bool) int {
	v := archsimd.BroadcastUint8x32
	for i := 0; i+32 <= len(s); i += 32 {
		b := archsimd.LoadUint8x32(s[i:])
		valid := b.Or(v(' ')).Sub(v('a')).LessEqual(v('z'-'a')).ToBits() | b.Sub(v('0')).LessEqual(v(9)).ToBits() | b.Equal(v('_')).ToBits()
		if metric {
			valid |= b.Equal(v(':')).ToBits()
		}
		mask := ^valid
		if mask != 0 {
			return i + bits.TrailingZeros32(mask)
		}
	}
	return len(s) &^ (32 - 1)
}

func quote32(s []byte) int {
	v := archsimd.BroadcastUint8x32
	for i := 0; i+32 <= len(s); i += 32 {
		b := archsimd.LoadUint8x32(s[i:])
		mask := b.Equal(v('"')).ToBits() | b.Equal(v('\\')).ToBits()
		if mask != 0 {
			return i + bits.TrailingZeros32(mask)
		}
	}
	return len(s) &^ (32 - 1)
}

func identifier64(s []byte, metric bool) int {
	v := archsimd.BroadcastUint8x64
	for i := 0; i+64 <= len(s); i += 64 {
		b := archsimd.LoadUint8x64(s[i:])
		valid := b.Or(v(' ')).Sub(v('a')).LessEqual(v('z'-'a')).ToBits() | b.Sub(v('0')).LessEqual(v(9)).ToBits() | b.Equal(v('_')).ToBits()
		if metric {
			valid |= b.Equal(v(':')).ToBits()
		}
		mask := ^valid
		if mask != 0 {
			return i + bits.TrailingZeros64(mask)
		}
	}
	return len(s) &^ (64 - 1)
}

func quote64(s []byte) int {
	v := archsimd.BroadcastUint8x64
	for i := 0; i+64 <= len(s); i += 64 {
		b := archsimd.LoadUint8x64(s[i:])
		mask := b.Equal(v('"')).ToBits() | b.Equal(v('\\')).ToBits()
		if mask != 0 {
			return i + bits.TrailingZeros64(mask)
		}
	}
	return len(s) &^ (64 - 1)
}

func identifierPrefix(s []byte, metric bool) int {
	if len(s) >= 64 && archsimd.X86.AVX512() {
		return identifier64(s, metric)
	}
	if len(s) >= 32 && archsimd.X86.AVX2() {
		return identifier32(s, metric)
	}
	return 0
}

func quoteSpecial(s []byte) int {
	n := 0
	if len(s) >= 64 && archsimd.X86.AVX512() {
		n = quote64(s)
	} else if len(s) >= 32 && archsimd.X86.AVX2() {
		n = quote32(s)
	}
	i := quoteSpecialScalar(s[n:])
	if i < 0 {
		return -1
	}
	return n + i
}
