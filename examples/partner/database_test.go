package partner

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	justworks "github.com/justworkshr/justworks-go-sdk"
	"io"
	"sync/atomic"
	"testing"
	"time"
)

type connectionDriver struct {
	records map[string][]byte
	pending bool
}
type connectionConn struct{ driver *connectionDriver }
type connectionTx struct{}
type connectionRows struct {
	raw           []byte
	pending, done bool
}

func (d *connectionDriver) Open(string) (driver.Conn, error)  { return &connectionConn{d}, nil }
func (c *connectionConn) Prepare(string) (driver.Stmt, error) { return nil, driver.ErrSkip }
func (c *connectionConn) Close() error                        { return nil }
func (c *connectionConn) Begin() (driver.Tx, error)           { return connectionTx{}, nil }
func (c *connectionConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	return c.Begin()
}
func (c *connectionConn) QueryContext(_ context.Context, _ string, args []driver.NamedValue) (driver.Rows, error) {
	raw, ok := c.driver.records[args[0].Value.(string)]
	if !ok {
		return nil, errors.New("account absent")
	}
	return &connectionRows{raw: raw, pending: c.driver.pending}, nil
}
func (connectionTx) Commit() error          { return nil }
func (connectionTx) Rollback() error        { return nil }
func (r *connectionRows) Columns() []string { return []string{"token_record", "pending", "revision"} }
func (r *connectionRows) Close() error      { return nil }
func (r *connectionRows) Next(values []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done = true
	values[0] = r.raw
	values[1] = r.pending
	values[2] = int64(0)
	return nil
}

var connectionFixtureID atomic.Int64

func TestDatabaseOwnedAccountsStayIsolatedAndPendingFailsClosed(t *testing.T) {
	records := map[string][]byte{}
	for _, account := range []string{"account-a", "account-b"} {
		raw, err := json.Marshal(justworks.Token{AccessToken: "synthetic-" + account, RefreshToken: "synthetic-refresh-" + account, ExpiresAt: time.Now().Add(time.Hour), Response: map[string]json.RawMessage{"future_null": json.RawMessage("null")}})
		if err != nil {
			t.Fatal(err)
		}
		records[account] = raw
	}
	fixture := &connectionDriver{records: records}
	name := fmt.Sprintf("partner_connections_%d", connectionFixtureID.Add(1))
	sql.Register(name, fixture)
	db, err := sql.Open(name, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	connections := Connections{DB: db}
	a, b, err := connections.TwoAccountClients("account-a", "account-b")
	if err != nil || a == b {
		t.Fatal("independent clients unavailable", err)
	}
	defer a.CloseIdleConnections()
	defer b.CloseIdleConnections()
	for _, account := range []string{"account-a", "account-b"} {
		token, err := connections.Provider(account).Token(context.Background())
		if err != nil || token != "synthetic-"+account {
			t.Fatal("cross-account token selection", err)
		}
	}
	fixture.pending = true
	if _, err = connections.Provider("account-a").Token(context.Background()); err == nil {
		t.Fatal("pending rotation reused old token")
	}
	if _, _, err = connections.TwoAccountClients("account-a", "account-a"); err == nil {
		t.Fatal("duplicate connection example accepted")
	}
}
