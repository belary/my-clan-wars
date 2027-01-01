package services

import (
	"errors"
	"testing"
)

func TestMySQLG18Overview(t *testing.T) {
	f := g17Fixture(t)
	db, ctx := f.s.DB, t.Context()
	f.clock.Add(7200)
	g17Place(t, f.fixture, f.first, 36, 30)
	g17Place(t, f.fixture, f.second, 34, 30)
	siege, err := f.s.March(ctx, MarchTarget(f.first), siegeCommand(t, f, f.first, 4, "g18-overview-siege"))
	if err != nil {
		t.Fatal(err)
	}
	ordinary, _ := hcSend(t, f.fixture, MarchTarget(f.second), f.branch.City, 1, "g18-overview-first")
	hcSend(t, f.fixture, MarchTarget(f.first), f.owner.City, 1, "g18-overview-home")
	revision := scalar(t, db, "SELECT SUM(read_rev) FROM city_mist_stock")
	page, err := f.s.DefenseOverview(ctx, MarchTarget(f.owner))
	if err != nil || len(page.Items) != 2 {
		t.Fatal(page, err)
	}
	branch := page.Items[0]
	if branch.City != f.branch.City || branch.Count != 2 || branch.First.Siege || !branch.First.Due.Equal(ordinary.Preview.Arrival) ||
		branch.Siege == nil || !branch.Siege.Due.Equal(siege.Preview.Arrival) || page.Items[1].City != f.owner.City {
		t.Fatalf("bad overview %+v", page.Items)
	}
	q, err := f.s.PreviewTroopTransfer(ctx, f.owner, g17Selection(f.branch.City, 0, 1))
	if err != nil || q.Incoming == nil || q.Siege == nil || !q.Incoming.Equal(ordinary.Preview.Arrival) || !q.Siege.Equal(siege.Preview.Arrival) {
		t.Fatal(q, err)
	}
	if _, err = f.s.DefenseOverview(ctx, MarchTarget{World: f.world, Player: f.first.Player, City: f.branch.City}); !errors.Is(err, ErrPrivateMissing) {
		t.Fatal(err)
	}
	if n := scalar(t, db, "SELECT SUM(read_rev) FROM city_mist_stock"); n != revision {
		t.Fatal("overview changed revision", revision, n)
	}
	exec(t, db, "UPDATE city SET occupation_report_id=1 WHERE id=?", f.branch.City)
	page, err = f.s.DefenseOverview(ctx, MarchTarget(f.owner))
	if err != nil || len(page.Items) != 1 || page.Items[0].City != f.owner.City {
		t.Fatal("old occupation waves", page, err)
	}
}
