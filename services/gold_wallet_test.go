package services

import (
	"errors"
	"math"
	"testing"

	"github.com/go-sql-driver/mysql"
)

func TestGoldArithmetic(t *testing.T) {
	for _, x := range [][2]int64{{-1, 4}, {0, 0}, {0, -2}, {1, -2}, {math.MaxInt64, 1}, {math.MaxInt64, math.MinInt64}} {
		if _, err := goldAfter(x[0], x[1]); !errors.Is(err, errGoldIntegrity) {
			t.Fatal(x, err)
		}
	}
	if got, err := goldAfter(2, -2); err != nil || got != 0 {
		t.Fatal(got, err)
	}
	if got, err := goldAfter(math.MaxInt64-4, 4); err != nil || got != math.MaxInt64 {
		t.Fatal(got, err)
	}
}

func TestMySQLGoldFounding(t *testing.T) {
	f := mistFixture(t)
	s, db, ctx := f.s, f.s.DB, t.Context()
	if _, err := s.changeGoldPolicy(ctx, f.world, 0, true, false); err != nil {
		t.Fatal(err)
	}
	player, err := s.CreateDevPlayer(ctx, "new-gold")
	if err != nil {
		t.Fatal(err)
	}
	join := func() error { _, err := s.JoinMist(ctx, f.world, player, f.faction, "founder"); return err }
	exec(t, db, `CREATE TRIGGER fail_grant BEFORE INSERT ON gold_ledger FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='grant failed'`)
	if err = join(); err == nil {
		t.Fatal("failed grant committed")
	}
	exec(t, db, "DROP TRIGGER fail_grant")
	if scalar(t, db, `SELECT COUNT(*) FROM world_player WHERE player_id=?`, player) != 0 ||
		scalar(t, db, `SELECT COUNT(*) FROM city WHERE name='founder'`) != 0 ||
		scalar(t, db, `SELECT (SELECT COUNT(*) FROM gold_wallet)+(SELECT COUNT(*) FROM gold_ledger)`) != 0 {
		t.Fatal("partial join")
	}
	if _, err = s.Gold(ctx, f.world, player); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	for range 2 {
		if err = join(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.Join(ctx, f.world, player, f.faction, "other"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.changeGoldPolicy(ctx, f.world, 1, false, false); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Gold(ctx, f.world, player); err != nil || got.Balance != 4 {
		t.Fatal(got, err)
	}
	if got, err := s.Gold(ctx, f.world, f.player); err != nil || got.Balance != 0 {
		t.Fatal(got, err)
	}
	if scalar(t, db, "SELECT COUNT(*) FROM gold_ledger WHERE reason=1 AND grant_batch=? AND effective_at=?", trialGrantBatch, s.now()) != 1 {
		t.Fatal("founding ledger")
	}
}

func TestMySQLGoldWallet(t *testing.T) {
	f := mistFixture(t)
	ctx := t.Context()
	p, err := f.s.changeGoldPolicy(ctx, f.world, 0, true, false)
	if err != nil {
		t.Fatal(err)
	}
	db := f.s.DB
	resources := scalar(t, db, "SELECT COUNT(*) FROM resource_ledger")
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	policy, err := readGoldPolicy(ctx, tx, f.world)
	if err != nil || policy != p {
		t.Fatal(policy, err)
	}
	for i := range 2 {
		added, err := grantWelcome(ctx, tx, f.world, f.joined.WorldPlayerID, f.joined.CityID, p, goldBackfill, f.s.now())
		if err != nil || added != (i == 0) {
			t.Fatal(added, err)
		}
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if scalar(t, db, "SELECT balance FROM gold_wallet") != 4 || scalar(t, db, "SELECT COUNT(*) FROM gold_ledger WHERE delta=4 AND balance_before=0 AND balance_after=4 AND policy_revision=1 AND reason=2") != 1 || scalar(t, db, "SELECT COUNT(*) FROM resource_ledger") != resources {
		t.Fatal("wrong wallet or ledger")
	}
	if _, err = db.Exec("UPDATE gold_wallet SET balance=-1"); err == nil {
		t.Fatal("negative balance")
	}
	// Synthetic charge rows exercise future uniqueness constraints only.
	charge := func(order int64, key string) error {
		_, err := db.Exec(`INSERT INTO gold_ledger(world_id,world_player_id,policy_revision,reason,city_id,order_id,request_id,delta,balance_before,balance_after,effective_at)
            VALUES(?,?,1,3,?,?,?,-2,4,2,?)`, f.world, f.joined.WorldPlayerID, f.joined.CityID, order, key, f.s.now())
		return err
	}
	if err = charge(10, "first"); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{charge(10, "different"), charge(11, "first")} {
		var duplicate *mysql.MySQLError
		if !errors.As(err, &duplicate) || duplicate.Number != 1062 {
			t.Fatal("missing charge uniqueness", err)
		}
	}
}
