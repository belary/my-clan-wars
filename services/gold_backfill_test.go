package services

import (
	"errors"
	"reflect"
	"testing"
)

func TestMySQLGoldBackfill(t *testing.T) {
	f := mistFixture(t)
	s, w, ctx := f.s, f.world, t.Context()
	order, err := f.order(SiteCommand{Slot: 2, Code: "crop", TargetLevel: 1}, "unchanged")
	if err != nil {
		t.Fatal(err)
	}
	before := f.city(t)
	preview := func(eligible, issued int64) GoldPreview {
		t.Helper()
		got, err := s.PreviewGold(ctx, w)
		if err != nil || got.Eligible != eligible || got.Granted != issued || got.PendingCoins != 4*(eligible-issued) {
			t.Fatal(got, err)
		}
		return got
	}
	preview(2, 0)
	if scalar(t, s.DB, "SELECT COUNT(*) FROM gold_backfill") != 0 {
		t.Fatal("preview wrote progress")
	}
	if _, err = s.BackfillGoldPage(ctx, w, 1, 1); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err = s.SetGoldGrants(ctx, w, 0, true); err != nil {
		t.Fatal(err)
	}
	if _, err = s.BackfillGoldPage(ctx, w, 2, 1); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	exec(t, s.DB, `CREATE TRIGGER fail_page BEFORE UPDATE ON gold_backfill FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='page failed'`)
	if _, err = s.BackfillGoldPage(ctx, w, 1, 1); err == nil {
		t.Fatal("page failure")
	}
	exec(t, s.DB, "DROP TRIGGER fail_page")
	if p := preview(2, 0); p.Cursor != 0 || scalar(t, s.DB, "SELECT COUNT(*) FROM gold_wallet") != 0 {
		t.Fatal(p)
	}
	first, err := s.BackfillGoldPage(ctx, w, 1, 1)
	if err != nil || first.Done || first.Granted != 1 || first.Cursor != f.joined.WorldPlayerID {
		t.Fatal(first, err)
	}
	if p := preview(2, 1); p.Cursor != first.Cursor {
		t.Fatal(p)
	}
	player, err := s.CreateDevPlayer(ctx, "racing")
	if err != nil {
		t.Fatal(err)
	}
	// Resume on an independent service while another backfill and a new join race.
	svc := &GameService{DB: s.DB, Now: s.Now, MaxCatchup: 64}
	results := make(chan error, 3)
	for _, node := range []*GameService{s, svc} {
		go func() {
			for {
				page, err := node.BackfillGoldPage(ctx, w, 1, 1)
				if err != nil || page.Done {
					results <- err
					return
				}
			}
		}()
	}
	go func() { _, err := s.JoinMist(ctx, w, player, f.faction, "newcomer"); results <- err }()
	for range 3 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if p := preview(3, 3); p.Cursor != 0 {
		t.Fatal(p)
	}
	if scalar(t, s.DB, "SELECT COUNT(*) FROM gold_ledger WHERE reason=2 AND world_id=?", w) != 2 ||
		scalar(t, s.DB, "SELECT COUNT(*) FROM gold_ledger WHERE reason=1 AND world_id=?", w) != 1 ||
		scalar(t, s.DB, "SELECT COUNT(*) FROM gold_wallet WHERE balance=4 AND world_id=?", w) != 3 {
		t.Fatal("wrong distribution")
	}
	if got := f.city(t); !reflect.DeepEqual(before, got) {
		t.Fatal("city or pending order changed")
	}
	if again, err := f.order(SiteCommand{Slot: 2, Code: "crop", TargetLevel: 1}, "unchanged"); err != nil || again != order {
		t.Fatal(again, err)
	}
	// Eligibility must still come from the receipt after the balance reaches zero.
	exec(t, s.DB, "UPDATE gold_wallet SET balance=0 WHERE world_id=? AND world_player_id=?", w, f.joined.WorldPlayerID)
	if _, err = s.SetGoldGrants(ctx, w, 1, false); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SetGoldGrants(ctx, w, 2, true); err != nil {
		t.Fatal(err)
	}
	if page, err := s.BackfillGoldPage(ctx, w, 3, 50); err != nil || page.Granted != 0 || !page.Done {
		t.Fatal(page, err)
	}
	if got, err := s.Gold(ctx, w, f.player); err != nil || got.Balance != 0 {
		t.Fatal(got, err)
	}
}
