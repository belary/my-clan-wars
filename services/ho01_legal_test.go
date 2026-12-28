//go:build hc03

package services

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func (a *arena) prepareLegal(t *testing.T, add func() MarchTarget) {
	// Protect the defender's building budget even after the hundredth raid.
	db := a.s.DB
	exec(t, db, "INSERT INTO city_building(city_id,building_type_id,slot_no,level) SELECT ?,b.id,20,10 FROM cfg_building b JOIN game_world w ON w.ruleset_id=b.ruleset_id WHERE w.id=? AND b.code='hide'", a.target.City, a.world)
	rebuildBattleFixture(t, a.fixture, a.target.City)
	train, src, dst := add(), add(), add()
	a.extra = []MarchTarget{train, src}
	a.initial[train.City], a.initial[src.City], a.initial[dst.City] = 0, 4, 0
	seedMarchAttacker(t, a.fixture, src.City, 4)
	o := trainingBarracks(t, a.fixture, TrainingTarget(train))
	a.clock.Store(o.FinishAt.Unix())
	hcMust(t, a.s.Tick(t.Context()))
	q, err := a.s.TrainingPreview(t.Context(), TrainingTarget(train), "obs_shield", 1)
	hcMust(t, err)
	a.clock.Add(24 * 3600)
	sel := marchSelectionFor(t, a.fixture, dst.City, 2)
	p, err := a.s.MarchPreview(t.Context(), src, sel)
	hcMust(t, err)
	for i, kind := range []string{"defender", "source", "training", "march"} {
		req := "ho-" + kind
		path := "buildings"
		body := map[string]any{"request_id": req, "slot": 2, "code": "crop", "target_level": 1}
		field := "target_level"
		if i == 2 {
			path, field = "training", "quantity"
			body = map[string]any{"request_id": req, "quantity": 1, "troop_code": "obs_shield", "quote_version": q.Version}
		}
		if i == 3 {
			path, field = "marches", "quantity"
			body = map[string]any{"request_id": req, "x": sel.X, "y": sel.Y, "target_city_id": fmt.Sprint(dst.City), "quantity": "2", "troop_code": sel.Code, "quote_version": p.Version}
		}
		b, err := json.Marshal(body)
		hcMust(t, err)
		body[field] = 2
		if i == 3 {
			body[field] = "1"
		}
		changed, err := json.Marshal(body)
		hcMust(t, err)
		a.legal = append(a.legal, HCAction{i, kind, path, string(b), string(changed), req})
	}
}

func TestHO01Legal(t *testing.T) {
	root := hcGate(t)
	for _, n := range []int{0, 1, 100} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			a := newArena(t, n, "legal", false)
			modes := []string{"legal1", "legal2", "retry1", "retry2"}
			if n == 0 {
				modes = []string{"idle", "idlebare"}
			}
			if n == 1 {
				modes = []string{"alone"}
			}
			for i := 0; i < 4; i++ {
				for j := range modes {
					mode := modes[(i+j)%len(modes)]
					label := fmt.Sprintf("ho-legal-%d-%s-%d", n, mode, i)
					t.Run(label, func(t *testing.T) { a.runNodes(t, mode, filepath.Join(root, label)) })
					if t.Failed() {
						return
					}
				}
			}
		})
	}
}

// Replay only accepted commands at their authoritative effective second.
// All four actors are independent after the original wave. Generated order
// and follow-up march IDs can differ, so compare settled city states.
func (a *arena) checkLegal(t *testing.T, dir string, due time.Time, mode string) {
	db, ctx := a.s.DB, t.Context()
	delta := due.Sub(a.due)
	live := a.snapshot(t, delta)
	if !reflect.DeepEqual(live.Rows["reports"], a.ref[1].Rows["reports"]) {
		t.Fatal("wave differs from serial reports")
	}
	rows, err := db.Query("SELECT request_id,effective_at FROM command_request WHERE world_id=? AND request_id LIKE 'ho-%' ORDER BY effective_at,id", a.world)
	hcMust(t, err)
	type accepted struct {
		req string
		at  time.Time
	}
	var actions []accepted
	for rows.Next() {
		var x accepted
		hcMust(t, rows.Scan(&x.req, &x.at))
		actions = append(actions, x)
	}
	hcMust(t, rows.Err())
	hcMust(t, rows.Close())
	if len(actions) != 4 && !(strings.HasPrefix(mode, "legal") && len(actions) >= 2) {
		t.Fatal("wrong receipt count", len(actions))
	}
	a.returns(t, due)
	settled := a.snapshot(t, delta)
	if len(settled.Rows["reports"]) != a.count+1 {
		t.Fatal("missing follow-up battle")
	}
	a.restore(t)
	a.clock.Store(a.due.Unix())
	for range a.count {
		ok, e := a.s.ProcessOne(ctx, a.world)
		hcMust(t, e)
		if !ok {
			t.Fatal("serial wave stopped")
		}
	}
	actors := append([]MarchTarget{a.target, a.home}, a.extra...)
	for _, x := range actions {
		a.clock.Store(x.at.Add(-delta).Unix())
		var cmd HCAction
		for _, v := range a.legal {
			if v.Request == x.req {
				cmd = v
			}
		}
		if cmd.Request == "" {
			t.Fatal("unknown request")
		}
		actor := actors[cmd.Actor]
		var payload struct {
			X, Y    int
			Target  string `json:"target_city_id"`
			Version string `json:"quote_version"`
		}
		hcMust(t, json.Unmarshal([]byte(cmd.Body), &payload))
		switch cmd.Kind {
		case "source", "defender":
			_, err = a.s.Build(ctx, a.world, actor.Player, actor.City, SiteCommand{2, "crop", 1}, x.req)
		case "training":
			_, err = a.s.Train(ctx, TrainingTarget(actor), TrainingCommand{x.req, "obs_shield", 1, payload.Version})
		case "march":
			var target int64
			_, err = fmt.Sscan(payload.Target, &target)
			hcMust(t, err)
			_, err = a.s.March(ctx, actor, MarchCommand{MarchSelection: MarchSelection{X: payload.X, Y: payload.Y, Code: "obs_shield", Quantity: 2}, Target: target, Request: x.req, Version: payload.Version})
		}
		hcMust(t, err)
	}
	a.returns(t, a.due)
	serial := a.snapshot(t, 0)
	for id, v := range settled.Cities {
		if !reflect.DeepEqual(v, serial.Cities[id]) {
			t.Fatalf("settled city %d differs: actual %+v serial %+v", id, v, serial.Cities[id])
		}
	}
	raw, err := json.Marshal(map[string]any{"Due": due, "Unique": a.count, "Accepted": len(actions)})
	hcMust(t, err)
	hcMust(t, os.WriteFile(filepath.Join(dir, "legal.txt"), raw, 0600))
	t.Log("verified", mode, a.count, len(actions))
}
