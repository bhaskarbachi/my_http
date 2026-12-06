package server

import (
	"net"
	"net/http"
)

type responseBodyWriter struct {
	conn net.Conn
}

func (r *responseBodyWriter) Header() http.Header {
	// heade is not supported in http/0.9
	return nil
}

func (r *responseBodyWriter) Write(b []byte) (int, error) {
	return r.conn.Write(b)
}

func (r *responseBodyWriter) WriteHeader(statusCode int) {
	// status code is not supported in http/0.9
}

func newWriter(conn net.Conn) http.ResponseWriter {
	return &responseBodyWriter{
		conn: conn,
	}
}
