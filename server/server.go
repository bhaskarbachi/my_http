package server

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
)

var ErrMalformedRequest = errors.New("malformed request")
var ErrInvalidMethod = errors.New("invalid method")
var ErrInvalidPath = errors.New("invalid path")
var ErrInvalidProto = errors.New("invalid proto")
var ErrInvalidHeader = errors.New("invalid header")
var ErrHeaderNotFound = errors.New("required host header not found")

type Server struct {
	Addr    string
	Handler http.Handler
}

func (s *Server) ListenAndServe() error {
	if s.Handler == nil {
		s.Handler = http.DefaultServeMux
	}

	l, err := net.Listen("tcp", s.Addr)
	if err != nil {
		return err
	}
	defer l.Close()

	for {
		conn, err := l.Accept()
		if err != nil {
			return err
		}

		go func() {
			if err := s.handleConnection(conn); err != nil {
				slog.Error("http connection error", "error", err)
			}
		}()
	}
}

func (s *Server) handleConnection(conn net.Conn) error {
	defer conn.Close()

	// process requests until encounter an error or
	// request from user to close connection
	for {
		close, err := s.handleRequest(conn)
		//break loop
		if errors.Is(err, io.EOF) || close {
			return nil
		}
		if err != nil {
			return err
		}
	}

}

func (s *Server) handleRequest(conn net.Conn) (bool, error) {
	//limit headers to 1mb
	limitReader := io.LimitReader(conn, 1*1024*1024).(*io.LimitedReader)
	reader := bufio.NewReader(limitReader)
	headReader := textproto.NewReader(reader)

	//read the request line: ex: GET path/index.html http/1.0
	reqLine, err := headReader.ReadLine()
	if err != nil {
		return true, err
	}

	req := new(http.Request)
	var found bool

	// parse request line: ex: GET path/index.html http/1.0
	parts := strings.Split(reqLine, " ")
	if len(parts) < 3 {
		return true, ErrMalformedRequest
	}

	//parse request method(ex: GET,PUT)
	req.Method, req.RequestURI, req.Proto = parts[0], parts[1], parts[2]

	//validate user given method
	if !methodValid(req.Method) {
		return true, ErrInvalidMethod
	}

	// convert uri to url
	if req.URL, err = url.ParseRequestURI(req.RequestURI); err != nil {
		return true, err
	}

	//parse protocol
	req.ProtoMajor, req.ProtoMinor, found = parseProtocol(req.Proto)
	if !found {
		return true, ErrInvalidProto
	}

	//parse headers (until empty line occurs)
	req.Header = make(http.Header)
	for {
		line, err := headReader.ReadLineBytes()
		if errors.Is(err, io.EOF) {
			//end of reader
			break
		} else if err != nil {
			//err other than EOF will be returned
			return true, err
		}

		//header reading complete
		if len(line) == 0 {
			break
		}

		k, v, ok := bytes.Cut(line, []byte{':'})
		if !ok {
			return true, ErrInvalidHeader
		}

		req.Header.Add(string(k), strings.TrimSpace(string(v)))

	}

	//host header must present(http/1.1)
	if _, ok := req.Header["Host"]; !ok {
		return true, ErrHeaderNotFound
	}

	//lifting size restriction for body
	// will locked after finding content size with header
	limitReader.N = math.MaxInt64

	req.ContentLength, err = parseContentLength(req.Header.Get("Content-Length"))
	if err != nil {
		return true, err
	}

	isChunked := req.Header.Get("Transfer-Encoding") == "chunked"
	if req.ContentLength == 0 && !isChunked {
		req.Body = http.NoBody
	} else {
		if isChunked {
			req.Body = &chunkedBodyReader{reader: reader}
		} else {
			req.Body = &bodyReader{reader: io.LimitReader(reader, req.ContentLength)}
		}
	}

	req.RemoteAddr = conn.RemoteAddr().String()
	//checking header for user req on connection close
	switch strings.ToLower(req.Header.Get("Connection")) {
	case "close":
		req.Close = true
	case "keep-alive":
		req.Close = false
	default:
		//default in http/1.1
		req.Close = false
	}

	//adding contxt for request
	ctx, cancelCtx := context.WithCancel(context.Background())
	defer cancelCtx()
	ctx = context.WithValue(ctx, http.LocalAddrContextKey, conn.LocalAddr())

	//prepare respoonse writer
	w := &responseBodyWriter{
		req:     req,
		conn:    conn,
		headers: make(http.Header),
	}

	//call Handler
	s.Handler.ServeHTTP(w, req.WithContext(ctx))
	if err := w.flush(); err != nil {
		return true, nil
	}

	return false, nil
}

// for body with data
type bodyReader struct {
	reader io.Reader
}

func (b *bodyReader) Read(p []byte) (int, error) {
	return b.reader.Read(p)
}

func (b *bodyReader) Close() error {
	_, err := io.Copy(io.Discard, b.reader)
	return err
}

type chunkedBodyReader struct {
	reader *bufio.Reader
	n      int64 //bytes left in current chunk
	err    error
}

func (c *chunkedBodyReader) Read(p []byte) (int, error) {
	if c.err != nil {
		return 0, c.err
	}

	if c.n == 0 {
		//setting size of next chuck to read
		c.n, c.err = c.readChunkSize()
		if c.err != nil {
			return 0, c.err
		}
	}

	//next chuck size is 0 means no data to read
	if c.n == 0 {
		return 0, io.EOF
	}

	//resize buffer if is greater than user data
	if int64(len(p)) > c.n {
		p = p[0:c.n]
	}

	n, err := c.reader.Read(p)
	//updating remaining data to read
	c.n -= int64(n)

	// reached end of chunk: reading trailing (\r\n) after chunk
	if c.n == 0 && err == nil {
		b, err := c.reader.ReadByte()
		if err != nil {
			c.err = err
			return n, c.err
		}

		if b != '\r' {
			c.err = errors.New("missing \\r after chunk")
			return n, c.err
		}

		b, err = c.reader.ReadByte()
		if err != nil {
			c.err = err
			return n, c.err
		}

		if b != '\n' {
			c.err = errors.New("missing \\n after chunk")
			return n, c.err
		}
	}
	c.err = err

	return n, err
}

func (c *chunkedBodyReader) readChunkSize() (int64, error) {
	line, err := c.readLine()
	if err != nil {
		return 0, err
	}

	n, err := strconv.ParseInt(strings.TrimSpace(string(line)), 16, 64)
	if err != nil {
		return 0, err
	}

	// Read trailers (/r/n)
	if n == 0 {
		for {
			line, err := c.readLine()
			if err != nil {
				return 0, err
			}
			if len(line) == 0 {
				break
			}
		}
	}
	return n, nil
}

func (c *chunkedBodyReader) readLine() (string, error) {
	var line []byte
	for {
		b, err := c.reader.ReadByte()
		if err != nil {
			return "", err
		}

		if b == '\n' {
			return strings.TrimRight(string(line), "\r"), nil
		}
		line = append(line, b)
	}
}

func (c *chunkedBodyReader) Close() error {
	return nil
}

func methodValid(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodConnect, http.MethodOptions, http.MethodTrace:
		return true
	}
	return false
}

func parseProtocol(proto string) (int, int, bool) {
	switch proto {
	case "HTTP/1.0":
		return 1, 0, true
	case "HTTP/1.1":
		return 1, 1, true
	}
	return 0, 0, false
}

func parseContentLength(headerVal string) (int64, error) {
	if headerVal == "" {
		return 0, nil
	}

	n, err := strconv.ParseInt(headerVal, 10, 64)
	if err != nil || n < 0 {
		return 0, ErrInvalidHeader
	}

	return n, nil
}
