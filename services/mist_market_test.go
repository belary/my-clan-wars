package services

import (
	"errors"
	"testing"
)

func buildTestMarket(t *testing.T, f *fixture, city int64, level int) {
	t.Helper()
	exec(t, f.s.DB, `INSERT INTO city_building(city_id,building_type_id,slot_no,level)
 SELECT ?,b.id,19,? FROM cfg_building b JOIN game_world w ON w.ruleset_id=b.ruleset_id
 WHERE w.id=? AND b.code='market'`, city, level, f.world)
	rebuildAidCity(t, f, city)
}

func TestMySQLMarketPreview(t *testing.T) {
	f := mistFixture(t)
	a, b := governanceTarget(f), addMarchCity(t, f, "market-recipient")
	ctx := t.Context()
	team := createAlliance(t, f, a, b, "goods")
	if _, err := f.s.ChangeAlliance(ctx, b, acceptAllianceCmd(team, a)); err != nil {
		t.Fatal(err)
	}
	req := MarketShipment{Target: b.City, Wood: 200, Clay: 30, Iron: 30, Crop: 40}
	if _, err := f.s.PreviewMarket(ctx, a, req); !errors.Is(err, ErrMarketProtected) {
		t.Fatal(err)
	}
	f.clock.Add(24 * 3600)
	if _, err := f.s.PreviewMarket(ctx, a, req); !errors.Is(err, ErrMarketRequired) {
		t.Fatal(err)
	}
	buildTestMarket(t, f, a.City, 1)
	rev := scalar(t, f.s.DB, "SELECT read_rev FROM city_mist_stock WHERE city_id=?", a.City)
	q, err := f.s.PreviewMarket(ctx, a, req)
	if err != nil || q.Merchants != 1 || q.Capacity != 300 || q.Speed != 12 || q.Return.Sub(q.Departure) != 2*q.Arrival.Sub(q.Departure) {
		t.Fatal(q, err)
	}
	req.Wood++
	if _, err := f.s.PreviewMarket(ctx, a, req); !errors.Is(err, ErrMarketMerchants) {
		t.Fatal(err)
	}
	if scalar(t, f.s.DB, "SELECT read_rev FROM city_mist_stock WHERE city_id=?", a.City) != rev ||
		scalar(t, f.s.DB, "SELECT COUNT(*) FROM mist_caravan") != 0 {
		t.Fatal("preview changed persisted state")
	}
}

func TestMarketDistances(t *testing.T) {
	for _, tc := range []struct {
		x, y           int
		speed, seconds int64
	}{{3, 4, 12000, 1500}, {3, 4, 15000, 1200}, {1, 1, 12000, 425}} {
		got, err := mistMarchSeconds(0, 0, tc.x, tc.y, tc.speed)
		if err != nil || got != tc.seconds {
			t.Fatal(tc, got, err)
		}
	}
}
