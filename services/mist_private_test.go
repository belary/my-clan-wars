package services

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func TestMySQLMarchPrivatePages(t *testing.T) {
	f, a, b, _, first, wake := marchBattleFixture(t)
	ctx := t.Context()
	c := addMarchAttacker(t, f, b.City, 4)
	sel := marchSelectionFor(t, f, b.City, 4)
	quote, err := f.s.MarchPreview(ctx, c, sel)
	hcPrivateOK(t, err)
	second, err := f.s.March(ctx, c, MarchCommand{MarchSelection: sel, Request: "simultaneous", Target: b.City, Version: quote.Version})
	hcPrivateOK(t, err)
	if !first.Preview.Arrival.Equal(second.Preview.Arrival) {
		t.Fatal("not simultaneous")
	}
	list := func(cursor string) PrivatePage[MarchView] {
		p, e := f.s.Marches(ctx, b, FeedQuery{Limit: 1, Cursor: cursor})
		hcPrivateOK(t, e)
		return p
	}
	key := make([]byte, 32)
	rand.Read(key)
	peer := &GameService{DB: f.s.DB, Now: f.s.Now}
	if peer.ConfigureFeedKey("short") == nil {
		t.Fatal("short key")
	}
	hcPrivateOK(t, f.s.ConfigureFeedKey(hex.EncodeToString(key)))
	hcPrivateOK(t, peer.ConfigureFeedKey(hex.EncodeToString(key)))
	p := list("")
	if p.Next == "" || len(p.Items) != 1 {
		t.Fatal(p)
	}
	wrongKey := &GameService{DB: f.s.DB, Now: f.s.Now}
	if _, e := wrongKey.Marches(ctx, b, FeedQuery{Limit: 1, Cursor: p.Next}); !errors.Is(e, ErrInvalid) {
		t.Fatal(e)
	}
	next, e := peer.Marches(ctx, b, FeedQuery{Limit: 1, Cursor: p.Next})
	hcPrivateOK(t, e)
	if next.Next != "" || len(next.Items) != 1 || next.Items[0].X == p.Items[0].X && next.Items[0].Y == p.Items[0].Y {
		t.Fatal(next)
	}
	for _, row := range []MarchView{p.Items[0], next.Items[0]} {
		raw, _ := json.Marshal(row)
		var keys map[string]any
		hcPrivateOK(t, json.Unmarshal(raw, &keys))
		if len(keys) != 4 || keys["kind"] != "incoming" || keys["x"] == nil || keys["y"] == nil || keys["due_at"] == nil {
			t.Fatal(string(raw))
		}
	}
	for _, q := range []FeedQuery{{Limit: 1, Cursor: p.Next + "!"}, {Limit: 51}, {Limit: 1, Cursor: "bogus"}} {
		if _, e := f.s.Marches(ctx, b, q); !errors.Is(e, ErrInvalid) {
			t.Fatal(q, e)
		}
	}
	if _, e := f.s.Marches(ctx, a, FeedQuery{Limit: 1, Cursor: p.Next}); !errors.Is(e, ErrInvalid) {
		t.Fatal(e)
	}
	if _, e := f.s.Reports(ctx, b, FeedQuery{Limit: 1, Cursor: p.Next}); !errors.Is(e, ErrInvalid) {
		t.Fatal(e)
	}
	for _, actor := range []MarchTarget{b, c, {World: a.World, City: a.City, Player: c.Player}, {World: a.World + 1, City: a.City, Player: a.Player}} {
		if _, e := f.s.Marches(ctx, actor, FeedQuery{ID: first.MarchID}); !errors.Is(e, ErrPrivateMissing) {
			t.Fatal(e)
		}
	}
	f.clock.Store(first.Preview.Arrival.Unix())
	if !list("").Items[0].Due.Equal(first.Preview.Arrival) {
		t.Fatal("premature projection")
	}
	hcPrivateOK(t, f.s.HandleWake(ctx, wake))
	hcPrivateOK(t, f.s.Tick(ctx))
	if _, e := f.s.Marches(ctx, b, FeedQuery{Limit: 1, Cursor: p.Next}); !errors.Is(e, ErrFeedChanged) {
		t.Fatal(e)
	}
	reports, e := f.s.Reports(ctx, b, FeedQuery{Limit: 1})
	hcPrivateOK(t, e)
	older, e := f.s.Reports(ctx, b, FeedQuery{Limit: 1, Cursor: reports.Next})
	hcPrivateOK(t, e)
	if reports.Next == "" || older.Next != "" || len(older.Items) != 1 || reports.Items[0].ID <= older.Items[0].ID || older.Items[0].MarchID != 0 {
		t.Fatal(reports, older)
	}
	if _, e := f.s.Reports(ctx, c, FeedQuery{ID: older.Items[0].ID}); !errors.Is(e, ErrPrivateMissing) {
		t.Fatal(e)
	}
	view, e := f.s.Reports(ctx, a, FeedQuery{ID: older.Items[0].ID})
	hcPrivateOK(t, e)
	if view.Items[0].MarchID != first.MarchID || view.Items[0].Attack != 4 || view.Items[0].Defense != 1 {
		t.Fatal(view)
	}
	back, e := f.s.Marches(ctx, a, FeedQuery{ID: first.MarchID})
	hcPrivateOK(t, e)
	if back.Items[0].Kind != "returning" || back.Items[0].Quantity != "3" {
		t.Fatal(back)
	}
	f.clock.Store(first.Preview.ExpectedReturn.Unix())
	hcPrivateOK(t, f.s.Tick(ctx))
	after, e := f.s.Reports(ctx, a, FeedQuery{ID: older.Items[0].ID})
	hcPrivateOK(t, e)
	if !reflect.DeepEqual(after.Items[0], view.Items[0]) {
		t.Fatal("report mutated")
	}
}
func hcPrivateOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
