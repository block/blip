package main

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"time"

	"github.com/block/blip/v2"
	"github.com/block/blip/v2/heartbeat"
	"github.com/block/blip/v2/metrics"
	"github.com/block/blip/v2/server"
)

func main() {
	// Start with Blip defaults
	env, plugins, factories := server.Defaults()

	// ----------------------------------------------------------------------
	// Integration

	// Register a custom metrics collector for domain "foo"
	metrics.Register("foo", FooFactory{})

	// Set a custom plugin
	plugins.LoadConfig = func(cfg blip.Config) (blip.Config, error) {
		// Custom config loading logic
		blip.Debug("plugins.LoadConfig called")
		return cfg, nil
	}

	// Set a custom factory
	factories.DbConn = dbFactory{}

	// Set a variable to a custom value
	heartbeat.NoHeartbeatWait = 1 * time.Minute

	// ----------------------------------------------------------------------
	// Create, boot, and run the customized Blip server
	s := server.Server{}
	if err := s.Boot(env, plugins, factories); err != nil {
		slog.Error("server.Boot failed", "error", err)
		os.Exit(1)
	}
	if err := s.Run(server.ControlChans()); err != nil { // blocking
		slog.Error("server.Run failed", "error", err)
		os.Exit(1)
	}
}

// //////////////////////////////////////////////////////////////////////////
// Custom metrics collector

// FooMetrics collects metrics for the "foo" domain
type FooMetrics struct {
	monitorId string
	db        *sql.DB
}

var _ blip.Collector = &FooMetrics{}

func NewFooMetrics(monitorId string, db *sql.DB) *FooMetrics {
	return &FooMetrics{
		monitorId: monitorId,
		db:        db,
	}
}

func (c *FooMetrics) Domain() string {
	return "foo"
}

func (c *FooMetrics) Help() blip.CollectorHelp {
	return blip.CollectorHelp{}
}

func (c *FooMetrics) Prepare(ctx context.Context, plan blip.Plan) (func(), error) {
	return nil, nil
}

func (c *FooMetrics) Collect(ctx context.Context, levelName string) ([]blip.MetricValue, error) {
	return nil, nil
}

// FooFactory makes FooMetrics collectors for the "foo" domain
type FooFactory struct{}

func (f FooFactory) Make(domain string, args blip.CollectorFactoryArgs) (blip.Collector, error) {
	return NewFooMetrics(args.MonitorId, args.DB), nil
}

// //////////////////////////////////////////////////////////////////////////
// Custom *sql.DB factory

// dbFactory makes custom *sql.DB connections for each monitor
type dbFactory struct{}

var _ blip.DbFactory = dbFactory{}

func (f dbFactory) Make(blip.ConfigMonitor) (*sql.DB, string, error) {
	blip.Debug("dbFactory called")
	db, err := sql.Open("mysql", "user@tcp(127.0.0.1)/")
	if err != nil {
		return nil, "", err
	}
	return db, "log-safe-dsn", nil
}
