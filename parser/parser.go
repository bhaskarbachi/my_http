package parser

import (
	"encoding/binary"
	"fmt"
	"io"
)

// FrameHeader represents the 9-byte fixed header of every http/2.0 frame.
type FrameHeader struct {
	Length   uint32
	FType    uint8
	Flags    uint8
	StreamID uint32
}

// Frame represents a complete http/2.0 frame including its payload.
type Frame struct {
	Header  FrameHeader
	Payload []byte
}

// ReadFrame parses header and payload from reader return Fame
func ReadFrame(r io.Reader) (Frame, error) {
	// read header(9-bytes)
	headerBuf := make([]byte, 9)
	_, err := io.ReadFull(r, headerBuf)
	if err != nil {
		return Frame{}, fmt.Errorf("reading header: %w", err)
	}

	// parse header data
	// Length: first 3 bytes tells about length of data
	// FType and Flags: single byte(don't need converion to uint8 because byte type is alias for uint8).
	// StreamID: is 4 bytes length
	// first bit in that always zero according to http/2.0
	// but sender can send 1 which is wrong, so we we remove it via 0x7FFFFFFF
	// 0x7FFFFFFF start with 0 and remaining are 1s
	header := FrameHeader{
		Length:   uint32(headerBuf[0])<<16 | uint32(headerBuf[1])<<8 | uint32(headerBuf[2]),
		FType:    headerBuf[3],
		Flags:    headerBuf[4],
		StreamID: binary.BigEndian.Uint32(headerBuf[5:9]) & 0x7FFFFFFF,
	}
	// note flags: can have multiple flags
	// you can know it falg set via eithor of two operations.
	// frame.Header.Flags&FlagAck == FlagEndStream
	// frame.Header.Flags&FlagAck != 0

	// read payload based on length field from header
	payload := make([]byte, header.Length)
	if header.Length > 0 {
		_, err = io.ReadFull(r, payload)
		if err != nil {
			return Frame{}, fmt.Errorf("reading payload: %w", err)
		}
	}

	return Frame{
		Header:  header,
		Payload: payload,
	}, nil
}
