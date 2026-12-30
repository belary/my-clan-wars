package models

import (
	"context"
	"database/sql"
	"my-clan-wars/internal/sqlstats"
	"strings"
	"time"
)

type City struct {
	PlaySpeed      int             `json:"play_speed,omitempty"`
	ReadRevision   int64           `json:"read_rev,string,omitempty"`
	ID             int64           `json:"id,string"`
	WorldPlayerID  int64           `json:"world_player_id,string"`
	Resources      Resources       `json:"resources,omitzero"`
	Governance     *GovernanceView `json:"governance,omitempty"`
	Economy        *MistEconomy    `json:"economy,omitempty"`
	Buildings      []Building      `json:"buildings"`
	Orders         []Order         `json:"orders,omitzero"`
	ActiveTraining *TrainingOrder  `json:"active_training,omitempty"`
	ActiveMarch    *MarchGroup     `json:"active_march,omitempty"`
	Garrison       []GarrisonTroop `json:"garrison,omitempty"`
	TroopUpkeep    int64           `json:"upkeep_per_hour,string,omitempty"`
	TroopReserved  int64           `json:"reserved_per_hour,string,omitempty"`
	ActiveOrder    *Order          `json:"active_order"`
	EstimatedAt    time.Time       `json:"estimated_at"`
	PendingEvents  bool            `json:"pending_events"`
	Projection     *Projection     `json:"projection,omitempty"`
}

// Carry belongs to the estimated balance in Economy, not the persisted stock.
type Projection struct {
	Carry     [4]int64   `json:"carry"`
	NextEvent *time.Time `json:"next_event,omitempty"`
}
type Building struct {
	ID    int64  `json:"id,string"`
	Code  string `json:"code"`
	Level int    `json:"level"`
	Slot  int    `json:"slot,omitempty"`
}
type Order struct {
	ID          int64     `json:"id,string"`
	BuildingID  int64     `json:"building_id,string"`
	TargetLevel int       `json:"target_level"`
	Status      int       `json:"status"`
	StartAt     time.Time `json:"start_at"`
	FinishAt    time.Time `json:"finish_at"`
}
type JoinResult struct {
	WorldPlayerID int64 `json:"world_player_id,string"`
	CityID        int64 `json:"city_id,string"`
}

func LoadResources(ctx context.Context, tx *sql.Tx, city int64) (Resources, error) {
	var r Resources
	err := tx.QueryRowContext(ctx, `SELECT wood,stone,iron,food,crystal,wood_rate,stone_rate,iron_rate,food_rate,crystal_rate,warehouse_capacity,granary_capacity,crystal_capacity,settled_at FROM city_resource WHERE city_id=?`, city).Scan(&r.Balance.Wood, &r.Balance.Stone, &r.Balance.Iron, &r.Balance.Food, &r.Balance.Crystal, &r.Rate.Wood, &r.Rate.Stone, &r.Rate.Iron, &r.Rate.Food, &r.Rate.Crystal, &r.Warehouse, &r.Granary, &r.CrystalCap, &r.SettledAt)
	return r, err
}
func SaveResources(ctx context.Context, tx *sql.Tx, city int64, r Resources) error {
	_, err := tx.ExecContext(ctx, `UPDATE city_resource SET wood=?,stone=?,iron=?,food=?,crystal=?,wood_rate=?,stone_rate=?,iron_rate=?,food_rate=?,crystal_rate=?,warehouse_capacity=?,granary_capacity=?,crystal_capacity=?,settled_at=? WHERE city_id=?`, r.Balance.Wood, r.Balance.Stone, r.Balance.Iron, r.Balance.Food, r.Balance.Crystal, r.Rate.Wood, r.Rate.Stone, r.Rate.Iron, r.Rate.Food, r.Rate.Crystal, r.Warehouse, r.Granary, r.CrystalCap, r.SettledAt, city)
	return err
}

func Ledger(ctx context.Context, tx *sql.Tx, world, city int64, sourceType int, sourceID int64, line, reason int, before, after Values, at time.Time) error {
	b, a := before.Array(), after.Array()
	return ledger(ctx, tx, world, city, sourceType, sourceID, line, reason, b[:], a[:], []int{1, 2, 3, 4, 5}, at)
}
func ledger(ctx context.Context, tx *sql.Tx, world, city int64, sourceType int, sourceID int64, line, reason int, b, a []int64, types []int, at time.Time) error {
	var rows []string
	var args []any
	for i := range b {
		if a[i] == b[i] {
			continue
		}
		rows = append(rows, "(?,?,?,?,?,?,?,?,?,?,?)")
		args = append(args, world, city, types[i], sourceType, sourceID, line, reason, a[i]-b[i], b[i], a[i], at)
	}
	if len(rows) == 0 {
		return nil
	}
	_, err := tx.ExecContext(sqlstats.Stage(ctx, "resource_ledger"), `INSERT INTO resource_ledger(world_id,city_id,resource_type,source_type,source_id,line_no,reason,delta,balance_before,balance_after,effective_at) VALUES`+strings.Join(rows, ","), args...)
	return err
}
