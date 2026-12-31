// Copyright 2024 Block, Inc.

package dbconn_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/block/blip/v2"
	"github.com/block/blip/v2/dbconn"
)

func TestParseMyCnf(t *testing.T) {
	gotCfg, gotTLS, err := dbconn.ParseMyCnf("../test/mycnf/full-dsn")
	if err != nil {
		t.Error(err)
	}
	expectCfg := blip.ConfigMySQL{
		Username: "U",
		Password: "P",
		Hostname: "H:33560",
	}
	expectTLS := blip.ConfigTLS{
		CA:        "CA",
		Cert:      "CERT",
		Key:       "KEY",
		MySQLMode: "PREFERRED",
	}
	assert.Equal(t, expectCfg, gotCfg)
	assert.Equal(t, expectTLS, gotTLS)
}

func TestParseMyCnfSocketTLS(t *testing.T) {
	gotCfg, gotTLS, err := dbconn.ParseMyCnf("../test/mycnf/socket-tls")
	if err != nil {
		t.Error(err)
	}
	expectCfg := blip.ConfigMySQL{
		Username: "U",
		Password: "P",
		Socket:   "socketFile",
	}
	expectTLS := blip.ConfigTLS{
		MySQLMode: "PREFERRED",
	}
	assert.Equal(t, expectCfg, gotCfg)
	assert.Equal(t, expectTLS, gotTLS)
}

func TestParseMyCnfTLSVerifyCA(t *testing.T) {
	gotCfg, gotTLS, err := dbconn.ParseMyCnf("../test/mycnf/tls-verify-ca")
	if err != nil {
		t.Error(err)
	}
	expectCfg := blip.ConfigMySQL{
		Username: "root",
		Password: "foo",
	}
	expectTLS := blip.ConfigTLS{
		CA:        "CA",
		Cert:      "CRT",
		Key:       "KEY",
		MySQLMode: "VERIFY_CA",
	}
	assert.Equal(t, expectCfg, gotCfg)
	assert.Equal(t, expectTLS, gotTLS)
}

// TestParseMyCnfPassword checks that # and ; begin a comment, except in quotes,
// same as the mysql CLI.
func TestParseMyCnfPassword(t *testing.T) {
	tests := []struct {
		value  string
		expect string
	}{
		{`pass`, `pass`},
		{`"pass"`, `pass`},
		{`pass # comment`, `pass`},
		{`"pa#ss"`, `pa#ss`},
		{`'pa;ss'`, `pa;ss`},
		{`"pa #ss" # comment`, `pa #ss`},
	}
	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "my.cnf")
			require.NoError(t, os.WriteFile(file, []byte("[client]\npassword="+tt.value+"\nuser=U\n"), 0o600))
			cfg, _, err := dbconn.ParseMyCnf(file)
			require.NoError(t, err)
			assert.Equal(t, tt.expect, cfg.Password)
			assert.Equal(t, "U", cfg.Username)
		})
	}
}
