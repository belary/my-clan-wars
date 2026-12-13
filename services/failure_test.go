package services

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"github.com/go-sql-driver/mysql"
	"testing"
)

func TestFailureBudget(t *testing.T) {
	for _, err := range []error{driver.ErrBadConn, context.DeadlineExceeded, context.Canceled, mysql.ErrInvalidConn, &mysql.MySQLError{Number: 1213}, &mysql.MySQLError{Number: 1040}} {
		if !Transient(fmt.Errorf("wrapped: %w", err)) {
			t.Fatal(err)
		}
	}
	if Transient(&mysql.MySQLError{Number: 1644}) || Transient(ErrTime) {
		t.Fatal("business error ignored")
	}
}

func TestMySQLTransientHead(t *testing.T) {
	f := mistFixture(t)
	db := f.s.DB
	order, err := f.order(SiteCommand{2, "crop", 1}, "transient")
	if err != nil {
		t.Fatal(err)
	}
	wake := Wake{f.world, f.joined.CityID, scalar(t, db, "SELECT id FROM world_event WHERE city_id=?", f.joined.CityID)}
	f.clock.Store(order.FinishAt.Unix())
	exec(t, db, "UPDATE game_world SET status=2 WHERE id=?", f.world)
	if err = f.s.HandleWake(testContext, wake); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE game_world SET status=1 WHERE id=?", f.world)
	exec(t, db, "CREATE TRIGGER wait_timeout_test BEFORE UPDATE ON world_event FOR EACH ROW BEGIN IF NEW.status=1 THEN SIGNAL SQLSTATE 'HY000' SET MYSQL_ERRNO=1205,MESSAGE_TEXT='test lock wait'; END IF; END")
	for range 4 {
		if err = f.s.HandleWake(testContext, wake); !Transient(err) {
			t.Fatal(err)
		}
	}
	if scalar(t, db, "SELECT COUNT(*) FROM world_event WHERE id=? AND status=0 AND retry_count=0 AND retry_after IS NULL", wake.Event) != 1 || scalar(t, db, "SELECT COUNT(*) FROM resource_ledger WHERE source_type=2 AND source_id=?", wake.Event) != 0 {
		t.Fatal("failure consumed budget or committed partial data")
	}
	exec(t, db, "DROP TRIGGER wait_timeout_test")
	if err = f.s.HandleWake(testContext, wake); err != nil || f.city(t).Orders[0].Status != 1 {
		t.Fatal("recovery failed", err)
	}
}
