package baseline

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"my-clan-wars/controllers"
)

func TestGoldOwnerHTTP(t *testing.T) {
	d := newDataset(t, 2, time.Now().UTC().Truncate(time.Second))
	// Different balances make owner substitution visible even when both
	// callers are members of this world. This is an isolated read fixture.
	_, err := d.game.DB.Exec("INSERT INTO gold_wallet(world_id,world_player_id,balance) VALUES(?,?,4)", d.world, d.cities[0].member)
	must(t, err)
	for _, tc := range []struct {
		player  int64
		token   string
		status  int
		balance string
	}{
		{d.cities[0].player, "token", 200, "4"},
		{d.cities[1].player, "token", 200, "0"},
		{d.cities[0].player, "bad", 401, ""},
		{99999, "token", 403, ""},
	} {
		handler := controllers.InitController(d.game, "token", tc.player)
		path := fmt.Sprintf("/api/v1/worlds/%d/gold?player_id=%d&world_player_id=%d", d.world, d.cities[0].player, d.cities[0].member)
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer "+tc.token)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		var body struct{ Data struct{ Balance string } }
		must(t, json.Unmarshal(res.Body.Bytes(), &body))
		if res.Code != tc.status || body.Data.Balance != tc.balance || (res.Code == 200 && res.Header().Get("Cache-Control") != "private, no-store") {
			t.Fatal(res.Code, res.Body.String())
		}
	}
}
