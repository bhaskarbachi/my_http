package server

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"log"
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

type Server struct {
	Addr    string
	Handler http.Handler
}

func (s *Server) ListenAndServer() error {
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
			log.Fatal(err)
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

	//limit headers to 1mb
	limitReader := io.LimitReader(conn, 1*1024*1024).(*io.LimitedReader)
	reader := bufio.NewReader(limitReader)
	headReader := textproto.NewReader(reader)

	//read the request line: ex: GET path/index.html http/1.0
	reqLine, err := headReader.ReadLine()
	if err != nil {
		return err
	}

	req := new(http.Request)
	var found bool

	// parse request line: ex: GET path/index.html http/1.0
	parts := strings.Split(reqLine, " ")
	if len(parts) < 3 {
		return ErrMalformedRequest
	}

	//parse request method(ex: GET,PUT)
	req.Method, req.RequestURI, req.Proto = parts[0], parts[1], parts[2]

	//validate user given method
	if !methodValid(req.Method) {
		return ErrInvalidMethod
	}

	// convert uri to url
	if req.URL, err = url.ParseRequestURI(req.RequestURI); err != nil {
		return err
	}

	//parse protocol
	req.ProtoMajor, req.ProtoMinor, found = parseProtocol(req.Proto)
	if !found {
		return ErrInvalidProto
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
			return err
		}

		//header reading complete
		if len(line) == 0 {
			break
		}

		k, v, ok := bytes.Cut(line, []byte{':'})
		if !ok {
			return ErrInvalidHeader
		}

		req.Header.Add(string(k), strings.TrimSpace(string(v)))

	}

	//lifting size restriction for body
	// will locked after finding content size with header
	limitReader.N = math.MaxInt64

	req.ContentLength, err = parseContentLength(req.Header.Get("Content-Length"))
	if err != nil {
		return err
	}
	if req.ContentLength == 0 {
		req.Body = http.NoBody
	} else {
		req.Body = &bodyReader{reader: io.LimitReader(reader, req.ContentLength)}
	}

	req.RemoteAddr = conn.RemoteAddr().String()
	req.Close = true //specific to http/1.0

	//adding contxt for request
	ctx, cancelCtx := context.WithCancel(context.Background())
	defer cancelCtx()
	ctx = context.WithValue(ctx, http.LocalAddrContextKey, conn.LocalAddr())

	//prepare respoonse writer
	w := &responseBodyWriter{
		proto:   "HTTP/1.0",
		conn:    conn,
		headers: make(http.Header),
	}

	//call Handler
	s.Handler.ServeHTTP(w, req.WithContext(ctx))
	if !w.sentHeaders {
		w.sendHeaders(http.StatusOK)
	}

	return nil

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
