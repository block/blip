// Copyright 2026 Block, Inc.

package sqlutil_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/block/blip/v2/sqlutil"
	"github.com/block/blip/v2/test"
	"github.com/block/blip/v2/test/mock"
)

func TestRowToMap(t *testing.T) {
	_, db, err := test.Connection("mysql80")
	if err != nil {
		if test.Build {
			t.Skip("mysql80 not running")
		}
		t.Fatal(err)
	}
	defer db.Close()

	row, err := sqlutil.RowToMap(t.Context(), db, "SELECT 1 AS i, 'a' AS s, NULL AS n, 1.5 AS d, CAST('2026-01-02 03:04:05' AS DATETIME) AS t")
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"i": "1", "s": "a", "n": "", "d": "1.5", "t": "2026-01-02T03:04:05Z"}, row)

	row, err = sqlutil.RowToMap(t.Context(), db, "SELECT 1 AS i FROM DUAL WHERE 1=0")
	require.NoError(t, err)
	assert.Nil(t, row, "zero rows")
}

func TestRowToMapReturnsRowError(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	row, err := sqlutil.RowToMap(ctx, mock.ContextDB("col"), "SELECT 1")
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Nil(t, row)
}
