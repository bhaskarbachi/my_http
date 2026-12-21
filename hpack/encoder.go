package hpack

import (
	"bytes"
	"encoding/binary"
)

type HPACKEncoder struct {
	DynamicTable *DynamicTable
}

func NewHPACKEncoder(maxSize uint32) *HPACKEncoder {
	return &HPACKEncoder{
		DynamicTable: NewDynamicTable(maxSize),
	}
}

// encodes given list of header and return slice of bytes
func (e *HPACKEncoder) Encode(headers []HeaderField) []byte {
	var buf bytes.Buffer //to store encode data

	//encode one header at a time
	for _, hf := range headers {
		// if header present in static table
		if index, ok := staticTableMap[hf]; ok {
			encodeInt(&buf, index, 7, patternIndexed)
			continue
		}

		// if header name presne in static table: ask server to add it dynamic table(pattern)
		// with givenindex and value
		// we also add it to our dynamic table.
		if index, ok := staticTableNameMap[hf.Name]; ok {
			encodeInt(&buf, index, 6, patternLiteralIncremental)
			encodeString(&buf, hf.Value)
			e.DynamicTable.Add(hf)
			continue
		}

		// even name not present in static table:
		// so encode them as strings with one byte before them which is
		// pure pattern(which ask server to add it to dynamic table) without any data.
		// also add it our dynamic table.
		encodeInt(&buf, 0, 6, patternLiteralIncremental)
		encodeString(&buf, hf.Name)
		encodeString(&buf, hf.Value)
		e.DynamicTable.Add(hf)

	}

	return buf.Bytes()
}

// encode i value into one or more bytes.
// also attaches given pattern to first byte value.
// write result into buf
func encodeInt(buf *bytes.Buffer, i int, n int, pattern byte) {
	//create a mask
	mask := (1 << n) - 1

	// if given value less than mask write into in one byte in buferr
	// otherwise encode into next bytes as well
	if i < mask {
		//we attach pattern(like 10000000 for index) to data
		buf.WriteByte(pattern | byte(i))
	} else {
		//add mask as first byte
		buf.WriteByte(pattern | byte(mask))
		//remove mask value from given value
		i -= mask

		//write remaining value into bytes using little endian.
		//ittle-endian in 7-bit groups:
		//first 7 groups hold lowest 7 , next holds follwoing 7 bits and so on.
		variant := make([]byte, binary.MaxVarintLen64)
		c := binary.PutUvarint(variant, uint64(i))
		buf.Write(variant[:c])
	}
}

func encodeString(buf *bytes.Buffer, s string) {
	//write length of string into buffer with This is patternLiteral pattern(00000000)
	encodeInt(buf, len(s), 7, 0x00)
	buf.WriteString(s) //raw string , no huffman encoding.
}
