// Copyright 2026 Block, Inc.

package metrics_test

import (
	"context"
	"database/sql/driver"
	"errors"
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
		"stmt.schema":           {},
	}
	for name, domain := range domains {
		t.Run(name, func(t *testing.T) {
			domain.Name = name
			plan := blip.Plan{Levels: map[string]blip.Level{
				"level": {Name: "level", Collect: map[string]blip.Domain{name: domain}},
			}}
			db := mock.ContextDB("col")
			defer db.Close()
			c, err := metrics.Make(name, blip.CollectorFactoryArgs{DB: db, MonitorId: "m1"})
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

// TestCollectPartialRead verifies that a collector returns no metrics when a
// read fails after it returned a row. If the collector truncates its table,
// the failed read skips that, so the next sample covers two intervals and the
// truncate error policy must drop it. Else, it looks like a one-interval delta.
func TestCollectPartialRead(t *testing.T) {
	truncate := map[string]string{"truncate-table": "yes"}
	tests := []struct {
		domain  string
		options map[string]string
		row     []driver.Value
	}{
		{"error.account", truncate, []driver.Value{int64(1), "1064", "ER_PARSE_ERROR", "user", "host"}},
		{"error.global", truncate, []driver.Value{int64(1), "1064", "ER_PARSE_ERROR"}},
		{"error.host", truncate, []driver.Value{int64(1), "1064", "ER_PARSE_ERROR", "host"}},
		{"error.thread", truncate, []driver.Value{int64(1), "1064", "ER_PARSE_ERROR", "thread"}},
		{"error.user", truncate, []driver.Value{int64(1), "1064", "ER_PARSE_ERROR", "user"}},
		{"stmt.schema", nil, []driver.Value{"db1", 1.0}},
	}
	for _, tt := range tests {
		t.Run(tt.domain, func(t *testing.T) {
			var readErr error
			db := mock.RowDB(&readErr, tt.row...)
			defer db.Close()
			c, err := metrics.Make(tt.domain, blip.CollectorFactoryArgs{DB: db, MonitorId: "m1"})
			require.NoError(t, err)
			domain := blip.Domain{Name: tt.domain, Options: tt.options}
			if tt.domain == "stmt.schema" {
				domain.Metrics = []string{"count_star"}
			}
			_, err = c.Prepare(t.Context(), blip.Plan{Levels: map[string]blip.Level{
				"level": {Name: "level", Collect: map[string]blip.Domain{tt.domain: domain}},
			}})
			require.NoError(t, err)

			got, err := c.Collect(t.Context(), "level")
			require.NoError(t, err)
			require.NotEmpty(t, got)

			readErr = errors.New("lost connection")
			got, err = c.Collect(t.Context(), "level")
			require.ErrorIs(t, err, readErr)
			assert.Empty(t, got)

			readErr = nil
			got, err = c.Collect(t.Context(), "level")
			require.NoError(t, err)
			if tt.options != nil {
				assert.Empty(t, got, "sample that covers two intervals")
				got, err = c.Collect(t.Context(), "level")
				require.NoError(t, err)
			}
			assert.NotEmpty(t, got)
		})
	}
}
