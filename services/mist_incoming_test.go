package services

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestMySQLIncomingAlert(t *testing.T) {
	f, a, b, _, first, wake := marchBattleFixture(t)
	ctx := t.Context()
	alerts := func(target MarchTarget) []IncomingAlert {
		t.Helper()
		page, err := f.s.IncomingMarches(ctx, target)
		hcPrivateOK(t, err)
		return page.Items
	}
	one := alerts(b)
	if len(one) != 1 || one[0].Count != 1 || !one[0].Due.Equal(first.Preview.Arrival) || len(alerts(a)) != 0 {
		t.Fatal("unexpected alert", one)
	}
	moves, err := f.s.Marches(ctx, b, FeedQuery{Limit: 1})
	hcPrivateOK(t, err)
	if len(moves.Items) != 1 || moves.Items[0].X != one[0].X || moves.Items[0].Y != one[0].Y {
		t.Fatal("source differs from private march", one)
	}
	raw, err := json.Marshal(one[0])
	hcPrivateOK(t, err)
	var fields map[string]any
	hcPrivateOK(t, json.Unmarshal(raw, &fields))
	if len(fields) != 4 || fields["count"] != "1" || fields["x"] == nil || fields["y"] == nil || fields["due_at"] == nil {
		t.Fatal(string(raw))
	}
	other := addMarchAttacker(t, f, b.City, 4)
	foreign := b
	foreign.Player = other.Player
	if _, err = f.s.IncomingMarches(ctx, foreign); !errors.Is(err, ErrPrivateMissing) {
		t.Fatal("other player saw alert", err)
	}
	f.clock.Add(10)
	sel := marchSelectionFor(t, f, b.City, 4)
	quote, err := f.s.MarchPreview(ctx, other, sel)
	hcPrivateOK(t, err)
	second, err := f.s.March(ctx, other, MarchCommand{MarchSelection: sel, Request: "second-wave", Target: b.City, Version: quote.Version})
	hcPrivateOK(t, err)
	if got := alerts(b); len(got) != 1 || got[0].Count != 2 || !got[0].Due.Equal(one[0].Due) {
		t.Fatal("nearest of two", got)
	}
	f.clock.Store(first.Preview.Arrival.Unix())
	hcPrivateOK(t, f.s.HandleWake(ctx, wake))
	if got := alerts(b); len(got) != 1 || got[0].Count != 1 || !got[0].Due.Equal(second.Preview.Arrival) {
		t.Fatal("next arrival", got)
	}
	f.clock.Store(second.Preview.Arrival.Unix())
	hcPrivateOK(t, f.s.Tick(ctx))
	summary, err := f.s.BattleNotifications(ctx, b)
	hcPrivateOK(t, err)
	if len(alerts(b)) != 0 || summary.Unread != 2 {
		t.Fatal("alert did not give way to reports", summary)
	}
}
