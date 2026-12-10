package main

import (
	"crypto/tls"
	"log"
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
}
