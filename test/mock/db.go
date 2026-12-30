// Copyright 2026 Block, Inc.

package mock

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
)

// ContextDB returns a *sql.DB for testing how collectors handle a query
// context that ends, without a running MySQL instance. Queries return rows
// with the given columns, but reading the rows blocks until the query context
// is done, then fails with its error, like a read that the collector max
// runtime (CMR) stops. A query with a context that is already done fails
// before it runs, like a query started after the CMR.
func ContextDB(columns ...string) *sql.DB {
	return sql.OpenDB(contextConnector{columns: columns})
}

var errNotSupported = errors.New("mock.ContextDB: not supported")

type contextConnector struct {
	columns []string
}

func (c contextConnector) Connect(context.Context) (driver.Conn, error) {
	return contextConn{columns: c.columns}, nil
}

func (c contextConnector) Driver() driver.Driver {
	return contextDriver{}
}

type contextDriver struct{}

func (contextDriver) Open(string) (driver.Conn, error) {
	return nil, errNotSupported
}

type contextConn struct {
	columns []string
}

var _ driver.QueryerContext = contextConn{}

func (c contextConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	return contextRows{ctx: ctx, columns: c.columns}, nil
}

func (contextConn) Prepare(string) (driver.Stmt, error) {
	return nil, errNotSupported
}

func (contextConn) Close() error {
	return nil
}

func (contextConn) Begin() (driver.Tx, error) {
	return nil, errNotSupported
}

type contextRows struct {
	ctx     context.Context
	columns []string
}

func (r contextRows) Columns() []string {
	return r.columns
}

func (contextRows) Close() error {
	return nil
}

func (r contextRows) Next([]driver.Value) error {
	<-r.ctx.Done()
	return r.ctx.Err()
}

// RowDB returns a *sql.DB for testing how collectors handle a read that fails
// part way, without a running MySQL instance. Queries return the given row,
// then fail with *readErr unless it's nil. Statements succeed and do nothing.
func RowDB(readErr *error, row ...driver.Value) *sql.DB {
	return sql.OpenDB(rowConnector{readErr: readErr, row: row})
}

type rowConnector struct {
	readErr *error
	row     []driver.Value
}

func (c rowConnector) Connect(context.Context) (driver.Conn, error) {
	return rowConn{rowConnector: c}, nil
}

func (rowConnector) Driver() driver.Driver {
	return contextDriver{}
}

type rowConn struct {
	contextConn
	rowConnector
}

var _ driver.ExecerContext = rowConn{}

func (c rowConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return &rowRows{rowConnector: c.rowConnector}, nil
}

func (rowConn) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	return driver.ResultNoRows, nil
}

type rowRows struct {
	rowConnector
	read bool
}

func (r *rowRows) Columns() []string {
	return make([]string, len(r.row))
}

func (*rowRows) Close() error {
	return nil
}

func (r *rowRows) Next(dest []driver.Value) error {
	if !r.read {
		r.read = true
		copy(dest, r.row)
		return nil
	}
	if *r.readErr != nil {
		return *r.readErr
	}
	return io.EOF
}

// PingDB returns a *sql.DB for tests that need a database only to connect,
// like monitor.Engine.Prepare, without a running MySQL instance. Pings
// succeed and queries fail right away, so a heartbeat reader that uses it
// retries without blocking.
func PingDB() *sql.DB {
	return sql.OpenDB(pingConnector{})
}

var errPingDB = errors.New("mock.PingDB: queries not supported")

type pingConnector struct{}

func (pingConnector) Connect(context.Context) (driver.Conn, error) {
	return pingConn{}, nil
}

func (pingConnector) Driver() driver.Driver {
	return contextDriver{}
}

type pingConn struct{}

var _ driver.Pinger = pingConn{}

func (pingConn) Ping(context.Context) error {
	return nil
}

func (pingConn) Prepare(string) (driver.Stmt, error) {
	return nil, errPingDB
}

func (pingConn) Close() error {
	return nil
}

func (pingConn) Begin() (driver.Tx, error) {
	return nil, errPingDB
}
