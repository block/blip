// Copyright 2026 Block, Inc.

package sink_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/block/blip/v2"
	"github.com/block/blip/v2/sink"
)

func TestChronosphereSend(t *testing.T) {
	var contentType string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		contentType = r.Header.Get("Content-Type")
	}))
	defer server.Close()

	s, err := sink.NewChronosphere("m1", map[string]string{"url": server.URL}, nil)
	require.NoError(t, err)
	require.NoError(t, s.Send(t.Context(), &blip.Metrics{Begin: time.Now()}))
	assert.Equal(t, "application/octet-stream", contentType)
}

func TestChronosphereSendTimeout(t *testing.T) {
	stop := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-stop:
		case <-time.After(5 * time.Second): // bounds the test if Send ignores its context
		}
	}))
	defer server.Close()
	defer close(stop) // before Close, which waits for the handler

	s, err := sink.NewChronosphere("m1", map[string]string{"url": server.URL}, nil)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	err = s.Send(ctx, &blip.Metrics{Begin: time.Now()})
	require.ErrorIs(t, err, context.DeadlineExceeded)
}
