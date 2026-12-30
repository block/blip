// Copyright 2026 Block, Inc.

package percona

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/block/blip/v2"
)

// flushDB is a database where queries return zero rows and statements block
// until their context ends, or for 5s to bound a test if the context is ignored.
type flushDB struct{}

func (flushDB) Connect(context.Context) (driver.Conn, error) { return flushDB{}, nil }
func (flushDB) Driver() driver.Driver                        { return nil }
func (flushDB) Prepare(string) (driver.Stmt, error)          { return nil, errors.New("not supported") }
func (flushDB) Begin() (driver.Tx, error)                    { return nil, errors.New("not supported") }
func (flushDB) Close() error                                 { return nil }

func (flushDB) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return noRows{}, nil
}

func (flushDB) ExecContext(ctx context.Context, _ string, _ []driver.NamedValue) (driver.Result, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(5 * time.Second):
		return driver.ResultNoRows, nil
	}
}

type noRows struct{}

func (noRows) Columns() []string         { return []string{"time", "count", "total"} }
func (noRows) Close() error              { return nil }
func (noRows) Next([]driver.Value) error { return io.EOF }

func TestQRTFlushTimeout(t *testing.T) {
	db := sql.OpenDB(flushDB{})
	defer db.Close()

	c := NewQRT(db)
	_, err := c.Prepare(t.Context(), blip.Plan{Levels: map[string]blip.Level{
		"level": {
			Name:    "level",
			Collect: map[string]blip.Domain{blip_domain: {Name: blip_domain, Metrics: []string{"p99"}}},
		},
	}})
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	metrics, err := c.Collect(ctx, "level")
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Empty(t, metrics)
}
