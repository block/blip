// Copyright 2024 Block, Inc.

package repl

import (
	"context"
	"database/sql"
	"database/sql/driver"
	stderrors "errors"
	"io"
	"testing"

	"github.com/go-sql-driver/mysql"

	"github.com/cashapp/blip/v2"
	"github.com/cashapp/blip/v2/errors"
	"github.com/cashapp/blip/v2/test"
)

type rowQueryResult struct {
	query string
	row   map[string]string
	err   error
}

type fakeRowQueries struct {
	t       *testing.T
	results []rowQueryResult
	n       int
}

func (f *fakeRowQueries) rowToMap(ctx context.Context, query string) (map[string]string, error) {
	f.t.Helper()
	if f.n >= len(f.results) {
		f.t.Fatalf("unexpected query %q", query)
	}
	res := f.results[f.n]
	f.n++
	if query != res.query {
		f.t.Fatalf("query %d = %q, expected %q", f.n, query, res.query)
	}
	return res.row, res.err
}

func (f *fakeRowQueries) verify(t *testing.T) {
	t.Helper()
	if f.n != len(f.results) {
		t.Fatalf("executed %d queries, expected %d", f.n, len(f.results))
	}
}

func newTestRepl(rowToMap rowToMapFunc) *Repl {
	return &Repl{
		rowToMap: rowToMap,
		atLevel:  map[string]replMetrics{},
		errPolicy: map[string]*errors.Policy{
			ERR_NO_ACCESS: errors.NewPolicy(""),
		},
		dropNotAReplica: map[string]bool{},
		statusQuery:     replicaStatusQuery,
	}
}

func replPlan(opts map[string]string, errPolicies map[string]string) blip.Plan {
	if opts == nil {
		opts = map[string]string{
			OPT_REPORT_NOT_A_REPLICA: "yes",
		}
	}
	return blip.Plan{
		Levels: map[string]blip.Level{
			"kpi": {
				Name: "kpi",
				Collect: map[string]blip.Domain{
					DOMAIN: {
						Name:    DOMAIN,
						Metrics: []string{"running"},
						Options: opts,
						Errors:  errPolicies,
					},
				},
			},
		},
	}
}

func TestPrepareAndCollectReplicaStatus(t *testing.T) {
	fake := &fakeRowQueries{
		t: t,
		results: []rowQueryResult{
			{query: replicaStatusQuery, row: nil, err: nil},
			{
				query: replicaStatusQuery,
				row: map[string]string{
					"Replica_IO_Running":  "Yes",
					"Replica_SQL_Running": "Yes",
					"Last_Errno":          "0",
					"Source_Host":         "src-84.example",
				},
			},
			{
				query: replicaStatusQuery,
				row: map[string]string{
					"Replica_IO_Running":  "No",
					"Replica_SQL_Running": "Yes",
					"Last_Errno":          "0",
					"Source_Host":         "src-84.example",
				},
			},
			{query: replicaStatusQuery, row: nil, err: nil},
		},
	}
	c := newTestRepl(fake.rowToMap)

	if _, err := c.Prepare(context.Background(), replPlan(nil, nil)); err != nil {
		t.Fatal(err)
	}
	if c.statusQuery != replicaStatusQuery {
		t.Fatalf("statusQuery = %q, expected %q", c.statusQuery, replicaStatusQuery)
	}

	// Running replica
	metrics, err := c.Collect(context.Background(), "kpi")
	if err != nil {
		t.Fatal(err)
	}
	if len(metrics) != 1 || metrics[0].Name != "running" || metrics[0].Value != 1 || metrics[0].Meta["source"] != "src-84.example" {
		t.Fatalf("metrics = %+v, expected running=1 source=src-84.example", metrics)
	}

	// Stopped replica
	metrics, err = c.Collect(context.Background(), "kpi")
	if err != nil {
		t.Fatal(err)
	}
	if len(metrics) != 1 || metrics[0].Name != "running" || metrics[0].Value != 0 || metrics[0].Meta["source"] != "src-84.example" {
		t.Fatalf("metrics = %+v, expected running=0 source=src-84.example", metrics)
	}

	// Not a replica
	metrics, err = c.Collect(context.Background(), "kpi")
	if err != nil {
		t.Fatal(err)
	}
	if len(metrics) != 1 || metrics[0].Name != "running" || metrics[0].Value != NOT_A_REPLICA || metrics[0].Meta["source"] != "" {
		t.Fatalf("metrics = %+v, expected running=-1 source=\"\"", metrics)
	}

	fake.verify(t)
}

func TestCollectDropsNotAReplicaWhenDisabled(t *testing.T) {
	fake := &fakeRowQueries{
		t: t,
		results: []rowQueryResult{
			{query: replicaStatusQuery, row: nil, err: nil},
			{query: replicaStatusQuery, row: nil, err: nil},
		},
	}
	c := newTestRepl(fake.rowToMap)

	plan := replPlan(map[string]string{OPT_REPORT_NOT_A_REPLICA: "no"}, nil)
	if _, err := c.Prepare(context.Background(), plan); err != nil {
		t.Fatal(err)
	}
	metrics, err := c.Collect(context.Background(), "kpi")
	if err != nil {
		t.Fatal(err)
	}
	if metrics != nil {
		t.Fatalf("metrics = %+v, expected nil when report-not-a-replica=no", metrics)
	}
	fake.verify(t)
}

func TestPrepareFallsBackToSlaveStatusOn1064(t *testing.T) {
	fake := &fakeRowQueries{
		t: t,
		results: []rowQueryResult{
			{
				query: replicaStatusQuery,
				err:   &mysql.MySQLError{Number: 1064, Message: "You have an error in your SQL syntax"},
			},
			{
				query: slaveStatusQuery,
				row: map[string]string{
					"Slave_IO_Running":  "Yes",
					"Slave_SQL_Running": "Yes",
					"Last_Errno":        "0",
					"Master_Host":       "src-57.example",
				},
			},
		},
	}
	c := newTestRepl(fake.rowToMap)

	if _, err := c.Prepare(context.Background(), replPlan(nil, nil)); err != nil {
		t.Fatal(err)
	}
	if c.statusQuery != slaveStatusQuery {
		t.Fatalf("statusQuery = %q, expected %q", c.statusQuery, slaveStatusQuery)
	}

	metrics, err := c.Collect(context.Background(), "kpi")
	if err != nil {
		t.Fatal(err)
	}
	if len(metrics) != 1 || metrics[0].Name != "running" || metrics[0].Value != 1 || metrics[0].Meta["source"] != "src-57.example" {
		t.Fatalf("metrics = %+v, expected running=1 source=src-57.example", metrics)
	}
	fake.verify(t)
}

func TestPrepareKeepsReplicaStatusOn1227AndAppliesErrorPolicy(t *testing.T) {
	err1227 := &mysql.MySQLError{
		Number:  1227,
		Message: "Access denied; you need (at least one of) the SUPER, REPLICATION CLIENT privilege(s) for this operation",
	}
	fake := &fakeRowQueries{
		t: t,
		results: []rowQueryResult{
			{query: replicaStatusQuery, err: err1227},
			{query: replicaStatusQuery, err: err1227},
		},
	}
	c := newTestRepl(fake.rowToMap)

	plan := replPlan(nil, map[string]string{
		ERR_NO_ACCESS: "ignore,stop,zero",
	})
	if _, err := c.Prepare(context.Background(), plan); err != nil {
		t.Fatal(err)
	}
	if c.statusQuery != replicaStatusQuery {
		t.Fatalf("statusQuery = %q, expected %q", c.statusQuery, replicaStatusQuery)
	}

	// First Collect hits 1227 -> policy ignore,stop,zero reports running=0 with nil error and stops.
	metrics, err := c.Collect(context.Background(), "kpi")
	if err != nil {
		t.Fatalf("Collect error = %v, expected nil under ignore policy", err)
	}
	if len(metrics) != 1 || metrics[0].Name != "running" || metrics[0].Value != 0 {
		t.Fatalf("metrics = %+v, expected running=0", metrics)
	}

	// Second Collect should be a no-op because policy set stop=true.
	metrics, err = c.Collect(context.Background(), "kpi")
	if err != nil || metrics != nil {
		t.Fatalf("second Collect = (%+v, %v), expected (nil, nil)", metrics, err)
	}
	fake.verify(t)
}

func TestPrepareReturnsErrorOnUnexpectedProbeError(t *testing.T) {
	probeErr := stderrors.New("connection reset")
	fake := &fakeRowQueries{
		t: t,
		results: []rowQueryResult{
			{query: replicaStatusQuery, err: probeErr},
		},
	}
	c := newTestRepl(fake.rowToMap)

	_, err := c.Prepare(context.Background(), replPlan(nil, nil))
	if !stderrors.Is(err, probeErr) {
		t.Fatalf("Prepare error = %v, expected error wrapping %v", err, probeErr)
	}
	fake.verify(t)
}

func TestCollectUsesMasterHostWhenSourceHostAbsent(t *testing.T) {
	// MariaDB 10.5+ accepts SHOW REPLICA STATUS while still returning Master_Host/Slave_* columns.
	fake := &fakeRowQueries{
		t: t,
		results: []rowQueryResult{
			{query: replicaStatusQuery, row: nil, err: nil},
			{
				query: replicaStatusQuery,
				row: map[string]string{
					"Slave_IO_Running":  "Yes",
					"Slave_SQL_Running": "Yes",
					"Last_Errno":        "0",
					"Master_Host":       "mariadb-src.example",
				},
			},
		},
	}
	c := newTestRepl(fake.rowToMap)

	if _, err := c.Prepare(context.Background(), replPlan(nil, nil)); err != nil {
		t.Fatal(err)
	}
	metrics, err := c.Collect(context.Background(), "kpi")
	if err != nil {
		t.Fatal(err)
	}
	if len(metrics) != 1 || metrics[0].Value != 1 || metrics[0].Meta["source"] != "mariadb-src.example" {
		t.Fatalf("metrics = %+v, expected running=1 source=mariadb-src.example", metrics)
	}
	fake.verify(t)
}

func TestPrepareSkipsProbeWhenDomainNotInPlan(t *testing.T) {
	c := newTestRepl(func(context.Context, string) (map[string]string, error) {
		t.Fatal("unexpected probe query when domain not in plan")
		return nil, nil
	})

	plan := blip.Plan{
		Levels: map[string]blip.Level{
			"kpi": {
				Name:    "kpi",
				Collect: map[string]blip.Domain{},
			},
		},
	}
	if _, err := c.Prepare(context.Background(), plan); err != nil {
		t.Fatal(err)
	}
}

type legacyReplConnector struct {
	queries *[]string
}

func (l legacyReplConnector) Connect(context.Context) (driver.Conn, error) {
	return legacyReplConn{queries: l.queries}, nil
}

func (l legacyReplConnector) Driver() driver.Driver { return legacyReplDriver{} }

type legacyReplDriver struct{}

func (legacyReplDriver) Open(string) (driver.Conn, error) {
	return nil, stderrors.New("unused")
}

type legacyReplConn struct {
	queries *[]string
}

func (c legacyReplConn) Prepare(string) (driver.Stmt, error) { return nil, stderrors.New("unused") }
func (c legacyReplConn) Close() error                        { return nil }
func (c legacyReplConn) Begin() (driver.Tx, error)           { return nil, stderrors.New("unused") }

func (c legacyReplConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	*c.queries = append(*c.queries, query)
	switch query {
	case replicaStatusQuery:
		return nil, &mysql.MySQLError{Number: 1064, Message: "You have an error in your SQL syntax"}
	case slaveStatusQuery:
		return &singleRowDriverRows{
			cols: []string{"Slave_IO_Running", "Slave_SQL_Running", "Last_Errno", "Master_Host"},
			vals: []driver.Value{[]byte("Yes"), []byte("Yes"), []byte("0"), []byte("legacy-src.example")},
		}, nil
	default:
		return nil, stderrors.New("unexpected query: " + query)
	}
}

type singleRowDriverRows struct {
	cols []string
	vals []driver.Value
	done bool
}

func (r *singleRowDriverRows) Columns() []string { return r.cols }
func (r *singleRowDriverRows) Close() error      { return nil }
func (r *singleRowDriverRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done = true
	copy(dest, r.vals)
	return nil
}

func TestNewReplFallsBackToSlaveStatusOn1064(t *testing.T) {
	var queries []string
	db := sql.OpenDB(legacyReplConnector{queries: &queries})
	defer db.Close()

	c := NewRepl(db)
	if _, err := c.Prepare(context.Background(), replPlan(nil, nil)); err != nil {
		t.Fatal(err)
	}
	if c.statusQuery != slaveStatusQuery {
		t.Fatalf("statusQuery = %q, expected %q", c.statusQuery, slaveStatusQuery)
	}

	metrics, err := c.Collect(context.Background(), "kpi")
	if err != nil {
		t.Fatal(err)
	}
	if len(metrics) != 1 || metrics[0].Name != "running" || metrics[0].Value != 1 || metrics[0].Meta["source"] != "legacy-src.example" {
		t.Fatalf("metrics = %+v, expected running=1 source=legacy-src.example", metrics)
	}
	if len(queries) != 2 || queries[0] != replicaStatusQuery || queries[1] != slaveStatusQuery {
		t.Fatalf("queries = %v, expected [%q %q]", queries, replicaStatusQuery, slaveStatusQuery)
	}
}

func TestCollectMySQL80And84(t *testing.T) {
	for _, version := range []string{"mysql80", "mysql84"} {
		t.Run(version, func(t *testing.T) {
			_, db, err := test.Connection(version)
			if err != nil {
				if test.Build {
					t.Skipf("%s not running", version)
				}
				t.Fatal(err)
			}
			defer db.Close()

			c := NewRepl(db)
			if _, err := c.Prepare(context.Background(), replPlan(nil, nil)); err != nil {
				t.Fatal(err)
			}
			if c.statusQuery != replicaStatusQuery {
				t.Fatalf("statusQuery = %q, expected %q", c.statusQuery, replicaStatusQuery)
			}

			metrics, err := c.Collect(context.Background(), "kpi")
			if err != nil {
				t.Fatal(err)
			}
			if len(metrics) != 1 || metrics[0].Name != "running" || metrics[0].Value != NOT_A_REPLICA {
				t.Fatalf("metrics = %+v, expected repl.running = %d", metrics, NOT_A_REPLICA)
			}
		})
	}
}
