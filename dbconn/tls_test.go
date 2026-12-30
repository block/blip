// Copyright 2026 Block, Inc.

package dbconn_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/block/blip/v2"
	"github.com/block/blip/v2/dbconn"
)

// TestMakeTLSRegisterError verifies that Make returns an error when the MySQL
// driver rejects the TLS config name, which is the monitor ID. Else, Blip
// connects with the driver's meaning of the name, not the monitor's TLS config.
func TestMakeTLSRegisterError(t *testing.T) {
	f := dbconn.NewConnFactory(nil, nil)
	cfg := blip.ConfigMonitor{
		MonitorId: "true", // reserved by the driver
		Username:  "root",
		Password:  "test",
		Hostname:  "127.0.0.1:33999",
		TLS:       blip.ConfigTLS{CA: "../aws/rds-global-bundle.pem"},
	}
	db, dsn, err := f.Make(cfg)
	require.ErrorContains(t, err, "cannot register TLS config")
	assert.Nil(t, db)
	assert.Empty(t, dsn)

	cfg.MonitorId = "m1"
	db, dsn, err = f.Make(cfg)
	require.NoError(t, err)
	defer db.Close()
	assert.Contains(t, dsn, "tls=m1")
}
