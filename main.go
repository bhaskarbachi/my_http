package main

import (
	"log"
	"net/http"

	"github.com/bhaskarbachi/my_http/server"
)

func main() {
	addr := "127.0.0.1:9000"
	s := server.Server{
		Addr: addr,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte("hello world!"))
		}),
	}
	log.Printf("Listening on %s", addr)
	if err := s.ListenAndServer(); err != nil {
		log.Fatal(err)
	}
}
