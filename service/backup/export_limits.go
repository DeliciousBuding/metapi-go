package backup

import (
	"fmt"
	"unicode/utf8"
)

var (
	MaxExportRowsPerTable = 50_000
	MaxExportCellBytes    = 4 << 20
	MaxExportPayloadBytes = int64(64 << 20)
)

type ExportLimitError struct {
	message string
}

func (e ExportLimitError) Error() string {
	return e.message
}

// truncateExportCell replaces a value that exceeds the per-cell export limit
// with a bounded, clearly marked prefix. The previous behaviour aborted the
// entire export (and every scheduled WebDAV backup) on a single oversized
// cell, which turned one poisoned row into a persistent backup outage.
func truncateExportCell(value any) (any, bool) {
	if MaxExportCellBytes <= 0 {
		return value, false
	}
	var s string
	switch v := value.(type) {
	case string:
		s = v
	case []byte:
		s = string(v)
	default:
		return value, false
	}
	if len(s) <= MaxExportCellBytes {
		return value, false
	}
	marker := fmt.Sprintf("\n…[truncated by metapi: original %d bytes]", len(s))
	keep := MaxExportCellBytes - len(marker)
	if keep < 0 {
		keep = 0
	}
	// Do not cut a multi-byte rune in half.
	for keep > 0 && !utf8.RuneStart(s[keep]) {
		keep--
	}
	return s[:keep] + marker, true
}

func estimateJSONRowBytes(row map[string]any) int64 {
	if len(row) == 0 {
		return 2
	}
	var total int64 = 2 // object braces
	first := true
	for key, value := range row {
		if !first {
			total++ // comma
		}
		first = false
		total += estimateJSONStringBytes(key)
		total++ // colon
		total += estimateJSONValueBytes(value)
	}
	return total
}

func estimateJSONValueBytes(value any) int64 {
	switch v := value.(type) {
	case nil:
		return 4
	case bool:
		if v {
			return 4
		}
		return 5
	case string:
		return estimateJSONStringBytes(v)
	case []byte:
		return estimateJSONStringBytes(string(v))
	case int:
		return estimateSignedDecimalBytes(int64(v))
	case int8:
		return estimateSignedDecimalBytes(int64(v))
	case int16:
		return estimateSignedDecimalBytes(int64(v))
	case int32:
		return estimateSignedDecimalBytes(int64(v))
	case int64:
		return estimateSignedDecimalBytes(v)
	case uint:
		return estimateUnsignedDecimalBytes(uint64(v))
	case uint8:
		return estimateUnsignedDecimalBytes(uint64(v))
	case uint16:
		return estimateUnsignedDecimalBytes(uint64(v))
	case uint32:
		return estimateUnsignedDecimalBytes(uint64(v))
	case uint64:
		return estimateUnsignedDecimalBytes(v)
	default:
		return 128
	}
}

func estimateJSONStringBytes(value string) int64 {
	var total int64 = 2 // quotes
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '"', '\\':
			total += 2
		case '\b', '\f', '\n', '\r', '\t':
			total += 2
		case '<', '>', '&':
			total += 6
		default:
			if value[i] < 0x20 {
				total += 6
			} else {
				total++
			}
		}
	}
	return total
}

func estimateSignedDecimalBytes(value int64) int64 {
	if value < 0 {
		if value == -1<<63 {
			return 20
		}
		return 1 + estimateUnsignedDecimalBytes(uint64(-value))
	}
	return estimateUnsignedDecimalBytes(uint64(value))
}

func estimateUnsignedDecimalBytes(value uint64) int64 {
	var digits int64 = 1
	for value >= 10 {
		value /= 10
		digits++
	}
	return digits
}

func addEstimatedPayloadBytes(total *int64, delta int64) error {
	if total == nil {
		return nil
	}
	*total += delta
	if MaxExportPayloadBytes > 0 && *total > MaxExportPayloadBytes {
		return ExportLimitError{
			message: fmt.Sprintf("backup export exceeds max payload of %d bytes", MaxExportPayloadBytes),
		}
	}
	return nil
}
