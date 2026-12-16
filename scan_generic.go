//go:build !amd64 || !goexperiment.simd

package smidprom

import "bytes"

func scanLine(data []byte) (int, bool) { return bytes.IndexByte(data, '\n'), false }

func identifierPrefix([]byte, bool) int { return 0 }
func quoteSpecial(s []byte) int         { return quoteSpecialScalar(s) }
