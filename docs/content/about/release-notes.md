---
weight: 0
---

## v2

This is a new major version. It added external database module support, new metric domains, runtime debug controls, extensible AWS Secrets Manager parsing, and a more resilient Datadog delivery path.

As described in the [Blip versioning guidelines](https://github.com/block/blip/blob/main/CONTRIBUTING.md#versioning), this series is not entirely backwards-compatible with v1.2. Integrations that use the affected exported APIs must be updated before upgrading.

### Integration API changes

|Component|v1.2|v2|
|---------|----|----|
|AWS secret password helper|`aws.Secret.Password(context.Context) (string, error)`|Removed; use `GetSecret` or `GetSecretPayload`|
|Database credential type|`dbconn.Credentials`|`blip.DbCredentials`|
|Database credential callback|Returned `dbconn.Credentials`|Returns `blip.DbCredentials`|
|Default connection factory|`NewConnFactory(awsConfig, modifyDB)`|`NewConnFactory(awsConfig, modifyDB, ...ConnFactoryOption)`|
|Database-size query helper|Returned `(string, error)`|Returns `(string, []interface{}, error)`|
|Table-size query helper|Returned `(string, error)`|Returns `(string, []interface{}, error)`|
|Table-I/O query helper|Returned `string`|Returns `(string, []interface{})`|
|`heartbeat.BlipReader` values|Comparable|Not comparable|

To upgrade an integration:

1. Update imports from `github.com/cashapp/blip/...` to `github.com/block/blip/v2/...` and require the newest `github.com/block/blip/v2`. For v2.1.0, use `github.com/cashapp/blip/v2/...` instead: it was released before the module was renamed.
2. Replace `dbconn.Credentials` with `blip.DbCredentials` and update any `dbconn.CredentialFunc` implementations.
3. Accept the new variadic options argument when storing or wrapping `dbconn.NewConnFactory`; ordinary two-argument calls continue to compile.
4. Capture the parameter slice returned by `DataSizeQuery`, `TableSizeQuery`, and `TableIoWaitQuery`, and pass it to the database query call.
5. Replace `aws.Secret.Password` calls with `GetSecret` for the default JSON object or `GetSecretPayload` plus a password secret parser for custom payloads.
6. Stop comparing `heartbeat.BlipReader` values directly; compare the relevant state exposed by the reader instead.

### Runtime changes

AWS Secrets Manager `password-secret` authentication now uses the secret's optional string `username` value instead of always using the configured monitor username. Remove `username` from the secret to retain the v1.2 behavior.

Default sink HTTP clients now have a 10-second whole-request timeout plus bounded connection and response-header timeouts. Custom HTTP client factories are unchanged.

### Unreleased

* Deprecated the `lock` parameter of `monitor.Loader` methods `Start`, `Stop`, and `Unload`; it will be removed in v3. `Start` still ignores it and always locks the loader, and `Stop` and `Unload` wait for the monitor to stop with either value.
* Changed the `monitor-stopped` event to set the monitor ID and the message `stopped in <duration>`. Previously the event's monitor ID was empty and its message was the monitor ID.
* Added `monitor-loader.stop-timeout` (default `3s`), how long a reload, unload, or API stop waits for a monitor to stop. Removed monitors now stop in parallel, outside the loader mutex, and a monitor that doesn't stop in time keeps stopping in the background.
* Added the `monitor-stop-timeout` event and the `error:stop` monitor status for a monitor that hasn't stopped within the stop timeout. Blip reports it again every 10 times the stop timeout until the monitor stops.
* Added `monitor.Loader.TryStart` and `monitor.StartResult`, which report whether a monitor started, is waiting for a monitor with the same ID to stop, was already running, was declined by the `StartMonitor` plugin, or failed to start. `POST /monitors/start` now returns 202 while a monitor with the same ID is still stopping (the monitor starts when it has stopped), and 409 when the monitor is already running, the plugin declines it, or it fails to start. `POST /monitors/stop` returns 202 when the monitor is still stopping after the stop timeout.
* Changed `monitor.Loader.Monitor` to return nil for an unknown monitor ID. Previously it panicked.
* Changed the loader to send the `monitor-stopped` and `monitor-stop-timeout` events from its stop goroutine, so an event receiver that panics on either event crashes Blip. Previously, when the API stopped a monitor, `net/http` recovered the panic. Event receivers must not panic.
* **Behavior change:** `monitor.Loader.Stop` now keeps the monitor stopped across `Load` and `StartMonitors` until `Start`, unless its config changes or it's removed and loaded again. Go callers that relied on the next reload to restart a stopped monitor must call `Start`. `POST /monitors/stop` keeps a monitor stopped across reloads, as before.
* **Behavior change:** `POST /monitors/start` now calls the `StartMonitor` plugin, so it returns 409 for a monitor that the plugin declines. Previously the API started the monitor directly and skipped the plugin, so it could start a monitor that the plugin filtered out. Integrations that start filtered monitors through the API must allow them in the plugin.
* A monitor stop, or a restart after a subsystem fails, no longer waits for the next collection tick, plan change check, or heartbeat. It cancels a collection, read-only check, or heartbeat write in progress, and drops metrics not yet sent to sinks.
* **Behavior change:** Applied `timeout-connect` (default `10s`) to MySQL connections. Previously it was ignored, so connecting to an unreachable host waited for the operating system TCP connect timeout. Set it to `0` to retain the old behavior. An invalid `timeout-connect` value, which used to be ignored, now fails config validation, so Blip doesn't start, or a monitor in a reload doesn't load. For example, a bare number such as `timeout-connect: 5` has no unit and is invalid; use `5s`.
* Added per-monitor fault counters, such as collector panics and timeouts, engine max runtime (EMR) timeouts, and dropped metrics, reported by the new [`GET /status/monitors/counters`]({{< ref "/api/status#get-statusmonitorscounters" >}}) API endpoint. Integrations can read them with the new `status.ReportCounters`, and register their own with `status.Counter`; the counter names are `status` constants like `status.COLLECTOR_PANICS`.
* Added the optional `sink.CounterSink` interface for sinks that report monitor status counters; the monitor calls `RegisterCounters` each time it starts. A custom sink that wraps `sink.Retry` must forward `RegisterCounters` to it, else the retry buffer's `sink-retry-dropped` counter isn't reported.
* Fixed the `engine-emr-timeout` event, which was defined but never sent. It's now sent once for each collection, or exporter scrape, that reaches the engine max runtime, so event receivers get one per EMR timeout.
* Fixed the `trx` and `stmt.current` collectors, the `repl.lag` collector's `repl-check` query, and the `wait.io.table` collector's column read, which didn't wrap query errors with `%w`, so a query stopped at the collector max runtime (CMR) was reported only as a `collector-error` event. They now wrap query errors with `%w`, so the query also counts in `collector-timeouts`.
* Fixed the `stmt.current` collector, which returned partial metrics and no error when reading rows failed, for example when the CMR stopped it mid-read. It now returns the error, so it's reported as a `collector-error` event, and a CMR timeout counts in `collector-timeouts`.
* Fixed the `wait.io.table` collector after a failed read. With `truncate-table=no`, or on a read error not caused by the CMR, it returned partial metrics and no error; it now returns the error and no metrics. With `truncate-table=yes` (the default), it doesn't truncate the table after a failed read, and the truncate error policy's metric setting (`drop` or `zero`) now applies to the next sample, which covers more than one interval. Previously, a failed query or row scan was followed by one sample reported as a one-interval delta, about twice too high. A failed read is also no longer subject to the truncate error policy's `ignore` and `stop` settings: previously, a CMR timeout mid-read also failed the truncate, so `ignore` hid the error and `stop` stopped the collector.
* Fixed the `repl.lag` collector's heartbeat reader, which kept running after its monitor stopped when `repl.lag` was collected at more than one level. It now stops when its monitor stops.
* Changed the engine to call a collector's `Prepare` cleanup func when `Prepare` returns an error with a non-nil cleanup func, and to call the cleanup funcs of the collectors already prepared when a later collector in the plan fails. Previously they were not called, so resources started in `Prepare` leaked.
* Fixed built-in sinks rejecting the retry options `buffer-size`, `send-timeout`, and `send-retry-wait`. Set these options in each built-in sink's options. The docs previously showed a separate `sinks.retry` section, which fails with "sink retry not registered".
* Added validation of the retry options: `buffer-size` must be from 1 to 10000, `send-timeout` must be greater than zero and at most 1m, and `send-retry-wait` must be greater than zero. Other values prevent the monitor from loading. Previously a built-in sink rejected any retry option, so no config that loaded before is affected.
* Changed the retry sink to stop waiting `send-retry-wait` between sends when `send-timeout` expires. Previously a send cycle could run past `send-timeout` by up to one `send-retry-wait`.
* Added `sink.RetryArgs.Validate` and the `sink.MAX_RETRY_BUFFER_SIZE` and `sink.MAX_RETRY_SEND_TIMEOUT` constants. `sink.NewRetry` doesn't call `Validate`, so custom sinks that build `RetryArgs` from user input should call it first.
* Fixed `repl.lag` at multiple levels with the Blip heartbeat writer: `report-no-heartbeat` now applies at every level, not only at one random level. Levels that don't set `writer`, or set it to `auto`, use the writer set at another level. Previously each of these levels auto-detected its own writer, so it could use `pfs` while another level used `blip`. The writer options `repl-check`, `table`, `source-id`, `source-role`, and `network-latency` are read from one level: the first level, by name, that sets `writer` to `pfs` or `blip`, else the first level that collects `repl.lag`.
* **Behavior change:** The `repl.lag` heartbeat reader now uses `repl-check`; previously it ignored it at every level. With the Blip heartbeat writer and `repl-check` set, an instance that isn't a replica now drops `repl.lag.current`, or reports -1 with `report-not-a-replica=yes`, instead of reporting heartbeat lag.
* **Behavior change:** Plans that set the `repl.lag` `writer` to `pfs` at one level and `blip` at another now fail to prepare, and the monitor keeps retrying the plan. Previously each level used its own writer. Set the same `writer` at every level, or set it at one level only.
* Changed `heartbeat.BlipReader.Stop` to wait for the reader to return, which takes up to the heartbeat read timeout (2s) if a heartbeat query is running. Previously the reader could report status after its monitor was stopped and removed, so the removed monitor reappeared in [`GET /status/monitors`]({{< ref "/api/status#get-statusmonitors" >}}).
* **Behavior change:** Fixed `monitor-loader.stop-loss` to count the net drop in the number of monitors. Previously it compared the number of removed monitors with the number loaded, so a small removal could trigger stop-loss and removing every monitor could not. A percent stop-loss (for example, `50%`) never triggered; it now triggers when the drop is greater than that percent of the monitors loaded before the reload.
* **Behavior change:** Changed the default MySQL connection factory to wait up to 30s (`dbconn.DefaultCredentialTimeout`) for a monitor's first credentials. Previously it waited 500ms, so AWS Secrets Manager or IAM auth credentials often failed on the first try with `request canceled, context deadline exceeded` when the AWS SDK first had to fetch AWS credentials (for example, EKS IRSA plus a cross-account `AssumeRole`). The monitor retried, but loading shared plans from `plans.table` failed, so Blip exited at startup. Added the `dbconn.WithCredentialTimeout` option to change it; a negative value panics. A monitor stopped while it waits for credentials can take up to the credential timeout to stop. If its plans are in a table, it can take twice that, because loading them makes another connection. Blip startup can wait up to the credential timeout when it loads shared plans from `plans.table`. When no monitors are configured and the top-level `aws` config sets `iam-auth` or `password-secret`, local auto-detect can also wait up to the credential timeout for each user and socket it tries. Zero disables the timeout, so a hung credentials source can block a monitor stop or Blip startup indefinitely.
* Fixed `aws.Secret.GetSecretPayload`, `aws.Secret.GetSecret`, and `blip.DefaultPasswordSecretParser`, which formatted errors with `%s`, and `aws.ConfigFactory.Make`, which dropped the IMDS error when AWS region auto-detection failed. Callers couldn't use `errors.As` or `errors.Is` to detect the underlying error, such as `*aws.RequestCanceledError` or a Secrets Manager API error type. They now wrap the error; error messages are unchanged.
* Fixed the `repl` collector on MySQL 8.1–8.4 (with patch below 22, including MySQL 8.4 and Aurora MySQL 8.4) and MySQL 9.x+. Previously it checked `major == 8 && patch >= 22`, so it kept running `SHOW SLAVE STATUS` (removed in MySQL 8.4) and reading `Master_Host`. `Prepare` now probes `SHOW REPLICA STATUS` directly, falls back to `SHOW SLAVE STATUS` on syntax error (1064), returns an error on unexpected probe errors so the engine retries `Prepare` with backoff, and `Collect` reads `Source_Host` when present else `Master_Host`. Also fixed `sqlutil.MySQLVersion` and `sqlutil.MySQLVersionGTE` to handle parse errors without panicking, accept 4-part version strings, and strip whitespace and distribution suffixes (such as `-log` and Debian/Ubuntu MariaDB suffixes) before parsing and comparing versions.
* Fixed the `autoinc`, `error.*`, `innodb`, `innodb.buffer-pool`, `percona.response-time`, `size.binlog`, `size.table`, `status.global`, and `var.global` collectors, which returned partial metrics and no error when reading rows failed, for example when the CMR stopped a read. They now return the error and no metrics, so it's reported as a `collector-error` event, and a CMR timeout counts in `collector-timeouts`. If an `error.*` collector with `truncate-table: yes` can't read its table, it now applies the metric part of the `truncate-timeout` error policy (drop or zero) to its next sample, because that sample covers more than one interval. The `repl` collector and `plan.ReadTable`, which reads plans from a MySQL table, now also return the error.
* Fixed the `zero` metric policy for truncate errors in the `error.*`, `query.response-time`, and `wait.io.table` collectors. The zero values had no groups or metadata, so they were reported as a separate series without labels, such as the database and table. They now keep the groups and metadata of the metrics they replace.
* Fixed the `repl.lag` collector with `writer` set to `pfs` or `auto`. It stopped the whole Blip process when it couldn't read a row from the Performance Schema, and its query ignored the CMR. It now returns the error, and its query stops at the CMR. If the query runs out of time while `auto` detects the writer, `Prepare` returns the error instead of choosing the Blip heartbeat.
* Changed the `chronosphere` sink to stop its HTTP request when the send context ends, so it honors `send-timeout`, and the `percona.response-time` collector to stop its flush query at the CMR. Previously both could run without a limit.
* Changed the default MySQL connection factory to return an error when it can't register the TLS config, for example when the monitor ID is a value that the MySQL driver reserves, such as `true`. Previously it ignored the error.
* Changed errors from config and plan loading, collector `Prepare`, and other places to wrap the original error with `%w`. The error text is the same.
* Fixed a panic on startup when the config sets `http.proxy`, caused by a typo in the field's YAML tag.
* Replaced the archived `gopkg.in/yaml.v2` module with `go.yaml.in/yaml/v2`, its maintained fork. Config and plan files load the same.
* **Behavior change:** Events, debug info, and startup errors are now printed by the Go `log/slog` package in `key=value` format, for example `time=2026-01-02T15:04:05.123-08:00 level=ERROR msg="..." event=collector-error monitor-id=db1`. Previously a line was, for example, `2026/01/02 15:04:05.123456 [collector-error          ] [db1] ERROR: ...`. Update anything that parses these lines. A message with more than one line, such as a panic, is now printed on one line with `\n` in it. Errors still go to STDERR and info events to STDOUT. A custom event receiver gets the same events as before, and the `log` sink's output is unchanged.
* Changed `blip.Debug` so that `go vet` treats it like `fmt.Printf`. In a program that imports Blip, `go test` now reports calls with a format string that isn't constant, such as `blip.Debug(err.Error())`, or with the wrong arguments. Use `blip.Debug("%s", err)`.
* Updated the AWS SDK for Go. Failed AWS API calls retry sooner than before (the SDK's first retry delays are about 50 milliseconds, or 1 second when AWS throttles the call), and HTTP 429 responses are now retried. The `aws.rds` collector now uses the CBOR protocol for CloudWatch instead of the query protocol, which changes the request path and content type; an HTTP proxy that filters on these must allow them. Programs that import Blip get the same SDK versions, in which some fields are now pointers, like `Port` in the RDS `types.Endpoint`.
* **Breaking change:** Removed the `signalfx` sink and, for programs that import Blip, `sink.SignalFx` and `sink.NewSignalFx`. The SignalFx library is no longer supported by its authors, and Blip's maintainers don't have SignalFx to test with. Blip does not start if the config still has `signalfx` in `sinks`; it prints the error `sink signalfx not registered`. Remove it before you upgrade. To keep sending metrics to SignalFx, register [a sink plugin]({{< ref "/develop/sinks" >}}) with the same name.
* Updated the Datadog, Prometheus, snappy, and protobuf modules. Metrics sent by all sinks are the same as before. DogStatsD metrics can carry more container origin fields, for example when `DD_EXTERNAL_ENV` is set.
* Updated the MySQL driver (`go-sql-driver/mysql`) to v1.11.0. Its authors now support MySQL 8.0 and newer only. Blip still works with MySQL 5.7, but driver problems specific to 5.7 might not be fixed.
* Fixed quoted values in a `my.cnf` file that contain `#` or `;`, like `password="a#b"`. Previously Blip cut the value at that character, so it could not log in. Now it reads the whole value, like the `mysql` client.
* **Breaking change for programs that import Blip:** Renamed the Go module from `github.com/cashapp/blip/v2` to `github.com/block/blip/v2`, to match the GitHub repository. Replace the old path with the new one in every import, in `go.mod`, and in any `-ldflags "-X ..."` build flag, which has no effect if its path is wrong. v2.1.0 and older versions remain available at the old path, but the `go` command can't upgrade the old path to a newer version. A program must not import both paths: Go treats them as different packages, so types don't match, and collectors or sinks registered with one are unknown to the other. Metrics, config, and plans are unchanged.
* Changed the minimum Go version from 1.24 to 1.26 for programs that import Blip. Blip itself builds and is tested with Go 1.27.

### v2.1.0 (10 Aug 2026)

Version v2.0.0 was withdrawn before release completion because its module path lacked the `/v2` suffix required by Go modules. v2.1.0 is the first usable v2 release.

* Added the required `/v2` module and import path for the v2 series.
* Added opt-in external database module registration with opaque module-owned configuration and strict validation.
* Added composable database providers, engine-neutral credential callbacks, and collector access to monitor-owned database resources.
* Added collector database compatibility metadata and plan validation against each monitor's database type.
* Hardened monitor teardown to stop collectors before releasing database providers.
* Added the `autoinc` domain for auto-increment column utilization.
* Added the `error.account`, `error.global`, `error.host`, `error.thread`, and `error.user` domains.
* Added the `innodb.buffer-pool` domain.
* Added runtime debug toggling through `GET /debug` and `SIGUSR1`.
* Added customizable parsing of AWS Secrets Manager `SecretString` and `SecretBinary` payloads.
* Added bounded and checkpointed Datadog payload submission to avoid oversized requests and resume partially acknowledged batches.
* Prevented sink requests from blocking metric delivery indefinitely.
* Preserved complete metric metadata and isolated counter state in the delta sink.
* Redacted database, sink, and authenticated proxy credentials from debug logs.
* Fixed query construction to use driver parameter interpolation across collectors and heartbeats.
* Fixed interpolation of multiple environment and monitor placeholders in one value.
* Fixed nondeterministic `query.response-time` bucket selection and added detailed latency diagnostics.
* Fixed a shutdown panic in signal handling.
* Updated the test matrix from MySQL 5.7 to MySQL 8.4 and refreshed dependencies.

---

## v1.2

This is a new series (new minor version).
A quick summary of what's new in this series:

* "Engine v2": monitor.Engine was rewritten to better handle long-running collectors, which simplifies delta counter handling in the new sink.Delta.
Previously, two levels could run in parallel because metrics were originally designed and intended to be stateless.
But delta counters are implicitly stateful: interval 1 is required before interval 2 in order to calculate the delta.
Serial level collection solves the order problem but then requires new handling for long-running domains.
Engine v2 handles all collection cases (normal and edge) correctly and consistently.

As per the [Blip versioning guidelines](https://github.com/block/blip/blob/main/CONTRIBUTING.md#versioning), this new series is ***not*** entirely backwards-compatible with v1.1 due to these changes:

|# |Component|v1.0|v1.1|
|--|---------|----|----|
|1 |`blip.Plugins`|`TransformMetrics func(*Metrics)`|`TransformMetrics func([]*Metrics) error`|
|2 |Events|See below|See below|

How to upgrade (by number in the table above):

1. The first argument changed from one `*blip.Metrics` to a slice of metrics, and it returns an error.
Update your `TransformMetrics` plugin function to match, and you'll most likely wrap its original logic in a `for` loop, like:

```go
func(metrics []*blip.Metrics) error {

    for _, m := range metrics {
        /* Original logic */
    }
    return nil
}
```

2. If using an integration that works with Blip events, see [event/list.go](https://github.com/block/blip/blob/main/event/list.go) for the new event names.

### v1.2.1 (19 Jul 2024)

* Fixed bug (panic) in `monitor/level_collector` when plan has no levels.
* Added `plan/default.None`.

### v1.2.0 (2 Jul 2024)

* Rewrote monitor.Engine ("engine v2") and some of level collector (LCO)
  * Removed parallel level collection; made level collection serial
  * Fixed long-running domain handling
  * Added collector max runtime (CMR) context _per domain_ equal to minimum level frequency
  * Added [`ErrMore`](https://block.github.io/blip/develop/collectors/#long-running)
  * Added collector fault fencing: collector and its results are fenced off (dropped) if non-responsive or returns too late
  * Added domain priority: collectors are started by ascending domain frequency (e.g. 5s domain collectors start before 20s domain collectors)
* Added `blip.Metrics.Interval` field
* Added `sink.Delta` wrapper for automatic/transparent delta counter handling
* Removed multi-component status
* Renamed and added several events
* Changed `blip.Plugins.TransformMetrics`
* Changed testing default from MySQL 5.7 to MySQL 8.0

---

## v1.1

This is a new series (new minor version).
A quick summary of what's new in this series:

* The Datadog sink sends delta counters, which is what Datadog expects.
* The repl.lag collector defaults to MySQL 8.x Performance Schema replication tables.

As per the [Blip versioning guidelines](https://github.com/block/blip/blob/main/CONTRIBUTING.md#versioning), this new series is ***not*** entirely backwards-compatible with v1.0 due to these changes:

|# |Component|v1.0|v1.1|
|--|---------|----|----|
|1 |`datadog` sink|Sends cumulative counters|Sends delta counters|
|2 |`repl.lag` collector|Default `writer=blip`|Default `writer=auto` will use Performance Schema on MySQL 8.x|

How to upgrade (by number in the table above):

1. Datadog counters are deltas by default, so the new behavior works better. Use [`.as_rate()`](https://docs.datadoghq.com/metrics/custom_metrics/type_modifiers/?tab=count) instead of the [`rate()` function](https://docs.datadoghq.com/dashboards/functions/rate/). Note that Datadog charts work best when the interval is set for each metric.
2. To continue using Blip heartbeats, explicitly configure `repl.lag` with option `writer=blip`.

### v1.1.0 (17 Jun 2024)

* `datadog` sink:
  * Changed to send delta counters instead of cumulative counters (PR #106)
* `repl.lag` collector:
  * Added MySQL 8.x Performance Schema support (auto-detected or writer=pfs) (PR #118)
* `wait.io.table` collector:
  * Added `count_star` to metrics
* Added sink `prom-pushgateway` ([Prometheus Pushgateway](https://github.com/prometheus/pushgateway))
* Updated built-in AWS RDS CA from rds-ca-2019 to the global bundle (PR #113)
* Made HA manager a configurable plugin (PR #116)
* Changed `max_used_connetions` to gauge (PR #111)
* Fixed GitHub Dependabot alerts

---

## v1.0

### v1.0.2 (03 Jul 2023)

* `datadog` sink:
  * Fixed timestamps: DD expects timestamp as seconds, not milliseconds
  * Send new `event.SINK_ERROR` and debug DD API errors on successful request
* `query.response-time` and `wait.io.table` collectors:
  * Added `truncate-timeout` option and error policy
  * Fixed docs: option `truncate-table` defaults to "yes"
* Fixed GitHub Dependabot alerts

### v1.0.1 (02 Mar 2023)

* `datadog` sink:
  * Fixed intermittent panic
  * Fixed HTTP error 413 (payload too large) by dynamically partitioning metrics
  * Added option `api-compress` (default: yes)
* `repl` collector:
  * Added option `report-not-a-replica`
  * Moved pkg vars `statusQuery` and `newTerms` to `Repl` to handle multiple collectors on different versions
  * Fixed docs (only `repl.running` is currently collected)
* Updated `aws/AuthToken.Password`: pass context to `auth.BuildAuthToken`
* Fixed GitHub Dependabot alerts
* Fixed `blip.VERSION`

### v1.0.0 (22 Dec 2022)

* First GA, production-ready release.
