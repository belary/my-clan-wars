package services

import (
	"errors"
	"reflect"
	"testing"
)

func TestMySQLTrainingRollbackAndReplay(t *testing.T) {
	f, target := readyTraining(t)
	db, ctx := f.s.DB, t.Context()
	f.clock.Add(1) // Exercise both production and debit ledger inserts.
	before := f.city(t)
	ledgerBefore := scalar(t, db, "SELECT COUNT(*) FROM resource_ledger WHERE city_id=?", target.City)
	command := trainingCommand(t, f, target, "recover-training", 3)
	for _, tc := range []struct{ name, trigger string }{
		{"request", "BEFORE INSERT ON command_request"},
		{"order", "BEFORE INSERT ON game_order"},
		{"event", "BEFORE INSERT ON world_event"},
		{"production", "BEFORE INSERT ON resource_ledger FOR EACH ROW BEGIN IF NEW.line_no=1 THEN SIGNAL SQLSTATE 'HY000' SET MYSQL_ERRNO=1205,MESSAGE_TEXT='training injected'; END IF; END"},
		{"debit", "BEFORE INSERT ON resource_ledger FOR EACH ROW BEGIN IF NEW.line_no=2 THEN SIGNAL SQLSTATE 'HY000' SET MYSQL_ERRNO=1205,MESSAGE_TEXT='training injected'; END IF; END"},
		{"city", "BEFORE UPDATE ON city_mist_stock"},
		{"receipt", "BEFORE UPDATE ON command_request"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			statement := tc.trigger
			if tc.name != "production" && tc.name != "debit" {
				statement += " FOR EACH ROW SIGNAL SQLSTATE 'HY000' SET MYSQL_ERRNO=1205,MESSAGE_TEXT='training injected'"
			}
			exec(t, db, "CREATE TRIGGER training_rollback "+statement)
			_, err := f.s.Train(ctx, target, command)
			exec(t, db, "DROP TRIGGER training_rollback")
			if !Transient(err) {
				t.Fatalf("wanted temporary failure, got %v", err)
			}
			if q := f.city(t); !reflect.DeepEqual(q, before) ||
				scalar(t, db, "SELECT COUNT(*) FROM command_request WHERE command_type=3") != 0 ||
				scalar(t, db, "SELECT COUNT(*) FROM game_order WHERE queue_type=2") != 0 ||
				scalar(t, db, "SELECT COUNT(*) FROM world_event WHERE event_type=2") != 0 ||
				scalar(t, db, "SELECT COUNT(*) FROM resource_ledger WHERE city_id=?", target.City) != ledgerBefore {
				t.Fatal("partial training transaction")
			}
		})
	}
	bad := command
	bad.Request = "training-build-main-2"
	if _, err := f.s.Train(ctx, target, bad); !errors.Is(err, ErrConflict) {
		t.Fatal("reuse of a build request", err)
	}
	paid := command
	// The stored unique key is shared with type 2. Seed an earlier receipt
	// key in this fixture to exercise type discrimination before JSON decode.
	exec(t, db, `INSERT INTO command_request(world_id,world_player_id,request_id,command_type,payload_hash,effective_at,result)
 SELECT world_id,world_player_id,'existing-payment',2,payload_hash,effective_at,result FROM command_request WHERE request_id='training-build-main-2'`)
	paid.Request = "existing-payment"
	if _, err := f.s.Train(ctx, target, paid); !errors.Is(err, ErrConflict) {
		t.Fatal("reuse of a gold request", err)
	}
	if _, err := f.s.TrainingResult(ctx, target, command.Request); !errors.Is(err, ErrTrainingReceiptMissing) {
		t.Fatal("temporary errors must not create a receipt", err)
	}
	out, err := f.s.Train(ctx, target, command)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE game_world SET training_enabled=0 WHERE id=?", target.World)
	replayed, err := f.s.Train(ctx, target, command)
	if err != nil || replayed != out {
		t.Fatal("replay after intake shutdown", replayed, err)
	}
	result, err := f.s.TrainingResult(ctx, target, command.Request)
	if err != nil || result != out {
		t.Fatal("receipt after intake shutdown", result, err)
	}
	// Simulate the durable completed order shape for receipt lookup. The
	// training completion worker and economy transitions are covered in C.
	exec(t, db, "UPDATE game_order SET status=1,completed_at=finish_at WHERE id=?", out.Order.ID)
	replayed, err = f.s.Train(ctx, target, command)
	if err != nil || replayed != out {
		t.Fatal("historical receipt changed after completion", replayed, err)
	}
	other := target
	other.Player++
	if _, err := f.s.TrainingResult(ctx, other, command.Request); !errors.Is(err, ErrForbidden) {
		t.Fatal("other player received a receipt", err)
	}
	changed := command
	changed.Quantity--
	if _, err := f.s.Train(ctx, target, changed); !errors.Is(err, ErrConflict) {
		t.Fatal("same request with changed payload", err)
	}
}
