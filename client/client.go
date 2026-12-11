package main

import (
	"crypto/tls"
	"fmt"
	"log"

	"github.com/bhaskarbachi/my_http/parser"
)

const (
	preface = "PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n"
	server  = "kmcd.dev:443"
)

func main() {
	//during tls specify http/2.0 (ALPN)
	config := &tls.Config{
		//h2: http/2.0
		NextProtos: []string{"h2"},
	}

	//dail
	conn, err := tls.Dial("tcp", server, config)
	if err != nil {
		log.Fatalf("failed to connect to %s, %v", server, err)
	}
	defer conn.Close()

	state := conn.ConnectionState()
	if state.NegotiatedProtocol != "h2" {
		log.Fatalf("server did not negotiate to HTTP/2.0: %v", err)
	}

	log.Printf("Connected to %s using %s\n", server, state.NegotiatedProtocol)

	//send preface to initiate http/2.0 session
	_, err = conn.Write([]byte(preface))
	if err != nil {
		log.Fatalf("failed to send preface: %v", err)
	}
	log.Println("preface send successfully. http/2.0 protocl with encryption (https/2.0) started....")

	frame, err := parser.ReadFrame(conn)
	if err != nil {
		log.Fatalf("failed to read server settings: %v", err)
	}

	fmt.Printf("rec settings: length: %d,stream id: %d\n", frame.Header.Length, frame.Header.StreamID)
	fmt.Printf("flags: %d, type: %d\n", frame.Header.Flags, frame.Header.FType)
	fmt.Println("payload (settings for first response): ", frame.Payload)

	// acknowledge the settings frame(9-bytes of data)
	// length: zero (3 bytes of 0)
	// type : settings (0x04)
	// flags: ACK (0x01)
	// streamid : 0
	ackHeader := []byte{
		0x00, 0x00, 0x00, //length
		0x04,                   //type
		0x01,                   //flag
		0x00, 0x00, 0x00, 0x00, //stream id
	}

	if _, err = conn.Write(ackHeader); err != nil {
		log.Fatalf("can't able to send acknowledge header: %v", err)
	}

	fmt.Println("sent acknowledge header successfully")
}
