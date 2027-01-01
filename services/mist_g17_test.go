package services

import (
	"errors"
	"testing"

	"my-clan-wars/models"
)

func g17Place(t *testing.T, f *fixture, city TrainingTarget, x, y int) {
	t.Helper()
	exec(t, f.s.DB, "UPDATE map_tile SET can_found_city=1 WHERE world_id=? AND x=? AND y=?", f.world, x, y)
	exec(t, f.s.DB, "UPDATE city SET tile_id=(SELECT id FROM map_tile WHERE world_id=? AND x=? AND y=?) WHERE id=?", f.world, x, y, city.City)
}

func g17Selection(target int64, inf, cav int64) TroopTransferSelection {
	p := TroopTransferSelection{Target: target}
	if inf > 0 {
		p.Troops = append(p.Troops, MarchTroopSelection{"obs_shield", inf})
	}
	if cav > 0 {
		p.Troops = append(p.Troops, MarchTroopSelection{"obs_light_cav", cav})
	}
	return p
}

func TestMySQLG17Preview(t *testing.T) {
	f := newSiegeFixture(t)
	db := f.s.DB
	g17Place(t, f.fixture, f.owner, 30, 30)
	g17Place(t, f.fixture, f.branch, 33, 30)
	exec(t, db, "UPDATE city_building SET level=3 WHERE city_id IN (?,?) AND slot_no=2", f.owner.City, f.branch.City)
	g16Roster(t, f.fixture, f.owner, 6, 5)
	g16Roster(t, f.fixture, f.branch, 2, 0)
	ctx := t.Context()
	revision := scalar(t, db, "SELECT SUM(read_rev) FROM city_mist_stock")
	events := scalar(t, db, "SELECT COUNT(*) FROM world_event")
	commands := scalar(t, db, "SELECT COUNT(*) FROM command_request")
	q, err := f.s.PreviewTroopTransfer(ctx, f.owner, g17Selection(f.branch.City, 0, 1))
	if err != nil || q.Seconds != 1080 || q.Upkeep != 2*models.Unit {
		t.Fatalf("%+v %v", q, err)
	}
	p := g17Selection(f.branch.City, 2, 1)
	q, err = f.s.PreviewTroopTransfer(ctx, f.owner, p)
	if err != nil || q.Seconds != 1800 || q.Upkeep != 4*models.Unit || q.Available < q.Upkeep || len(q.Troops) != 2 {
		t.Fatalf("%+v %v", q, err)
	}
	p.Troops[0], p.Troops[1] = p.Troops[1], p.Troops[0]
	swapped, err := f.s.PreviewTroopTransfer(ctx, f.owner, p)
	if err != nil || swapped.Version != q.Version {
		t.Fatal(swapped, err)
	}
	if _, err = f.s.PreviewTroopTransfer(ctx, f.first, p); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if _, err = f.s.PreviewTroopTransfer(ctx, f.owner, g17Selection(f.branch.City, 7, 0)); !errors.Is(err, ErrMarchTroops) {
		t.Fatal(err)
	}
	if revision != scalar(t, db, "SELECT SUM(read_rev) FROM city_mist_stock") ||
		events != scalar(t, db, "SELECT COUNT(*) FROM world_event") ||
		commands != scalar(t, db, "SELECT COUNT(*) FROM command_request") {
		t.Fatal("preview mutated state")
	}
	exec(t, db, "UPDATE city_mist_stock SET crop_rate=? WHERE city_id=?", 5*models.Unit, f.branch.City)
	if _, err = f.s.PreviewTroopTransfer(ctx, f.owner, p); err != nil {
		t.Fatal("exact crop capacity", err)
	}
	exec(t, db, "UPDATE city_mist_stock SET crop_rate=? WHERE city_id=?", 5*models.Unit-1, f.branch.City)
	if _, err = f.s.PreviewTroopTransfer(ctx, f.owner, p); !errors.Is(err, ErrCrop) {
		t.Fatal("crop limit", err)
	}
}
