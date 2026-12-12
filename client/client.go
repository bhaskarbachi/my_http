package main

import (
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"log"

	"github.com/bhaskarbachi/my_http/hpack"
	"github.com/bhaskarbachi/my_http/parser"
)

const (
	// Protocol constants
	Preface = "PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n"
	Server  = "kmcd.dev:443"

	// Frame Types
	FrameData         uint8 = 0x0
	FrameHeaders      uint8 = 0x1
	FramePriority     uint8 = 0x2
	FrameRstStream    uint8 = 0x3
	FrameSettings     uint8 = 0x4
	FramePushPromise  uint8 = 0x5
	FramePing         uint8 = 0x6
	FrameGoAway       uint8 = 0x7
	FrameWindowUpdate uint8 = 0x8
	FrameContinuation uint8 = 0x9

	// Common Flags
	FlagAck        uint8 = 0x01 // For SETTINGS/PING
	FlagEndStream  uint8 = 0x01 // For DATA/HEADERS
	FlagEndHeaders uint8 = 0x04 // For HEADERS/PUSH_PROMISE/CONTINUATION
)

func main() {
	//during tls specify http/2.0 (ALPN)
	config := &tls.Config{
		//h2: http/2.0
		NextProtos: []string{"h2"},
	}

	//dail
	conn, err := tls.Dial("tcp", Server, config)
	if err != nil {
		log.Fatalf("failed to connect to %s, %v", Server, err)
	}
	defer conn.Close()

	//check is it http/2.0 protocol
	state := conn.ConnectionState()
	if state.NegotiatedProtocol != "h2" {
		log.Fatalf("server did not negotiate to HTTP/2.0: %v", err)
	}

	log.Printf("Connected to %s using %s\n", Server, state.NegotiatedProtocol)

	//send preface to initiate http/2.0 session
	_, err = conn.Write([]byte(Preface))
	if err != nil {
		log.Fatalf("failed to send preface: %v", err)
	}
	log.Println("preface send successfully. http/2.0 protocl with encryption (https/2.0) started....")

	// send out initial settings (empty)
	mySettings := []byte{0, 0, 0, FrameSettings, 0, 0, 0, 0, 0}
	conn.Write(mySettings)

	serverSettingsAcked := false
	mySettingsAcked := false

	for !serverSettingsAcked || !mySettingsAcked {
		//read server settings
		frame, err := parser.ReadFrame(conn)
		if err != nil {
			log.Fatalf("Handshake read error: %v", err)
		}

		fmt.Printf("<<< [Handshake] Frame Type=%d, Flags=%d, Stream=%d\n",
			frame.Header.FType, frame.Header.Flags, frame.Header.StreamID)

		switch frame.Header.FType {
		case FrameSettings:
			//for FlagAck: thisoperation returns FlagAck , so it can't be zero
			// can use: frame.Header.Flags&FlagAck == FlagEndStream
			if frame.Header.Flags&FlagAck != 0 {
				mySettingsAcked = true
				fmt.Println("<<< Server ACK'd our settings")
			} else {
				ack := []byte{0, 0, 0, FrameSettings, FlagAck, 0, 0, 0, 0}
				conn.Write(ack)
				serverSettingsAcked = true
				fmt.Println(">>> Sent SETTINGS ACK")
			}
		case FrameWindowUpdate:
			fmt.Println("<<< Server provided flow control window")
		case FrameGoAway:
			log.Fatalf("Server sent GOAWAY during handshake")
		}
	}

	//sending get request
	authority := "kmcd.dev"
	requestPayload := []byte{
		hpack.HpackMethodGet,
		hpack.HpackPathRoot,
		hpack.HpackSchemeHttps,
		hpack.HpackAuthority,
		byte(len(authority)), //len prefix
	}
	//append real authortity
	requestPayload = append(requestPayload, []byte(authority)...)

	//header for above request payload
	header := make([]byte, 9)
	payloadLen := len(requestPayload)
	//payload lenght (storing in 3 bytes)
	header[0] = byte(payloadLen >> 16)
	header[1] = byte(payloadLen >> 8)
	header[2] = byte(payloadLen)
	//type
	header[3] = FrameHeaders
	//flag (two flags)
	header[4] = FlagEndStream | FlagEndHeaders
	//stream id
	binary.BigEndian.PutUint32(header[5:9], 1)

	//sending request
	if _, err := conn.Write(append(header, requestPayload...)); err != nil {
		log.Fatalf("failed to send request: %v", err)
	}

	fmt.Println(">>> Sent HEADERS (Stream 1)")

	//process
	hpackDec := hpack.NewHPACKDecoder()
	for {
		frame, err := parser.ReadFrame(conn)
		if err != nil {
			log.Printf("connection closed: %v", err)
			break
		}

		fmt.Printf("<<< Frame Type=%d, Flags=%d, Stream=%d\n",
			frame.Header.FType, frame.Header.Flags, frame.Header.StreamID)

		switch frame.Header.FType {
		case FrameData:
			fmt.Printf("      [DATA] %s\n", string(frame.Payload))
		case FrameHeaders:
			fmt.Println("      [HEADERS] Decoding...")
			if err := hpackDec.Decode(frame.Payload); err != nil {
				log.Printf("HPACK Error: %v", err)
			}
		case FrameGoAway:
			lastStream := binary.BigEndian.Uint32(frame.Payload[0:4]) & 0x7FFFFFFF
			errCode := binary.BigEndian.Uint32(frame.Payload[4:8])
			fmt.Printf("!!! GOAWAY: Last Stream %d, Error Code %d\n", lastStream, errCode)
			return
		case FrameWindowUpdate:
			fmt.Println("      [WINDOW_UPDATE]")
		}

		// exit condition
		isEndFrame := frame.Header.FType == FrameData || frame.Header.FType == FrameHeaders
		if isEndFrame && (frame.Header.Flags&FlagEndStream != 0) {
			fmt.Println("Stream finished. Exiting.")
			break
		}

	}

}
