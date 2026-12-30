// Copyright 2026 Block, Inc.

package event

import (
	"bytes"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLog(t *testing.T) {
	var out, err bytes.Buffer
	origOut, origErr := stdout, stderr
	defer func() { stdout, stderr = origOut, origErr }()
	stdout = slog.New(slog.NewTextHandler(&out, nil))
	stderr = slog.New(slog.NewTextHandler(&err, nil))

	info := Event{Event: MONITOR_STARTED, MonitorId: "m1", Message: "started"}
	fail := Event{Event: COLLECTOR_ERROR, MonitorId: "m1", Message: "it failed", Error: true}

	// By default, only errors
	Log{}.Recv(info)
	Log{}.Recv(fail)
	assert.Empty(t, out.String())
	assert.Regexp(t, `^time=\S+ level=ERROR msg="it failed" event=collector-error monitor-id=m1\n$`, err.String())

	Log{All: true}.Recv(info)
	assert.Regexp(t, `^time=\S+ level=INFO msg=started event=monitor-started monitor-id=m1\n$`, out.String())
}
