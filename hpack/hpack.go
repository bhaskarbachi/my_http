package hpack

import (
	"encoding/binary"
	"errors"
	"fmt"
)

var ErrEmptyPayload = errors.New("empty payload")
var ErrDecodeInteger = errors.New("failed to decode integer")
var ErrInvalidHeaderIndex = errors.New("invalid header index")
var ErrNotImplemented = errors.New("not implemented yet")

const (
	// HPACK static table Indices
	// 0x40 is the mask for Literal Header Field with Incremental Indexing
	HpackAuthority   uint8 = 0x40 | 1 // Index 1: :authority
	HpackMethodGet   uint8 = 0x82     // Index 2: :method: GET
	HpackPathRoot    uint8 = 0x84     // Index 4: :path: /
	HpackSchemeHttps uint8 = 0x87     // Index 7: :scheme: https
)

// HeaderField represents a header field with a name and value.
type HeaderField struct {
	Name, Value string
}

// StaticTable is the predefined, unchangeable table of header fields, as defined in RFC 7541 Appendix A.
var StaticTable = []HeaderField{
	{Name: ":authority", Value: ""},
	{Name: ":method", Value: "GET"},
	{Name: ":method", Value: "POST"},
	{Name: ":path", Value: "/"},
	{Name: ":path", Value: "/index.html"},
	{Name: ":scheme", Value: "http"},
	{Name: ":scheme", Value: "https"},
	{Name: ":status", Value: "200"},
	{Name: ":status", Value: "204"},
	{Name: ":status", Value: "206"},
	{Name: ":status", Value: "304"},
	{Name: ":status", Value: "400"},
	{Name: ":status", Value: "404"},
	{Name: ":status", Value: "500"},
	{Name: "accept-charset", Value: ""},
	{Name: "accept-encoding", Value: "gzip, deflate"},
	{Name: "accept-language", Value: ""},
	{Name: "accept-ranges", Value: ""},
	{Name: "accept", Value: ""},
	{Name: "access-control-allow-origin", Value: ""},
	{Name: "age", Value: ""},
	{Name: "allow", Value: ""},
	{Name: "authorization", Value: ""},
	{Name: "cache-control", Value: ""},
	{Name: "content-disposition", Value: ""},
	{Name: "content-encoding", Value: ""},
	{Name: "content-language", Value: ""},
	{Name: "content-length", Value: ""},
	{Name: "content-location", Value: ""},
	{Name: "content-range", Value: ""},
	{Name: "content-type", Value: ""},
	{Name: "cookie", Value: ""},
	{Name: "date", Value: ""},
	{Name: "etag", Value: ""},
	{Name: "expect", Value: ""},
	{Name: "expires", Value: ""},
	{Name: "from", Value: ""},
	{Name: "host", Value: ""},
	{Name: "if-match", Value: ""},
	{Name: "if-modified-since", Value: ""},
	{Name: "if-none-match", Value: ""},
	{Name: "if-range", Value: ""},
	{Name: "if-unmodified-since", Value: ""},
	{Name: "last-modified", Value: ""},
	{Name: "link", Value: ""},
	{Name: "location", Value: ""},
	{Name: "max-forwards", Value: ""},
	{Name: "proxy-authenticate", Value: ""},
	{Name: "proxy-authorization", Value: ""},
	{Name: "range", Value: ""},
	{Name: "referer", Value: ""},
	{Name: "refresh", Value: ""},
	{Name: "retry-after", Value: ""},
	{Name: "server", Value: ""},
	{Name: "set-cookie", Value: ""},
	{Name: "strict-transport-security", Value: ""},
	{Name: "transfer-encoding", Value: ""},
	{Name: "user-agent", Value: ""},
	{Name: "vary", Value: ""},
	{Name: "via", Value: ""},
	{Name: "www-authenticate", Value: ""},
}

var (
	staticTableMap = make(map[HeaderField]int)
)

func init() {
	for i, hf := range StaticTable {
		staticTableMap[hf] = i + 1
	}
}

type HPACKDecoder struct{}

func NewHPACKDecoder() *HPACKDecoder {
	return &HPACKDecoder{}
}

func (h *HPACKDecoder) Header(i int) (HeaderField, bool) {
	if i <= 0 {
		return HeaderField{}, false
	}
	staticIndex := i - 1 //adjusted for zero based index
	if staticIndex < len(StaticTable) {
		return StaticTable[staticIndex], true
	}
	return HeaderField{}, false
}

func (h *HPACKDecoder) Decode(payload []byte) error {
	if len(payload) == 0 {
		return ErrEmptyPayload
	}

	for len(payload) > 0 {
		b := payload[0]

		// check flag
		// top bit is 1 → indexed field
		if b&128 == 128 {
			index, n := decodeInt(payload, 7)
			if n < 0 {
				return ErrDecodeInteger
			}

			payload = payload[n:]

			header, ok := h.Header(index)
			if !ok {
				return ErrInvalidHeaderIndex
			}
			fmt.Printf("  [Header] %s: %s\n", header.Name, header.Value)
		} else {
			return ErrNotImplemented
		}
	}

	return nil
}

// decodeInt decode var-length integer from byte slice.
// returns a decode integer the number of bytes it consumed.
// -1 for not consumed anything
func decodeInt(payload []byte, n int) (int, int) {
	if len(payload) == 0 {
		return 0, -1
	}

	// remove top bit(which is flag)
	mask := (1 << n) - 1 // mask is max value n bits can hold
	i := int(payload[0]) & mask
	// i should be less than mask otherwise it means need to read additional bytes
	if i < mask {
		return i, 1
	}

	// runs when the value is >= mask (127 for n=7, 31 for n=5)
	val, bytesRead := binary.Uvarint(payload[1:])
	if bytesRead <= 0 {
		//incorrect payload
		return 0, -1
	}

	return i + int(val), 1 + bytesRead
}
