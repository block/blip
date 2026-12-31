// Copyright 2024 Block, Inc.

package main

import (
	"log/slog"
	"os"

	"github.com/block/blip/v2/server"
)

func main() {
	// Same format as events and debug messages
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))

	s := server.Server{}

	if err := s.Boot(server.Defaults()); err != nil {
		slog.Error("server.Boot failed", "error", err)
		os.Exit(1)
	}

	if err := s.Run(server.ControlChans()); err != nil {
		slog.Error("server.Run failed", "error", err)
		os.Exit(1)
	}
}
