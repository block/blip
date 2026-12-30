package main

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"

	"github.com/block/blip/v2/event"
	"github.com/block/blip/v2/server"
)

// JSON implements a custom event.Receiver that converts Blip events to JSON
// and prints them to stdout.
type JSON struct{}

var _ event.Receiver = JSON{}

func (y JSON) Recv(e event.Event) {
	bytes, _ := json.Marshal(e)
	fmt.Println(string(bytes))
}

func main() {
	event.SetReceiver(JSON{}) // Must set receiver before calling Boot

	// Create, boot, and run the custom Blip server
	s := server.Server{}
	if err := s.Boot(server.Defaults()); err != nil {
		slog.Error("server.Boot failed", "error", err)
		os.Exit(1)
	}
	if err := s.Run(server.ControlChans()); err != nil { // blocking
		slog.Error("server.Run failed", "error", err)
		os.Exit(1)
	}
}
