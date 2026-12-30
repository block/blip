// Copyright 2026 Block, Inc.

package blip

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDebug(t *testing.T) {
	var buf bytes.Buffer
	origLog, origDebugging := debugLog, Debugging
	defer func() { debugLog, Debugging = origLog, origDebugging }()
	debugLog = newDebugHandler(&buf)

	Debugging = false
	Debug("off")
	assert.Empty(t, buf.String())

	Debugging = true
	Debug("%s: %d%%", "m1", 50)
	assert.Regexp(t, `^time=\S+ level=DEBUG source=blip_debug_test\.go:\d+ msg="m1: 50%"\n$`, buf.String())
}
