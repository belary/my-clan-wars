package services

import (
	"errors"
	"os"
	"testing"
)

func TestMySQLGoldAudit(t *testing.T) {
	f := mistFixture(t)
	ctx, w, s := t.Context(), f.world, f.s
	other, err := s.CreateMistWorld(ctx, "other-world", 42, os.DirFS("../docs/design"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.JoinMist(ctx, other, f.player, f.faction, "other"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SetGoldGrants(ctx, w, 0, true); err != nil {
		t.Fatal(err)
	}
	if got, err := s.AuditGold(ctx, w); err != nil || got.PendingCoins != 8 || got.Wallets != 0 || got.Mismatches != 0 {
		t.Fatal(got, err)
	}
	if _, err = s.BackfillGoldPage(ctx, w, 1, 50); err != nil {
		t.Fatal(err)
	}
	if got, err := s.AuditGold(ctx, w); err != nil || got.Mismatches != 0 || got.FirstMismatch != 0 || got.Wallets != 2 ||
		got.PendingCoins != 0 || got.Balance != 8 || got.Credits != 8 || got.Debits != 0 || len(got.Batches) != 1 ||
		got.Batches[0] != (GoldBatchAudit{Batch: trialGrantBatch, Members: 2, Coins: 8}) {
		t.Fatal(got, err)
	}
	if got, err := s.Gold(ctx, other, f.player); err != nil || got.Balance != 0 {
		t.Fatal(got, err)
	}
	if got, err := s.AuditGold(ctx, other); err != nil || got.Wallets != 0 || got.Credits != 0 || got.Grant || got.Eligible != 1 {
		t.Fatal(got, err)
	}
	legacy := scalar(t, s.DB, "SELECT id FROM game_world WHERE name='test-world'")
	if _, err = s.Gold(ctx, legacy, f.player); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if _, err = s.AuditGold(ctx, legacy); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	// A world-level balance check alone would incorrectly pass here.
	exec(t, s.DB, "UPDATE gold_wallet SET balance=IF(world_player_id=?,3,5) WHERE world_id=?", f.joined.WorldPlayerID, w)
	if got, err := s.AuditGold(ctx, w); err != nil || got.Mismatches != 2 || got.Balance != 8 || got.FirstMismatch != f.joined.WorldPlayerID {
		t.Fatal(got, err)
	}
	if scalar(t, s.DB, "SELECT balance FROM gold_wallet WHERE world_id=? AND world_player_id=?", w, f.joined.WorldPlayerID) != 3 {
		t.Fatal("audit modified wallet")
	}
	exec(t, s.DB, "UPDATE gold_wallet SET balance=4 WHERE world_id=?", w)
	exec(t, s.DB, "UPDATE gold_ledger SET balance_before=1,balance_after=5 WHERE world_id=? AND world_player_id=?", w, f.joined.WorldPlayerID)
	if got, err := s.AuditGold(ctx, w); err != nil || got.Mismatches != 1 {
		t.Fatal(got, err)
	}
	// With a lost receipt, do not top up an existing wallet.
	exec(t, s.DB, "DELETE FROM gold_ledger WHERE world_id=? AND world_player_id=?", w, f.joined.WorldPlayerID)
	if _, err := s.BackfillGoldPage(ctx, w, 1, 50); !errors.Is(err, errGoldIntegrity) {
		t.Fatal("unexpected replacement credit", err)
	}
	if got, err := s.AuditGold(ctx, w); err != nil || got.Mismatches != 1 || got.PendingCoins != 4 {
		t.Fatal(got, err)
	}
	exec(t, s.DB, "DELETE FROM gold_wallet WHERE world_id=? AND world_player_id<>?", w, f.joined.WorldPlayerID)
	if got, err := s.AuditGold(ctx, w); err != nil || got.Mismatches != 2 {
		t.Fatal(got, err)
	}
}
