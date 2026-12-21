package hpack

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"

	"golang.org/x/net/http2/hpack"
)

var ErrDecodeInteger = errors.New("failed to decode integer")
var ErrInvalidHeaderIndex = errors.New("invalid header index")
var ErrNotImplemented = errors.New("not implemented yet")

const (
	// Masks for HPACK header field types
	maskIndexed            = 0x80 // 10000000
	maskLiteralIncremental = 0xc0 // 11000000
	maskDynamicTableSize   = 0xe0 // 11100000
	maskLiteral            = 0xf0 // 11110000

	// Patterns for HPACK header field types
	patternIndexed            = 0x80 // 10000000
	patternLiteralIncremental = 0x40 // 01000000
	patternDynamicTableSize   = 0x20 // 00100000
	patternLiteralNever       = 0x10 // 00010000
	patternLiteral            = 0x00 // 00000000

	HuffmanFlagMask         = 0x80
	IntegerContinuationMask = 0x80

	// HPACK static table Indices
	// 0x40 is the mask for Literal Header Field with Incremental Indexing
	HpackAuthority   uint8 = 0x40 | 1 // Index 1: :authority
	HpackMethodGet   uint8 = 0x82     // Index 2: :method: GET
	HpackPathRoot    uint8 = 0x84     // Index 4: :path: /
	HpackSchemeHttps uint8 = 0x87     // Index 7: :scheme: https
)

type HPACKDecoder struct {
	dynamicTable *DynamicTable
}

func NewHPACKDecoder(maxSize uint32) *HPACKDecoder {
	return &HPACKDecoder{
		dynamicTable: NewDynamicTable(maxSize),
	}
}

func (h *HPACKDecoder) Header(i int) (HeaderField, bool) {
	//negative index
	if i <= 0 {
		return HeaderField{}, false
	}

	// static table
	staticIndex := i - 1 //adjusted for zero based index
	if staticIndex < len(StaticTable) {
		return StaticTable[staticIndex], true
	}

	//if header file not found on static table return dynamic table entry
	// -1 is for adjusted for zero based index
	return h.dynamicTable.At(i - len(StaticTable) - 1)
}

func (h *HPACKDecoder) Decode(payload []byte) ([]HeaderField, error) {
	var headers []HeaderField
	r := bytes.NewReader(payload)

	for r.Len() > 0 {
		b, _ := r.ReadByte()

		// Indexed Header Field (starts with 1xxxxxxx)
		if b&maskIndexed == patternIndexed {
			index, n := decodeInt(r, b, 7)
			if n < 0 {
				return nil, ErrDecodeInteger
			}

			header, ok := h.Header(index)
			if !ok {
				return nil, ErrInvalidHeaderIndex
			}
			headers = append(headers, header)
			fmt.Printf("  [Header] %s: %s\n", header.Name, header.Value)
		} else if b&maskLiteralIncremental == patternLiteralIncremental {
			// Literal incremental Field (adding new header to dynamic table)(01xxxxxx)
			index, n := decodeInt(r, b, 6)
			if n < 0 {
				return nil, ErrDecodeInteger
			}

			header, err := h.decodeLiteralHeader(r, index, true)
			if err != nil {
				return nil, err
			}
			headers = append(headers, header)
			fmt.Printf("  [Header] %s: %s\n", header.Name, header.Value)
		} else if b&maskDynamicTableSize == patternDynamicTableSize {
			// size update of dynamic table (001XXXXXX)
			size, n := decodeInt(r, b, 5)
			if n < 0 {
				return nil, ErrDecodeInteger
			}
			if size > math.MaxUint32 {
				return nil, ErrDecodeInteger
			}
			h.dynamicTable.SetMaxSize(uint32(size))
		} else if b&maskLiteral == patternLiteral || b&maskLiteral == patternLiteralNever {
			//  Literal Header Field without or never indexed (0000xxxx or 0001xxxx)
			index, n := decodeInt(r, b, 4)
			if n < 0 {
				return nil, ErrDecodeInteger
			}

			header, err := h.decodeLiteralHeader(r, index, false)
			if err != nil {
				return nil, err
			}

			headers = append(headers, header)
			fmt.Printf("  [Header] %s: %s\n", header.Name, header.Value)
		} else {
			return nil, ErrNotImplemented
		}
	}

	return headers, nil
}

// decodeInt decode var-length integer from byte slice.
// returns a decode integer the number of bytes it consumed.
// negative value for error when decoding
func decodeInt(r *bytes.Reader, b byte, n int) (int, int) {

	// remove top 1 bit(which is flag: 1.....)
	// mask is max value n bits can hold
	mask := (1 << n) - 1
	i := int(b) & mask
	// i should be less than mask otherwise it means need to read additional bytes for total value
	if i < mask {
		return i, 1
	}

	// reading additional data in next bytes
	//loop until encounter continuation bit(0x80 >> 0.... >> measn it is last byte)
	//also breaks by returning error when reader error happens
	var val uint64
	var bytesRead = 1
	var m = 0
	for {

		b, err := r.ReadByte()
		if err != nil {
			//negative values means we can't decode it(kind of error signal)
			return 0, -bytesRead
		}
		bytesRead++

		//overflow guard: value doesn't fit in 32 bits
		if m > 28 || (m == 28 && b&127 > 0x0F) {
			return 0, -bytesRead
		}

		//ittle-endian in 7-bit groups:
		//first 7 groups hold lowest 7 , next holds follwoing 7 bits and so on.
		val |= uint64(b&127) << m
		m += 7
		if b&IntegerContinuationMask == 0 {
			break
		}
	}

	return i + int(val), bytesRead
}

// returns HeaderField from index and reader also add that to dynamic table
func (h *HPACKDecoder) decodeLiteralHeader(r *bytes.Reader, index int, addToDynamicTable bool) (HeaderField, error) {
	var name string

	// index is postive get it from stored tables
	// else decode next bytes from reader to get index
	if index > 0 {
		header, ok := h.Header(index)
		if !ok {
			return HeaderField{}, ErrInvalidHeaderIndex
		}
		name = header.Name
	} else {
		nameDecoded, err := h.decodeString(r)
		if err != nil {
			return HeaderField{}, err
		}
		name = nameDecoded
	}

	//decode value of index(by decoding next byres from reader)
	value, err := h.decodeString(r)
	if err != nil {
		return HeaderField{}, err
	}

	header := HeaderField{Name: name, Value: value}
	//add literalheader to dynamic table
	if addToDynamicTable {
		h.dynamicTable.Add(header)
	}

	return header, nil

}

func (h *HPACKDecoder) decodeString(r *bytes.Reader) (string, error) {
	b, err := r.ReadByte()
	if err != nil {
		return "", io.ErrUnexpectedEOF
	}
	//is huffman decoding(used to later to decode data)
	huffman := b&HuffmanFlagMask == HuffmanFlagMask

	//get length of data
	length, n := decodeInt(r, b, 7)
	if n < 0 {
		return "", ErrDecodeInteger
	}

	//does we have specfied length of data in reader
	if r.Len() < length {
		return "", io.ErrUnexpectedEOF
	}

	//make place holder for data
	data := make([]byte, length)
	_, err = io.ReadFull(r, data)
	if err != nil {
		return "", err
	}
	if huffman {
		return hpack.HuffmanDecodeToString(data)
	}

	return string(data), nil
}
