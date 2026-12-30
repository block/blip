// Copyright 2026 Block, Inc.

package blip_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/block/blip/v2"
)

func loadConfig(t *testing.T, yaml string) (blip.Config, error) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "blip.yaml")
	require.NoError(t, os.WriteFile(file, []byte(yaml), 0o600))
	return blip.LoadConfig(file, blip.Config{}, true)
}

// TestLoadConfigYAMLValues pins how unusual YAML values load, because YAML
// packages and their major versions differ, and existing configs must load the
// same.
func TestLoadConfigYAMLValues(t *testing.T) {
	cfg, err := loadConfig(t, `
api:
  disable: on
http:
  proxy: http://proxy.local
tags:
  yes: yes
  off: off
  float: 1.10
  octal: 010
  exp: 1e3
  "null": null
  quoted: "null"
  tilde: "~"
`)
	require.NoError(t, err)
	assert.True(t, cfg.API.Disable)
	assert.Equal(t, "http://proxy.local", cfg.HTTP.Proxy)
	assert.Equal(t, map[string]string{
		"yes": "yes", "off": "off", "float": "1.10", "octal": "010", "exp": "1e3",
		"null": "", "quoted": "null", "tilde": "~",
	}, cfg.Tags)
}

func TestLoadConfigStrict(t *testing.T) {
	_, err := loadConfig(t, "api:\n  disable: true\n  disable: false\n")
	require.ErrorContains(t, err, "already set in", "duplicate key")

	_, err = loadConfig(t, "apis: {}\n")
	require.ErrorContains(t, err, "field apis not found", "unknown key")
}

// TestLoadConfigDatabaseTypes verifies the types that a database module gets
// for values nested in its config.
func TestLoadConfigDatabaseTypes(t *testing.T) {
	cfg, err := loadConfig(t, "monitors:\n- id: m1\n  database-config:\n    on: yes\n    n: 1\n    nested: {a: [1, x]}\n")
	require.NoError(t, err)
	require.Len(t, cfg.Monitors, 1)
	assert.Equal(t, blip.ConfigDatabase{
		"on": true, "n": 1,
		"nested": map[any]any{"a": []any{1, "x"}},
	}, cfg.Monitors[0].DatabaseConfig)
}
