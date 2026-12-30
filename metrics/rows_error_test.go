// Copyright 2026 Block, Inc.

package metrics_test

import (
	"context"
	"database/sql/driver"
	"errors"
	"slices"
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
// truncate error policy must drop or zero it. Else, it looks like a
// one-interval delta.
func TestCollectPartialRead(t *testing.T) {
	truncate := blip.Domain{Options: map[string]string{"truncate-table": "yes"}}
	truncateZero := blip.Domain{
		Options: map[string]string{"truncate-table": "yes"},
		Errors:  map[string]string{"truncate-timeout": "report,zero,retry"},
	}
	asIs := func(m []blip.MetricValue) []blip.MetricValue { return m }
	drop := func([]blip.MetricValue) []blip.MetricValue { return nil }
	zero := func(m []blip.MetricValue) []blip.MetricValue {
		m = slices.Clone(m)
		for i := range m {
			m[i].Value = 0
		}
		return m
	}

	type test struct {
		name   string
		domain blip.Domain
		row    []driver.Value
		next   func([]blip.MetricValue) []blip.MetricValue // sample after the failed read
	}
	tests := []test{
		{"stmt.schema", blip.Domain{Metrics: []string{"count_star"}}, []driver.Value{"db1", 1.0}, asIs},
	}
	for name, groups := range map[string][]driver.Value{
		"error.account": {"user", "host"},
		"error.global":  {},
		"error.host":    {"host"},
		"error.thread":  {"thread"},
		"error.user":    {"user"},
	} {
		row := append([]driver.Value{int64(1), "1064", "ER_PARSE_ERROR"}, groups...)
		tests = append(tests, test{name, truncate, row, drop}, test{name, truncateZero, row, zero})
	}

	for _, tt := range tests {
		t.Run(tt.name+" "+tt.domain.Errors["truncate-timeout"], func(t *testing.T) {
			var readErr error
			db := mock.RowDB(&readErr, tt.row...)
			defer db.Close()
			c, err := metrics.Make(tt.name, blip.CollectorFactoryArgs{DB: db, MonitorId: "m1"})
			require.NoError(t, err)
			tt.domain.Name = tt.name
			_, err = c.Prepare(t.Context(), blip.Plan{Levels: map[string]blip.Level{
				"level": {Name: "level", Collect: map[string]blip.Domain{tt.name: tt.domain}},
			}})
			require.NoError(t, err)

			first, err := c.Collect(t.Context(), "level")
			require.NoError(t, err)
			require.NotEmpty(t, first)

			readErr = errors.New("lost connection")
			got, err := c.Collect(t.Context(), "level")
			require.ErrorIs(t, err, readErr)
			assert.Empty(t, got)

			readErr = nil
			got, err = c.Collect(t.Context(), "level")
			require.NoError(t, err)
			assert.Equal(t, tt.next(first), got, "first sample after the failed read")

			got, err = c.Collect(t.Context(), "level")
			require.NoError(t, err)
			assert.Equal(t, first, got, "second sample after the failed read")
		})
	}
}
