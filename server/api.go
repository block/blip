// Copyright 2024 Block, Inc.

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"runtime"
	"strings"
	"time"

	"go.yaml.in/yaml/v2"

	"github.com/block/blip/v2"
	"github.com/block/blip/v2/event"
	"github.com/block/blip/v2/metrics"
	"github.com/block/blip/v2/monitor"
	"github.com/block/blip/v2/sink"
	"github.com/block/blip/v2/status"
)

type API struct {
	cfg           blip.Config
	monitorLoader *monitor.Loader
	// --
	httpServer *http.Server
	startTs    time.Time
}

func NewAPI(cfg blip.Config, ml *monitor.Loader) *API {
	api := &API{
		cfg:           cfg,
		monitorLoader: ml,
	}

	mux := http.NewServeMux()

	mux.HandleFunc("/config", api.config)
	mux.HandleFunc("/registered", api.registered)
	mux.HandleFunc("/version", api.version)

	mux.HandleFunc("/monitors", api.monitors)
	mux.HandleFunc("/monitors/stop", api.monitorsStop)
	mux.HandleFunc("/monitors/start", api.monitorsStart)
	mux.HandleFunc("/monitors/reload", api.monitorsReload)

	mux.HandleFunc("/status", api.status)
	mux.HandleFunc("/status/monitors", api.statusMonitors)
	mux.HandleFunc("/status/monitors/counters", api.statusMonitorsCounters)

	mux.HandleFunc("/debug", api.debug)

	api.httpServer = &http.Server{
		Addr:    cfg.API.Bind,
		Handler: mux,
	}

	return api
}

// ServeHTTP allows the API to statisfy the http.HandlerFunc interface.
func (api *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	api.httpServer.Handler.ServeHTTP(w, r)
}

// Run runs the API and restarts on error.
func (api *API) Run() error {
	api.startTs = time.Now()
	errChan := make(chan error, 1)
	for {
		go func() {
			var serr error // http Sever error
			defer func() { // catch panic
				if r := recover(); r != nil {
					b := make([]byte, 4096)
					n := runtime.Stack(b, false)
					serr = fmt.Errorf("PANIC: server API: %s\n%s", r, string(b[0:n]))
				}
				errChan <- serr
			}()
			blip.Debug("listen")
			serr = api.httpServer.ListenAndServe()
		}()
		err := <-errChan
		switch {
		case errors.Is(err, http.ErrServerClosed):
			blip.Debug("shutdown")
			return nil
		default:
			event.Errorf(event.SERVER_API_ERROR, "%s", err.Error())
			time.Sleep(1 * time.Second) // between crashes
		}
	}
}

// --------------------------------------------------------------------------
// Blip endpoints
// --------------------------------------------------------------------------

func (api *API) config(w http.ResponseWriter, r *http.Request) {
	blip.Debug("%v", r)
	q := r.URL.Query()
	if q.Has("json") {
		writeJSON(w, api.cfg)
	} else {
		if err := yaml.NewEncoder(w).Encode(api.cfg); err != nil {
			blip.Debug("error writing API response: %s", err)
		}
	}
}

// writeJSON writes v as the response body. It's too late to change the response
// status on error, which usually means that the client closed the connection.
func writeJSON(w http.ResponseWriter, v any) {
	if err := json.NewEncoder(w).Encode(v); err != nil {
		blip.Debug("error writing API response: %s", err)
	}
}

type registeredList struct {
	Collectors []string `json:"collectors"`
	Sinks      []string `json:"sinks"`
}

func (api *API) registered(w http.ResponseWriter, r *http.Request) {
	blip.Debug("%v", r)
	rl := registeredList{
		Collectors: metrics.List(),
		Sinks:      sink.List(),
	}
	writeJSON(w, rl)
}

func (api *API) version(w http.ResponseWriter, r *http.Request) {
	blip.Debug("%v", r)
	writeJSON(w, blip.VERSION)
}

func (api *API) debug(w http.ResponseWriter, r *http.Request) {
	blip.Debug("%v", r)
	blip.Debugging = !blip.Debugging
	writeJSON(w, map[string]bool{"debugging": blip.Debugging})
}

// --------------------------------------------------------------------------
// Monitor endpoints
// --------------------------------------------------------------------------

func (api *API) monitors(w http.ResponseWriter, r *http.Request) {
	blip.Debug("%v", r)
	ml := map[string]string{}
	m := api.monitorLoader.Monitors()
	for i := range m {
		ml[m[i].MonitorId()] = m[i].DSN() // redacted
	}
	writeJSON(w, ml)
}

func (api *API) monitorsReload(w http.ResponseWriter, r *http.Request) {
	blip.Debug("%v", r)
	if err := api.monitorLoader.Load(context.Background()); err != nil {
		switch {
		case errors.Is(err, monitor.ErrStopLoss):
			http.Error(w, "Stop-loss prevented reloading; see Blip error log for details", http.StatusPreconditionFailed)
		default:
			errMsg := html.EscapeString(fmt.Sprintf("Error reloading monitors: %s", err))
			http.Error(w, errMsg, http.StatusConflict)
		}
		return
	}

	api.monitorLoader.StartMonitors()
	w.WriteHeader(http.StatusOK)
}

func (api *API) monitorsStart(w http.ResponseWriter, r *http.Request) {
	blip.Debug("%v", r)
	monitorId, mon, ok := api.monitorId(w, r)
	if !ok {
		return // monitorId() wrote error response
	}
	blip.Debug("start %s", monitorId)
	// Start through the loader, not Monitor.Start, so the loader knows the
	// monitor is running and doesn't start it while it's still stopping.
	// Use the monitor's ID, not monitorId, which has CR and LF removed for
	// logging and messages.
	res, err := api.monitorLoader.TryStart(mon.MonitorId())
	writeStartResult(w, monitorId, res, err)
}

// writeStartResult writes the response to POST /monitors/start for the result
// of Loader.TryStart. monitorId is only for messages.
func writeStartResult(w http.ResponseWriter, monitorId string, res monitor.StartResult, err error) {
	if errors.Is(err, monitor.ErrMonitorNotLoaded) {
		// Removed by a reload after api.monitorId found it
		http.Error(w, fmt.Sprintf("monitor %s not loaded", html.EscapeString(monitorId)), http.StatusNotFound)
		return
	}
	if err != nil {
		errMsg := html.EscapeString(fmt.Sprintf("Error starting monitor %s: %s", html.EscapeString(monitorId), err))
		http.Error(w, errMsg, http.StatusConflict)
		return
	}
	switch res {
	case monitor.START_PENDING:
		http.Error(w, fmt.Sprintf("monitor %s is still stopping; it starts when it has stopped", html.EscapeString(monitorId)), http.StatusAccepted)
	case monitor.START_RUNNING:
		http.Error(w, fmt.Sprintf("Error starting monitor %s: already running", html.EscapeString(monitorId)), http.StatusConflict)
	case monitor.START_DECLINED:
		http.Error(w, fmt.Sprintf("Error starting monitor %s: declined by the StartMonitor plugin", html.EscapeString(monitorId)), http.StatusConflict)
	default:
		w.WriteHeader(http.StatusOK)
	}
}

func (api *API) monitorsStop(w http.ResponseWriter, r *http.Request) {
	blip.Debug("%v", r)
	monitorId, mon, ok := api.monitorId(w, r)
	if !ok {
		return // monitorId() wrote error response
	}
	blip.Debug("stop %s", monitorId)
	// Stop through the loader, not Monitor.Stop, so the loader knows the
	// monitor is stopped and the wait for it to stop is bounded. Use the
	// monitor's ID, not monitorId, which has CR and LF removed. The only
	// error is ErrStopTimeout.
	if err := api.monitorLoader.Stop(mon.MonitorId(), true); err != nil {
		http.Error(w, fmt.Sprintf("monitor %s is still stopping", html.EscapeString(monitorId)), http.StatusAccepted)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// --------------------------------------------------------------------------
// Status endpoints
// --------------------------------------------------------------------------

func (api *API) status(w http.ResponseWriter, r *http.Request) {
	blip.Debug("%v", r)
	status.Blip("uptime", "%d", int(time.Since(api.startTs).Seconds()))
	writeJSON(w, status.ReportBlip())
}

func (api *API) statusMonitors(w http.ResponseWriter, r *http.Request) {
	blip.Debug("%v", r)
	writeJSON(w, status.ReportMonitors())
}

func (api *API) statusMonitorsCounters(w http.ResponseWriter, r *http.Request) {
	blip.Debug("%v", r)
	writeJSON(w, status.ReportCounters())
}

// --------------------------------------------------------------------------
// Helper funcs

// monitorId returns the monitor ID from URL query param '?id=monitorId' if set.
// Else it returns an empty string and false. The caller must return without
// doing anything else on false because this func writes the HTTP error response
// on false.
func (api *API) monitorId(w http.ResponseWriter, r *http.Request) (string, *monitor.Monitor, bool) {
	monitorId := r.URL.Query().Get("id")
	if monitorId == "" {
		http.Error(w, "missing id=monitorId in query", http.StatusBadRequest)
		return "", nil, false
	}
	mon := api.monitorLoader.Monitor(monitorId)
	if mon == nil {
		http.Error(w, fmt.Sprintf("monitor %s not loaded", html.EscapeString(monitorId)), http.StatusNotFound)
		return "", nil, false
	}
	// Avoid code scanning alert "Log entries created from user input". The
	// returned ID is only for logging and messages: use mon.MonitorId() to
	// find the monitor again.
	monitorId = strings.ReplaceAll(monitorId, "\n", "")
	monitorId = strings.ReplaceAll(monitorId, "\r", "")
	return monitorId, mon, true
}
