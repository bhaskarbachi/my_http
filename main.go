package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"

	"github.com/bhaskarbachi/my_http/server"
)

func main() {
	addr := "127.0.0.1:9000"
	mux := http.NewServeMux()

	//return request headers as json
	mux.HandleFunc("/headers", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Content-type", "application/json")
		json.NewEncoder(w).Encode(r.Header)
	})

	//send status code take from user
	mux.HandleFunc("/status/{status}", func(w http.ResponseWriter, r *http.Request) {
		status, err := strconv.ParseInt(r.PathValue("status"), 10, 64)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, fmt.Sprintf("error: %s", err))
		}
		w.WriteHeader(int(status))
	})

	//do nothing, but handle connection send 200 if don't send any header
	mux.HandleFunc("/nothing", func(w http.ResponseWriter, r *http.Request) {})

	mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		io.Copy(w, r.Body)
	})

	s := server.Server{
		Addr:    addr,
		Handler: mux,
	}
	log.Printf("Listening on %s", addr)
	if err := s.ListenAndServer(); err != nil {
		log.Fatal(err)
	}
}
