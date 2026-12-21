package client

import (
	"bytes"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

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

type responseBody struct {
	*bytes.Reader
	conn io.Closer
}

func (r *responseBody) Close() error {
	fmt.Println("closing underlying connection.")
	return r.conn.Close()
}

type Client struct {
	TimeOut time.Duration
}

func NewClient() *Client {
	return &Client{
		TimeOut: 30 * time.Second,
	}
}

func (c *Client) Do(req *http.Request) (*http.Response, error) {
	//during tls specify http/2.0 (ALPN)
	config := &tls.Config{
		//h2: http/2.0
		NextProtos: []string{"h2"},
	}

	hpackDec := hpack.NewHPACKDecoder(4096)
	hpackEnc := hpack.NewHPACKEncoder(4096)

	//change port to req url port if it is not present
	port := "443"
	if p := req.URL.Port(); p != "" {
		port = p
	}

	conn, err := tls.Dial("tcp", net.JoinHostPort(req.URL.Hostname(), port), config)
	if err != nil {
		return nil, fmt.Errorf("failed to connect: %w", err)
	}

	// Do NOT defer conn.Close(). The response body wrapper will be responsible for it.
	state := conn.ConnectionState()
	if state.NegotiatedProtocol != "h2" {
		conn.Close() // Close connection if h2 is not negotiated
		return nil, fmt.Errorf("server did not negotiate HTTP/2: %s", state.NegotiatedProtocol)
	}

	fmt.Printf("Connected to %s using %s\n", req.URL.Host, state.NegotiatedProtocol)

	// Send Connection Preface
	if _, err = conn.Write([]byte(Preface)); err != nil {
		conn.Close()
		return nil, fmt.Errorf("failed to send preface: %w", err)
	}
	fmt.Println("Preface sent.")

	// Initial Handshake Loop (using the Client's hpackDec)
	// Send our initial empty settings
	mySettings := []byte{0, 0, 0, FrameSettings, 0, 0, 0, 0, 0}
	conn.Write(mySettings)

	serverSettingsAcked := false
	mySettingsAcked := false

	for !serverSettingsAcked || !mySettingsAcked {
		frame, err := parser.ReadFrame(conn) // ReadFrame needs the raw conn
		if err != nil {
			conn.Close()
			return nil, fmt.Errorf("handshake read error: %w", err)
		}

		fmt.Printf("<<< [Handshake] Frame Type=%d, Flags=%d, Stream=%d\n",
			frame.Header.FType, frame.Header.Flags, frame.Header.StreamID)

		switch frame.Header.FType {
		case FrameSettings:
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
			conn.Close()
			return nil, fmt.Errorf("server sent GOAWAY during handshake")
		}
	}

	// Now the actual request sending logic from previous Do method
	authority := req.URL.Host
	if authority == "" {
		authority = req.Host // Fallback if URL.Host is empty
	}
	scheme := "https"
	if req.URL.Scheme != "" {
		scheme = req.URL.Scheme
	}
	headers := []hpack.HeaderField{
		{Name: ":method", Value: req.Method},
		{Name: ":scheme", Value: scheme},
		{Name: ":authority", Value: authority},
		{Name: ":path", Value: req.URL.Path},
	}
	for name, values := range req.Header {
		for _, value := range values {
			headers = append(headers, hpack.HeaderField{Name: name, Value: value})
		}
	}

	requestPayload := hpackEnc.Encode(headers)

	header := make([]byte, 9)
	payloadLen := len(requestPayload)
	header[0] = byte(payloadLen >> 16)
	header[1] = byte(payloadLen >> 8)
	header[2] = byte(payloadLen)
	header[3] = FrameHeaders
	header[4] = FlagEndStream | FlagEndHeaders
	binary.BigEndian.PutUint32(header[5:9], 1)

	if _, err := conn.Write(append(header, requestPayload...)); err != nil {
		conn.Close()
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	fmt.Println(">>> Sent HEADERS (Stream 1)")

	// Read response (using the conn local to Do)
	var respHeaders []hpack.HeaderField
	var respBody []byte
	for {
		frame, err := parser.ReadFrame(conn) // ReadFrame needs the raw conn
		if err != nil {
			conn.Close()
			return nil, fmt.Errorf("connection closed: %w", err)
		}

		fmt.Printf("<<< Frame Type=%d, Flags=%d, Stream=%d\n",
			frame.Header.FType, frame.Header.Flags, frame.Header.StreamID)

		switch frame.Header.FType {
		case FrameData:
			respBody = append(respBody, frame.Payload...)
			fmt.Printf("      [DATA] Length=%d\n", len(frame.Payload))
		case FrameHeaders:
			fmt.Println("      [HEADERS] Decoding...")
			headers, err := hpackDec.Decode(frame.Payload)
			if err != nil {
				conn.Close()
				return nil, fmt.Errorf("hpack error: %w", err)
			}
			respHeaders = append(respHeaders, headers...)
		case FrameGoAway:
			lastStream := binary.BigEndian.Uint32(frame.Payload[0:4]) & 0x7FFFFFFF
			errCode := binary.BigEndian.Uint32(frame.Payload[4:8])
			conn.Close()
			return nil, fmt.Errorf("GOAWAY: Last Stream %d, Error Code %d", lastStream, errCode)
		case FrameWindowUpdate:
			fmt.Println("      [WINDOW_UPDATE]")
		}

		isEndFrame := frame.Header.FType == FrameData || frame.Header.FType == FrameHeaders
		if isEndFrame && (frame.Header.Flags&FlagEndStream != 0) {
			fmt.Println("Stream finished.")
			break
		}
	}

	// Build http.Response
	httpResp := &http.Response{
		StatusCode: 200,
		Proto:      "HTTP/2.0",
		ProtoMajor: 2,
		ProtoMinor: 0,
		Header:     make(http.Header),
		Body:       &responseBody{bytes.NewReader(respBody), conn},
	}

	for _, h := range respHeaders {
		httpResp.Header.Add(h.Name, h.Value)
		if h.Name == ":status" {
			fmt.Sscanf(h.Value, "%d", &httpResp.StatusCode)
		}
	}
	httpResp.Status = fmt.Sprintf("%d %s", httpResp.StatusCode, http.StatusText(httpResp.StatusCode))

	return httpResp, nil
}
