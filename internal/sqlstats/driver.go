package sqlstats

import (
	"context"
	"database/sql/driver"
	"fmt"
	"strings"
	"time"
)

// These are the optional interfaces implemented by the pinned MySQL driver.
// Preserve cancellation, transaction isolation, pool validation and Ping.
type mysqlConn interface {
	driver.Conn
	driver.ConnBeginTx
	driver.ConnPrepareContext
	driver.QueryerContext
	driver.ExecerContext
	driver.NamedValueChecker
	driver.Pinger
	driver.SessionResetter
	driver.Validator
}
type mysqlStmt interface {
	driver.Stmt
	driver.StmtQueryContext
	driver.StmtExecContext
	driver.NamedValueChecker
}
type Connector struct{ driver.Connector }
type connection struct{ mysqlConn }
type statement struct {
	mysqlStmt
	op string
}

func (c Connector) Connect(ctx context.Context) (driver.Conn, error) {
	raw, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	v, ok := raw.(mysqlConn)
	if !ok {
		raw.Close()
		return nil, fmt.Errorf("unsupported MySQL connection for SQL statistics")
	}
	return connection{v}, nil
}

func operation(q string) string {
	q = strings.TrimSpace(q)
	if i := strings.IndexAny(q, " \t\r\n"); i >= 0 {
		q = q[:i]
	}
	switch op := strings.ToUpper(q); op {
	case "SELECT", "INSERT", "UPDATE", "DELETE":
		return op
	}
	return "OTHER"
}

// database/sql retries ErrSkip via PrepareContext. Count only the actual
// execution. Timings end at the driver return, before scanning result rows.
func (c connection) QueryContext(ctx context.Context, q string, a []driver.NamedValue) (driver.Rows, error) {
	start := time.Now()
	rows, err := c.mysqlConn.QueryContext(ctx, q, a)
	if err != driver.ErrSkip {
		record(ctx, operation(q), start, err)
	}
	return rows, err
}
func (c connection) ExecContext(ctx context.Context, q string, a []driver.NamedValue) (driver.Result, error) {
	start := time.Now()
	res, err := c.mysqlConn.ExecContext(ctx, q, a)
	if err != driver.ErrSkip {
		record(ctx, operation(q), start, err)
	}
	return res, err
}
func (c connection) PrepareContext(ctx context.Context, q string) (driver.Stmt, error) {
	start := time.Now()
	raw, err := c.mysqlConn.PrepareContext(ctx, q)
	if err != nil {
		record(ctx, operation(q), start, err)
		return nil, err
	}
	v, ok := raw.(mysqlStmt)
	if !ok {
		raw.Close()
		return nil, fmt.Errorf("unsupported MySQL statement for SQL statistics")
	}
	return statement{v, operation(q)}, nil
}
func (s statement) QueryContext(ctx context.Context, a []driver.NamedValue) (driver.Rows, error) {
	start := time.Now()
	rows, err := s.mysqlStmt.QueryContext(ctx, a)
	record(ctx, s.op, start, err)
	return rows, err
}
func (s statement) ExecContext(ctx context.Context, a []driver.NamedValue) (driver.Result, error) {
	start := time.Now()
	res, err := s.mysqlStmt.ExecContext(ctx, a)
	record(ctx, s.op, start, err)
	return res, err
}
