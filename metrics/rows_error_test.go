// Copyright 2026 Block, Inc.

package metrics_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/block/blip/v2"
	"github.com/block/blip/v2/metrics"
	"github.com/block/blip/v2/test/mock"
)

// TestCollectReturnsRowError verifies that a collector returns an error and no
// metrics when reading rows fails, for example when the collector max runtime
// (CMR) stops the query. Else, partial metrics look complete.
func TestCollectReturnsRowError(t *testing.T) {
	noTruncate := map[string]string{"truncate-on-startup": "no"}
	domains := map[string]blip.Domain{
		"autoinc":               {},
		"error.account":         {Options: noTruncate},
		"error.global":          {Options: noTruncate},
		"error.host":            {Options: noTruncate},
		"error.thread":          {Options: noTruncate},
		"error.user":            {Options: noTruncate},
		"innodb":                {},
		"innodb.buffer-pool":    {},
		"percona.response-time": {Metrics: []string{"p99"}},
		"size.table":            {},
		"status.global":         {},
	}
	for name, domain := range domains {
		t.Run(name, func(t *testing.T) {
			domain.Name = name
			plan := blip.Plan{Levels: map[string]blip.Level{
				"level": {Name: "level", Collect: map[string]blip.Domain{name: domain}},
			}}
			c, err := metrics.Make(name, blip.CollectorFactoryArgs{DB: mock.ContextDB("col"), MonitorId: "m1"})
			require.NoError(t, err)
			cleanup, err := c.Prepare(t.Context(), plan)
			require.NoError(t, err)
			if cleanup != nil {
				defer cleanup()
			}

			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
			defer cancel()
			got, err := c.Collect(ctx, "level")
			require.ErrorIs(t, err, context.DeadlineExceeded)
			assert.Empty(t, got)
		})
	}
}
