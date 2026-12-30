package services

import (
	"errors"
	"testing"
)

func TestMySQLBattleNotifications(t *testing.T) {
	f, a, b, _, first, wake := marchBattleFixture(t)
	ctx := t.Context()
	other := addMarchAttacker(t, f, b.City, 4)
	f.clock.Store(first.Preview.Arrival.Unix())
	hcPrivateOK(t, f.s.HandleWake(ctx, wake))
	hcPrivateOK(t, f.s.HandleWake(ctx, wake))
	if got := scalar(t, f.s.DB, "SELECT COUNT(*) FROM battle_notification"); got != 2 {
		t.Fatal("notifications after replay", got)
	}
	// A new session reads the durable reminders without relying on Actor state.
	peer := &GameService{DB: f.s.DB, Now: f.s.Now}
	summary := func(target MarchTarget) BattleSummary {
		t.Helper()
		v, err := peer.BattleNotifications(ctx, target)
		hcPrivateOK(t, err)
		return v
	}
	attack, defense := summary(a), summary(b)
	if attack.Unread != 1 || defense.Unread != 1 || attack.ReportID == 0 || attack.ReportID != defense.ReportID || attack.Role != "attacker" || defense.Role != "defender" || attack.Winner != 1 || defense.Winner != 1 {
		t.Fatal(attack, defense)
	}
	stranger := a
	stranger.Player = other.Player
	if _, err := peer.BattleNotifications(ctx, stranger); !errors.Is(err, ErrPrivateMissing) {
		t.Fatal("foreign city", err)
	}
	ids := []int64{attack.ReportID}
	if err := peer.ReadBattleNotifications(ctx, stranger, ids); !errors.Is(err, ErrPrivateMissing) {
		t.Fatal("foreign read", err)
	}
	hcPrivateOK(t, peer.ReadBattleNotifications(ctx, other, ids))
	if summary(other) != (BattleSummary{}) || summary(a) != attack {
		t.Fatal("third party affected battle")
	}
	hcPrivateOK(t, peer.ReadBattleNotifications(ctx, a, ids))
	hcPrivateOK(t, peer.ReadBattleNotifications(ctx, a, ids))
	if summary(a) != (BattleSummary{}) || summary(b) != defense {
		t.Fatal("read state not private")
	}
	page, err := peer.Reports(ctx, a, FeedQuery{ID: attack.ReportID})
	hcPrivateOK(t, err)
	if len(page.Items) != 1 || page.Items[0].MarchID != first.MarchID {
		t.Fatal("original report missing")
	}
}
