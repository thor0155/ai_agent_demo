// Command fakemodel serves package fakeapi, a stand-in for the model API.
package main

import (
	"log"
	"net/http"
	"time"

	"aiagentdemo/agent/internal/llm/fakeapi"
)

func main() {
	s := &http.Server{Addr: ":8080", Handler: fakeapi.Handler(), ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second}
	log.Fatal(s.ListenAndServe())
}
