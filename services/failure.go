package services

import (
	"context"
	"database/sql/driver"
	"errors"
	"io"
	"net"

	"github.com/go-sql-driver/mysql"
)

// Transient failures belong to the infrastructure retry loop. Do not use
// the event's three business attempts to diagnose a broken DB connection.
func Transient(err error) bool {
	var network net.Error
	if errors.Is(err, ErrActorBusy) || errors.Is(err, ErrCacheGuard) || errors.Is(err, ErrClock) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, driver.ErrBadConn) || errors.Is(err, mysql.ErrInvalidConn) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.As(err, &network) {
		return true
	}
	var db *mysql.MySQLError
	if errors.As(err, &db) {
		switch db.Number {
		case 1040, 1042, 1047, 1053, 1158, 1159, 1160, 1161, 1203, 1205, 1213, 1290, 2002, 2003, 2006, 2013, 3024, 3572:
			return true
		}
		return string(db.SQLState[:2]) == "08" || string(db.SQLState[:2]) == "40"
	}
	return false
}
