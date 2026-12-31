package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"
)

var ErrSeasonClosed = errors.New("season has ended")
var ErrSeasonFinalizing = errors.New("season final standings are pending")

type MistSeasonResult struct {
	EndsAt  time.Time          `json:"ends_at"`
	Ranks   []MistAllianceRank `json:"ranks"`
	Cities  []StrategicCity    `json:"cities"`
	Winners []string           `json:"winners"`
}

func requireSeasonArrival(ctx context.Context, tx *sql.Tx, world int64, arrival time.Time) error {
	end, err := mistSeasonEnd(ctx, tx, world)
	if err == nil && end.Valid && !arrival.Before(end.Time) {
		return ErrSeasonClosed
	}
	return err
}

// CloseDueMistSeasons shares the worker's game clock and rediscovers unfinished seasons after restart.
func (s *GameService) CloseDueMistSeasons(ctx context.Context) error {
	now, err := s.scanTime(ctx)
	if err != nil {
		return err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT world_id FROM mist_season WHERE finalized_at IS NULL AND ends_at<=? ORDER BY ends_at,world_id`, now)
	if err != nil {
		return err
	}
	var worlds []int64
	for rows.Next() {
		var world int64
		if err := rows.Scan(&world); err != nil {
			rows.Close()
			return err
		}
		worlds = append(worlds, world)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	var result error
	for _, world := range worlds {
		if IntakeStopped(ctx) {
			break
		}
		result = errors.Join(result, s.closeMistSeason(ctx, world))
	}
	return result
}

func (s *GameService) closeMistSeason(ctx context.Context, world int64) error {
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := lockWorld(ctx, tx, world, false); err != nil {
		return err
	}
	var end, finalized sql.NullTime
	if err := tx.QueryRowContext(ctx, "SELECT ends_at,finalized_at FROM mist_season WHERE world_id=? FOR UPDATE", world).Scan(&end, &finalized); err != nil {
		return err
	}
	if !end.Valid || finalized.Valid {
		return nil
	}
	now, err := s.businessTime(ctx, tx)
	if err != nil || now.Before(end.Time) {
		return err
	}
	due, err := dueSeasonArrival(ctx, tx, world, end.Time.Add(-time.Second))
	if err != nil || due.ID != 0 {
		return err
	}
	view, err := mistSeasonView(ctx, tx, world, 0)
	if err != nil {
		return err
	}
	result := MistSeasonResult{EndsAt: end.Time, Cities: view.Cities, Winners: []string{}}
	names, err := loadMistRanks(ctx, tx, world)
	if err != nil {
		return err
	}
	alliances := map[int64]string{}
	for _, rank := range names {
		alliances[rank.Alliance] = rank.Name
	}
	for i, city := range result.Cities {
		if city.SiegeObjective == nil {
			continue
		}
		var beneficiary sql.NullInt64
		var from time.Time
		if err := tx.QueryRowContext(ctx, `SELECT beneficiary_alliance_id,settled_at FROM mist_strategic_city
 WHERE world_id=? AND slot=? FOR UPDATE`, world, city.Slot).Scan(&beneficiary, &from); err != nil {
			return err
		}
		if err := creditStrategicScore(ctx, tx, world, beneficiary, from, end.Time, city.Rate); err != nil {
			return err
		}
		result.Cities[i].Alliance = alliances[beneficiary.Int64]
		if _, err := tx.ExecContext(ctx, "UPDATE mist_strategic_city SET settled_at=? WHERE world_id=? AND slot=?", end.Time, world, city.Slot); err != nil {
			return err
		}
	}
	result.Ranks, err = loadMistRanks(ctx, tx, world)
	if err != nil {
		return err
	}
	rankMistAlliances(result.Ranks)
	for _, r := range result.Ranks {
		if r.Rank != 1 || r.Units == 0 {
			break
		}
		result.Winners = append(result.Winners, strconv.FormatInt(r.Alliance, 10))
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	if err := siegeWriteOne(ctx, tx, `UPDATE mist_season SET finalized_at=?,final_result=? WHERE world_id=? AND finalized_at IS NULL`,
		now.Truncate(time.Second), raw, world); err != nil {
		return err
	}
	return s.commitAt(ctx, tx, now)
}
