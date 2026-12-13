package services

import (
	"errors"
	"sync"
	"testing"

	"my-clan-wars/models"
)

func TestMySQLMistJoinReplay(t *testing.T) {
	f := mistFixture(t)
	db := f.s.DB
	legacy := scalar(t, db, "SELECT id FROM game_world WHERE name='test-world'")
	if v, err := f.s.JoinMist(testContext, legacy, f.player, f.faction, "wrong"); !errors.Is(err, ErrInvalid) || v != (models.JoinResult{}) {
		t.Fatal("legacy entry through mist", v, err)
	}

	p, err := f.s.CreateDevPlayer(testContext, "rejoining-player")
	if err != nil {
		t.Fatal(err)
	}
	join := func(name string) (models.JoinResult, error) {
		return f.s.JoinMist(testContext, f.world, p, f.faction, name)
	}
	// Force a failure after membership, city, buildings and stock were written.
	exec(t, db, `CREATE TRIGGER abort_join BEFORE INSERT ON resource_ledger FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='abort founding'`)
	if v, err := join("first"); err == nil || v != (models.JoinResult{}) {
		t.Fatal(v, err)
	}
	exec(t, db, "DROP TRIGGER abort_join")
	if scalar(t, db, "SELECT COUNT(*) FROM world_player WHERE world_id=? AND player_id=?", f.world, p) != 0 ||
		scalar(t, db, "SELECT COUNT(*) FROM city WHERE world_id=? AND name='first'", f.world) != 0 ||
		scalar(t, db, "SELECT COUNT(*) FROM city_mist_stock") != 2 {
		t.Fatal("partial founding")
	}

	var wg sync.WaitGroup
	results := make([]models.JoinResult, 12)
	for i := range results {
		wg.Go(func() {
			v, err := join("first")
			if err != nil {
				t.Error(err)
			}
			results[i] = v
		})
	}
	wg.Wait()
	first := results[0]
	for _, v := range results {
		if v != first || v.CityID == 0 {
			t.Fatal(results)
		}
	}
	tile := scalar(t, db, "SELECT tile_id FROM city WHERE id=?", first.CityID)
	again, err := join("renamed")
	if err != nil || again != first {
		t.Fatal(again, err)
	}
	if scalar(t, db, `SELECT COUNT(*) FROM city c JOIN world_player m ON m.id=c.world_player_id
        WHERE c.id=? AND c.tile_id=? AND c.is_capital=1 AND c.name='first' AND m.lord_name='first' AND m.player_id=?`, first.CityID, tile, p) != 1 {
		t.Fatal("replay changed capital identity")
	}
	if scalar(t, db, "SELECT COUNT(*) FROM command_request WHERE world_player_id=?", first.WorldPlayerID) != 0 ||
		scalar(t, db, "SELECT COUNT(*) FROM resource_ledger WHERE city_id=? AND source_type=3 AND delta=?", first.CityID, 750*models.Unit) != 4 ||
		scalar(t, db, "SELECT wood+clay+iron+crop FROM city_mist_stock WHERE city_id=?", first.CityID) != 3000*models.Unit {
		t.Fatal("repeated opening grant or unexpected request")
	}
}
