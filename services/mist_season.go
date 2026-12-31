package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

var ErrStrategicCitiesFull = errors.New("all strategic city slots are occupied")

var strategicCityNames = [3]string{"雾海港口", "古代要塞", "远古神殿"}

type MistSeasonConfig struct {
	DurationHours int
	Rates         [3]int
}

func (c MistSeasonConfig) valid() bool {
	if c.DurationHours < 1 || c.DurationHours > 8760 {
		return false
	}
	for _, rate := range c.Rates {
		if rate < 1 || rate > 10000 {
			return false
		}
	}
	return true
}

func insertMistSeason(ctx context.Context, tx *sql.Tx, world int64, config MistSeasonConfig) error {
	if _, err := tx.ExecContext(ctx, "INSERT INTO mist_season(world_id,duration_hours) VALUES(?,?)", world, config.DurationHours); err != nil {
		return err
	}
	for i, rate := range config.Rates {
		if _, err := tx.ExecContext(ctx, "INSERT INTO mist_strategic_city(world_id,slot,vp_per_hour) VALUES(?,?,?)", world, i+1, rate); err != nil {
			return err
		}
	}
	return nil
}

func checkSeasonConfig(ctx context.Context, tx *sql.Tx, world int64, config MistSeasonConfig) error {
	var duration int
	err := tx.QueryRowContext(ctx, "SELECT duration_hours FROM mist_season WHERE world_id=?", world).Scan(&duration)
	if errors.Is(err, sql.ErrNoRows) || err == nil && duration != config.DurationHours {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	for i, expected := range config.Rates {
		var rate int
		if err := tx.QueryRowContext(ctx, "SELECT vp_per_hour FROM mist_strategic_city WHERE world_id=? AND slot=?", world, i+1).Scan(&rate); err != nil {
			return err
		}
		if rate != expected {
			return ErrConflict
		}
	}
	return nil
}

func joinMistSeason(ctx context.Context, tx *sql.Tx, world int64, at time.Time) error {
	if err := requireSeasonArrival(ctx, tx, world, at); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE mist_season SET starts_at=?,ends_at=TIMESTAMPADD(HOUR,duration_hours,?)
 WHERE world_id=? AND starts_at IS NULL`, at, at, world)
	return err
}

type StrategicCity struct {
	Slot     int    `json:"slot"`
	Alliance string `json:"alliance,omitempty"`
	Title    string `json:"title"`
	Rate     int    `json:"vp_per_hour"`
	*SiegeObjective
}

type MistSeasonView struct {
	Result     *MistSeasonResult  `json:"result,omitempty"`
	Finalizing bool               `json:"finalizing,omitempty"`
	Ranks      []MistAllianceRank `json:"ranks,omitempty"`
	Syncing    bool               `json:"syncing,omitempty"`
	StartsAt   *time.Time         `json:"starts_at"`
	EndsAt     *time.Time         `json:"ends_at"`
	Cities     []StrategicCity    `json:"cities"`
}

func mistSeasonView(ctx context.Context, tx *sql.Tx, world, member int64) (*MistSeasonView, error) {
	var v MistSeasonView
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT starts_at,ends_at,final_result FROM mist_season WHERE world_id=?", world).Scan(&v.StartsAt, &v.EndsAt, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &v.Result); err != nil {
			return nil, err
		}
	}
	rows, err := tx.QueryContext(ctx, "SELECT slot,vp_per_hour,COALESCE(city_id,0) FROM mist_strategic_city WHERE world_id=? ORDER BY slot", world)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var c StrategicCity
		var id int64
		if err := rows.Scan(&c.Slot, &c.Rate, &id); err != nil {
			rows.Close()
			return nil, err
		}
		c.Title = strategicCityNames[c.Slot-1]
		v.Cities = append(v.Cities, c)
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i, id := range ids {
		if id != 0 {
			v.Cities[i].SiegeObjective, err = loadSiegeObjective(ctx, tx, world, member, id)
			if err != nil {
				return nil, err
			}
		}
	}
	return &v, nil
}

// A zero slot is either a full season or an ordinary world. The boolean distinguishes them.
func nextStrategicSlot(ctx context.Context, tx *sql.Tx, world int64) (bool, int, error) {
	var season bool
	var slot int
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM mist_season WHERE world_id=?),
 COALESCE((SELECT MIN(slot) FROM mist_strategic_city WHERE world_id=? AND city_id IS NULL),0)`, world, world).Scan(&season, &slot)
	return season, slot, err
}
