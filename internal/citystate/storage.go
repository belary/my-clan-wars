package citystate

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"

	"my-clan-wars/internal/sqlstats"
	"my-clan-wars/models"
)

const baseColumns = `s.world_id,s.world_player_id,s.player_id,s.faction_id,s.ruleset_id,s.ruleset_published_at,
 s.wood,s.clay,s.iron,s.crop,s.wood_carry,s.clay_carry,s.iron_carry,s.crop_carry,s.settled_at,
 s.wood_rate,s.clay_rate,s.iron_rate,s.crop_rate,s.population,s.base_crop,s.warehouse_capacity,s.granary_capacity,
 s.buildings,s.active_order,s.next_event_at,s.read_rev`

const reinforcementUpkeep = "COALESCE((SELECT SUM(initial_quantity*upkeep) FROM city_reinforcement WHERE world_id=%s AND source_city_id=%s AND settled_at IS NULL),0)"
const transferUpkeep = "COALESCE((SELECT SUM(upkeep) FROM mist_troop_transfer WHERE world_id=? AND source_city_id=? AND settled_at IS NULL),0)"
const Columns = baseColumns + ",s.active_training,s.garrison,s.active_march,s.governance_mode,s.governance_effective_at,s.governance_version," +
	"COALESCE((SELECT SUM(initial_quantity*upkeep) FROM city_reinforcement WHERE world_id=s.world_id AND source_city_id=s.city_id AND settled_at IS NULL),0)," +
	"COALESCE((SELECT SUM(upkeep) FROM mist_troop_transfer WHERE world_id=s.world_id AND source_city_id=s.city_id AND settled_at IS NULL),0)"

type Record struct {
	State
	sites, order, training, garrison, march []byte
}

func (s *Record) Dest() []any {
	return append(s.baseDest(), &s.training, &s.garrison, &s.march, &s.Governance.Mode, &s.Governance.Effective, &s.Governance.Version, &s.ReinforcementUpkeep, &s.TransferUpkeep)
}

func (s *Record) baseDest() []any {
	r := &s.Economy
	return []any{&s.World, &s.Member, &s.Player, &s.Faction, &s.Rule, &s.Published,
		&r.Balance.Wood, &r.Balance.Clay, &r.Balance.Iron, &r.Balance.Crop, &r.Carry[0], &r.Carry[1], &r.Carry[2], &r.Carry[3], &r.SettledAt,
		&r.Rate.Wood, &r.Rate.Clay, &r.Rate.Iron, &r.Rate.Crop, &r.Population, &r.BaseCrop, &r.Warehouse, &r.Granary, &s.sites, &s.order, &s.Due, &s.Revision}
}
func (s *Record) Decode() error {
	if len(s.sites) > 16384 || len(s.order) > 1024 || len(s.training) > 1024 || len(s.garrison) > 2048 {
		return errors.New("oversized city state")
	}
	if err := json.Unmarshal(s.sites, &s.Buildings); err != nil {
		return err
	}
	if s.order != nil {
		s.Active = new(models.Order)
		if err := json.Unmarshal(s.order, s.Active); err != nil {
			return err
		}
	}
	if s.training != nil {
		if err := json.Unmarshal(s.training, &s.Training); err != nil || s.Training == nil {
			return errors.New("invalid training projection")
		}
	}
	if s.garrison != nil {
		if err := json.Unmarshal(s.garrison, &s.Garrison); err != nil || s.Garrison == nil {
			return errors.New("invalid garrison projection")
		}
		if len(s.Garrison) == 0 {
			s.Garrison = nil
		}
	}
	if s.march != nil {
		if err := json.Unmarshal(s.march, &s.March); err != nil || s.March == nil {
			return errors.New("invalid march projection")
		}
	}
	return s.Validate()
}

const derived = `world_id=?,world_player_id=?,player_id=?,faction_id=?,ruleset_id=?,ruleset_published_at=?,
 wood_rate=?,clay_rate=?,iron_rate=?,crop_rate=?,population=?,base_crop=?,warehouse_capacity=?,granary_capacity=?,
 buildings=?,active_order=?,next_event_at=?,read_rev=1`

func (s State) params() ([]any, error) {
	b, a, err := s.values(true)
	if err != nil {
		return nil, err
	}
	r := s.Economy
	return []any{s.World, s.Member, s.Player, s.Faction, s.Rule, s.Published,
		r.Rate.Wood, r.Rate.Clay, r.Rate.Iron, r.Rate.Crop, r.Population, r.BaseCrop, r.Warehouse, r.Granary, b, a, s.Due}, nil
}

// Insert constructs a new city only after its building IDs are known.
func Insert(ctx context.Context, tx *sql.Tx, city int64, r models.MistEconomy) error {
	s, err := derive(ctx, tx, city, r, true, models.Governance{})
	if err != nil {
		return err
	}
	args, err := s.params()
	if err != nil {
		return err
	}
	args = append(args, city, r.Balance.Wood, r.Balance.Clay, r.Balance.Iron, r.Balance.Crop, r.Carry[0], r.Carry[1], r.Carry[2], r.Carry[3], r.SettledAt)
	_, err = tx.ExecContext(ctx, `INSERT INTO city_mist_stock SET `+derived+`,city_id=?,wood=?,clay=?,iron=?,crop=?,wood_carry=?,clay_carry=?,iron_carry=?,crop_carry=?,settled_at=?`, args...)
	return err
}

// Save runs once per visible mutation, after all order/event changes. Read
// the actual city head, including terminal and deferred events.
func (s State) Save(ctx context.Context, tx *sql.Tx, city int64, sitesChanged bool) error {
	if err := s.readDue(ctx, tx, city, true); err != nil {
		return err
	}
	b, a, err := s.values(sitesChanged)
	if err != nil {
		return err
	}
	r := s.Economy
	q := `UPDATE city_mist_stock SET wood=?,clay=?,iron=?,crop=?,wood_carry=?,clay_carry=?,iron_carry=?,crop_carry=?,settled_at=?,
 wood_rate=?,clay_rate=?,iron_rate=?,crop_rate=?,population=?,base_crop=?,warehouse_capacity=?,granary_capacity=?,
 active_order=?,next_event_at=?,read_rev=read_rev+1`
	args := []any{r.Balance.Wood, r.Balance.Clay, r.Balance.Iron, r.Balance.Crop, r.Carry[0], r.Carry[1], r.Carry[2], r.Carry[3], r.SettledAt,
		r.Rate.Wood, r.Rate.Clay, r.Rate.Iron, r.Rate.Crop, r.Population, r.BaseCrop, r.Warehouse, r.Granary, a, s.Due}
	var training any
	if s.Training != nil {
		raw, err := json.Marshal(s.Training)
		if err != nil {
			return err
		}
		training = string(raw)
	}
	garrison := s.Garrison
	if garrison == nil {
		garrison = []models.GarrisonTroop{}
	}
	raw, err := json.Marshal(garrison)
	if err != nil {
		return err
	}
	var march any
	if s.March != nil {
		data, err := json.Marshal(s.March)
		if err != nil {
			return err
		}
		march = string(data)
	}
	q += ",active_training=?,garrison=?,active_march=?"
	args = append(args, training, string(raw), march)
	if s.Governance.Version > 0 {
		q += ",governance_mode=?,governance_effective_at=?,governance_version=?"
		args = append(args, s.Governance.Mode, s.Governance.Effective, s.Governance.Version)
	}
	if sitesChanged {
		q += ",buildings=?"
		args = append(args, b)
	}
	res, err := tx.ExecContext(sqlstats.Stage(ctx, "city_save"), q+" WHERE city_id=? AND read_rev=? AND settled_at<=?", append(args, city, s.Revision, r.SettledAt)...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("city state version or watermark mismatch")
	}
	return nil
}

// Backfill runs under the migration lock with writers stopped. Only derived
// columns change. Recheck completed batches after an interrupted run.
func Backfill(ctx context.Context, conn *sql.Conn) error {
	var bad int
	err := conn.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM city c JOIN game_world w ON w.id=c.world_id
 JOIN cfg_ruleset r ON r.id=w.ruleset_id LEFT JOIN city_mist_stock s ON s.city_id=c.id
 WHERE r.code=? AND s.city_id IS NULL)`, Ruleset).Scan(&bad)
	if err != nil {
		return err
	}
	if bad != 0 {
		return errors.New("missing mist inventory")
	}
	var after int64
	for {
		rows, err := conn.QueryContext(ctx, "SELECT city_id FROM city_mist_stock WHERE city_id>? ORDER BY city_id LIMIT 64", after)
		if err != nil {
			return err
		}
		var ids []int64
		for rows.Next() {
			if err = rows.Scan(&after); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, after)
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err = backfillCity(ctx, tx, id); err != nil {
				tx.Rollback()
				return fmt.Errorf("city %d: %w", id, err)
			}
		}
		if err = tx.Commit(); err != nil {
			return err
		}
	}
}

func backfillCity(ctx context.Context, tx *sql.Tx, id int64) error {
	r, err := models.LoadMist(ctx, tx, id)
	if err != nil {
		return err
	}
	s, err := derive(ctx, tx, id, r, false, models.Governance{})
	if err != nil {
		return err
	}
	args, err := s.params()
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE city_mist_stock SET "+derived+" WHERE city_id=? AND read_rev IS NULL", append(args, id)...); err != nil {
		return err
	}
	var got Record
	if err = tx.QueryRowContext(ctx, "SELECT "+baseColumns+" FROM city_mist_stock s WHERE s.city_id=?", id).Scan(got.baseDest()...); err != nil {
		return err
	}
	if err = got.Decode(); err != nil {
		return err
	}
	s.Revision = got.Revision
	if !reflect.DeepEqual(got.State, s) {
		return errors.New("backfill differs from authoritative details")
	}
	return nil
}

// RefreshBoundary must run after all authoritative event changes.
func (s *State) RefreshBoundary(ctx context.Context, tx *sql.Tx, city int64) error {
	return s.readDue(ctx, tx, city, true)
}

// SaveBattle persists a loss-only transition after both projections have
// matched their authoritative rows in this transaction. Construction, active
// training and buildings are unchanged. Refresh the boundary after inserting
// the return event and retiring the arrival, not before.
func (s *State) SaveBattle(ctx context.Context, tx *sql.Tx, city int64, before State) error {
	oldCost, err := before.Upkeep()
	if err != nil {
		return err
	}
	newCost, err := s.Upkeep()
	if err != nil || newCost > oldCost {
		return errors.New("invalid battle upkeep")
	}
	freed := oldCost - newCost
	if before.Economy.Rate.Crop > math.MaxInt64-freed {
		return errors.New("battle crop rate overflow")
	}
	s.Economy.Rate.Crop = before.Economy.Rate.Crop + freed
	if err = s.Validate(); err != nil {
		return err
	}
	r := s.Economy
	query := `UPDATE city_mist_stock SET wood=?,clay=?,iron=?,crop=?,wood_carry=?,clay_carry=?,iron_carry=?,crop_carry=?,
 settled_at=?,crop_rate=?,next_event_at=?,read_rev=read_rev+1`
	args := []any{r.Balance.Wood, r.Balance.Clay, r.Balance.Iron, r.Balance.Crop, r.Carry[0], r.Carry[1], r.Carry[2], r.Carry[3], r.SettledAt, r.Rate.Crop, s.Due}
	if before.March != s.March {
		var active any
		if s.March != nil {
			raw, e := json.Marshal(s.March)
			if e != nil {
				return e
			}
			active = string(raw)
		}
		query += ",active_march=?"
		args = append(args, active)
	}
	if !slices.Equal(s.Garrison, before.Garrison) {
		troops := s.Garrison
		if troops == nil {
			troops = []models.GarrisonTroop{}
		}
		raw, e := json.Marshal(troops)
		if e != nil {
			return e
		}
		query += ",garrison=?"
		args = append(args, string(raw))
	}
	res, err := tx.ExecContext(sqlstats.Stage(ctx, "city_save"), query+" WHERE city_id=? AND world_id=? AND read_rev=? AND settled_at<=?", append(args, city, before.World, before.Revision, r.SettledAt)...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("battle state version or watermark mismatch")
	}
	s.Revision = before.Revision + 1
	return nil
}
