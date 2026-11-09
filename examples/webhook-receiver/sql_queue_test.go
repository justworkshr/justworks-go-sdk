package receiver

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"testing"
)

// A scripted SQL driver exercises the adapter's transaction boundaries/failure
// handling without claiming a real PostgreSQL deployment or durability test.
type sqlFixture struct {
	duplicate, failJob, failCommit bool
	committed, rolledBack, queued  bool
	account                        any
}
type fixtureDriver struct{ state *sqlFixture }
type fixtureConn struct{ state *sqlFixture }
type fixtureTx struct{ state *sqlFixture }
type fixtureRows struct{ duplicate, done bool }

func (d fixtureDriver) Open(string) (driver.Conn, error)                            { return &fixtureConn{d.state}, nil }
func (c *fixtureConn) Prepare(string) (driver.Stmt, error)                          { return nil, driver.ErrSkip }
func (c *fixtureConn) Close() error                                                 { return nil }
func (c *fixtureConn) Begin() (driver.Tx, error)                                    { return &fixtureTx{c.state}, nil }
func (c *fixtureConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) { return c.Begin() }
func (c *fixtureConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	if !strings.HasPrefix(query, "INSERT INTO webhook_receipts") {
		return nil, errors.New("unexpected query")
	}
	return &fixtureRows{duplicate: c.state.duplicate}, nil
}
func (c *fixtureConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if !strings.HasPrefix(query, "INSERT INTO webhook_jobs") {
		return nil, errors.New("unexpected execution")
	}
	if c.state.failJob {
		return nil, errors.New("queue unavailable")
	}
	c.state.queued = true
	c.state.account = args[2].Value
	return driver.RowsAffected(1), nil
}
func (t *fixtureTx) Commit() error {
	if t.state.failCommit {
		return errors.New("commit uncertain")
	}
	t.state.committed = true
	return nil
}
func (t *fixtureTx) Rollback() error     { t.state.rolledBack = true; t.state.queued = false; return nil }
func (r *fixtureRows) Columns() []string { return []string{"event_id"} }
func (r *fixtureRows) Close() error      { return nil }
func (r *fixtureRows) Next(values []driver.Value) error {
	if r.duplicate || r.done {
		return io.EOF
	}
	r.done = true
	values[0] = "event"
	return nil
}

var sqlFixtureID atomic.Int64

func TestSQLQueueAtomicAcceptanceFailureAndDuplicate(t *testing.T) {
	for _, mode := range []string{"accept", "duplicate", "mapping-failure", "queue-failure", "commit-failure", "quarantine"} {
		t.Run(mode, func(t *testing.T) {
			state := &sqlFixture{duplicate: mode == "duplicate", failJob: mode == "queue-failure", failCommit: mode == "commit-failure"}
			name := fmt.Sprintf("webhook_fixture_%d", sqlFixtureID.Add(1))
			sql.Register(name, fixtureDriver{state})
			db, err := sql.Open(name, "")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			mapped := false
			fresh, err := (SQLQueue{DB: db}).Accept(context.Background(), "subscription", "event", []byte(`{}`), func(context.Context) (string, error) {
				mapped = true
				if mode == "duplicate" {
					t.Fatal("duplicate called account resolver")
				}
				if mode == "mapping-failure" {
					return "", errors.New("no authorized mapping")
				}
				if mode == "quarantine" {
					return "", nil
				}
				return "authorized-account", nil
			})
			switch mode {
			case "duplicate":
				if err != nil || fresh || mapped || state.queued || !state.committed {
					t.Fatal("duplicate not accepted without mapping")
				}
			case "mapping-failure", "queue-failure":
				if err == nil || fresh || state.committed || state.queued || !state.rolledBack {
					t.Fatal("partial durable acceptance")
				}
			case "commit-failure":
				if err == nil || fresh {
					t.Fatal("uncertain commit acknowledged")
				}
			default:
				if err != nil || !fresh || !mapped || !state.committed || !state.queued {
					t.Fatal("acceptance did not commit atomically", err)
				}
				if mode == "quarantine" && state.account != nil {
					t.Fatal("quarantine invented account")
				}
			}
		})
	}
}
