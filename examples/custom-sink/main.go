package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"go.yaml.in/yaml/v2"

	"github.com/block/blip/v2"
	"github.com/block/blip/v2/server"
	"github.com/block/blip/v2/sink"
)

type YAML struct{}

var _ blip.Sink = YAML{}
var _ blip.SinkFactory = YAML{}

func (y YAML) Send(ctx context.Context, m *blip.Metrics) error {
	bytes, err := yaml.Marshal(m)
	if err != nil {
		return err
	}
	fmt.Println(string(bytes))
	return nil
}

func (y YAML) Name() string {
	return "yaml"
}

func (y YAML) Make(_ blip.SinkFactoryArgs) (blip.Sink, error) {
	return YAML{}, nil
}

func main() {
	sink.Register("yaml", YAML{}) // Register custom "yaml" sink
	sink.Default = "yaml"         // Change default sink to ^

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
