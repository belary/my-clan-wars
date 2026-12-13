package baseline

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"

	"my-clan-wars/internal/testdb"
	"my-clan-wars/models"
	"my-clan-wars/services"
	"my-clan-wars/settings"
)

// Capture the persisted stock, not the city's projected balance. Legacy
// production is per second and has no fractional carry.
type naturalState struct {
	OrderStatus, EventStatus, Level int
	CompletedAt, ProcessedAt        *time.Time
	Stock                           []int64
	Carry                           []int64
	SettledAt                       time.Time
}

type naturalSample struct {
	Ruleset, Request, Hash string
	Receipt                json.RawMessage
	EventID                int64
	DueAt                  time.Time
	Pending, Completed     naturalState
}

func TestGoldOffNaturalCompletion(t *testing.T) {
	for _, rule := range []string{"dev-economy-v1", services.MistRuleset} {
		t.Run(rule, func(t *testing.T) {
			ctx := t.Context()
			g, err := services.New(testdb.Open(t))
			must(t, err)
			must(t, settings.MigrateMist(ctx, g.DB, "../../migrations"))
			now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
			g.Now = func() time.Time { return now }
			p, err := g.CreateDevPlayer(ctx, "gold-baseline")
			must(t, err)
			s := naturalSample{Ruleset: rule, Request: "natural-order"}
			var world int64
			var c models.JoinResult
			var build func() (models.Order, error)
			if rule == services.MistRuleset {
				world, err = g.CreateMistWorld(ctx, "mist-gold-trial", 42, os.DirFS("../../docs/design"))
				must(t, err)
				c, err = g.JoinMist(ctx, world, p, faction(t, g, world), "trial")
				must(t, err)
				build = func() (models.Order, error) {
					return g.Build(ctx, world, p, c.CityID, services.SiteCommand{Slot: 2, Code: "crop", TargetLevel: 1}, s.Request)
				}
			} else {
				world, err = g.CreateDevWorld(ctx, "legacy", 42)
				must(t, err)
				c, err = g.Join(ctx, world, p, faction(t, g, world), "legacy")
				must(t, err)
				var id int64
				must(t, g.DB.QueryRowContext(ctx, `SELECT c.id FROM city_building c JOIN cfg_building b ON b.id=c.building_type_id WHERE c.city_id=? AND b.code='lumber'`, c.CityID).Scan(&id))
				build = func() (models.Order, error) { return g.Upgrade(ctx, world, p, c.CityID, id, s.Request) }
			}
			// One second of production exercises carry before the first debit.
			now = now.Add(time.Second)
			order, err := build()
			must(t, err)
			capture := func() naturalState {
				t.Helper()
				tx, err := g.DB.BeginTx(ctx, nil)
				must(t, err)
				defer tx.Rollback()
				var state naturalState
				var hash string
				var receipt []byte
				var due time.Time
				var eventID int64
				must(t, tx.QueryRowContext(ctx, `SELECT r.payload_hash,r.result,o.status,o.completed_at,b.level,e.id,e.status,e.due_at,e.processed_at
                    FROM game_order o JOIN city_building b ON b.id=o.building_id AND b.city_id=o.city_id
                    JOIN world_event e ON e.world_id=o.world_id AND e.subject_type=1 AND e.subject_id=o.id
                    JOIN command_request r ON r.world_id=o.world_id AND r.world_player_id=? AND r.request_id=? AND r.command_type=1
                    WHERE o.id=? AND o.world_id=? AND o.city_id=? AND o.start_at=? AND o.finish_at=e.due_at AND o.finish_at=?`,
					c.WorldPlayerID, s.Request, order.ID, world, c.CityID, order.StartAt, order.FinishAt).
					Scan(&hash, &receipt, &state.OrderStatus, &state.CompletedAt, &state.Level, &eventID, &state.EventStatus, &due, &state.ProcessedAt))
				if s.EventID != 0 && (s.EventID != eventID || s.Hash != hash || !bytes.Equal(s.Receipt, receipt) || !s.DueAt.Equal(due)) {
					t.Fatal("original command receipt or scheduled event changed")
				}
				s.Hash, s.Receipt, s.EventID, s.DueAt = hash, receipt, eventID, due
				if rule == services.MistRuleset {
					r, err := models.LoadMist(ctx, tx, c.CityID)
					must(t, err)
					stock := r.Balance.Array()
					state.Stock, state.Carry, state.SettledAt = stock[:], r.Carry[:], r.SettledAt
				} else {
					r, err := models.LoadResources(ctx, tx, c.CityID)
					must(t, err)
					stock := r.Balance.Array()
					state.Stock, state.SettledAt = stock[:], r.SettledAt
				}
				return state
			}
			now = order.FinishAt.Add(-time.Second)
			must(t, g.Tick(ctx))
			s.Pending = capture()
			now = order.FinishAt.Add(7 * time.Second)
			must(t, g.Tick(ctx))
			replay, err := build()
			must(t, err)
			if replay != order {
				t.Fatal("opening receipt changed on replay")
			}
			s.Completed = capture()
			got, err := json.MarshalIndent(s, "", "  ")
			must(t, err)
			want, err := os.ReadFile("testdata/gold-off-" + rule + ".json")
			must(t, err)
			// MySQL can return JSON object keys in a different order.
			var actual, expected any
			must(t, json.Unmarshal(got, &actual))
			must(t, json.Unmarshal(want, &expected))
			if !reflect.DeepEqual(actual, expected) {
				t.Fatalf("gold-off baseline changed for %s:\n%s", rule, got)
			}
		})
	}
}
