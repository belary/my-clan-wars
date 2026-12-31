package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"
)

type MistAllianceRank struct {
	Alliance  int64  `json:"alliance_id,string"`
	Name      string `json:"name"`
	Tag       string `json:"tag"`
	Disbanded bool   `json:"disbanded"`
	Units     int64  `json:"score_units,string"`
	Rate      int    `json:"vp_per_hour"`
	Rank      int    `json:"rank"`
}

// Both score-affecting arrivals use existing event queues and retain the original due time.
const pendingSeasonArrivals = ` FROM world_event e
 WHERE e.world_id=? AND e.status IN (0,2) AND
 (e.event_type=7 OR e.event_type=3 AND EXISTS (SELECT 1 FROM army_march m
 WHERE m.world_id=e.world_id AND m.id=e.subject_id AND m.target_city_id=e.city_id
 AND m.terms_snapshot->>'$.mode'='siege'))`

func dueSeasonArrival(ctx context.Context, tx *sql.Tx, world int64, at time.Time) (event, error) {
	var e event
	err := tx.QueryRowContext(ctx, "SELECT e.id,e.city_id"+pendingSeasonArrivals+
		" AND e.due_at<=? ORDER BY e.due_at,e.priority,e.id LIMIT 1", world, at).Scan(&e.ID, &e.City)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return e, err
}

func mistSeasonEnd(ctx context.Context, tx *sql.Tx, world int64) (sql.NullTime, error) {
	var end sql.NullTime
	err := tx.QueryRowContext(ctx, "SELECT ends_at FROM mist_season WHERE world_id=?", world).Scan(&end)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return end, err
}

func strategicBeneficiary(ctx context.Context, tx *sql.Tx, world, member int64) (sql.NullInt64, error) {
	var id sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT a.id FROM alliance_member m JOIN alliance a
 ON a.id=m.alliance_id AND a.world_id=m.world_id AND a.status=1
 WHERE m.world_id=? AND m.world_player_id=?`, world, member).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return id, err
}

func seasonUnits(from, until time.Time, rate int) (int64, error) {
	elapsed := until.Unix() - from.Unix()
	if elapsed < 0 || rate < 1 || rate > 10000 || elapsed > math.MaxInt64/int64(rate) {
		return 0, fmt.Errorf("invalid strategic city scoring interval")
	}
	return elapsed * int64(rate), nil
}

// Callers hold the exclusive world lock. The saved beneficiary is authoritative for the old interval.
func changeStrategicBeneficiary(ctx context.Context, tx *sql.Tx, world, city, member int64, at time.Time) error {
	var old sql.NullInt64
	var since, end time.Time
	var rate int
	err := tx.QueryRowContext(ctx, `SELECT c.beneficiary_alliance_id,c.settled_at,c.vp_per_hour,s.ends_at
 FROM mist_strategic_city c JOIN mist_season s ON s.world_id=c.world_id
 WHERE c.world_id=? AND c.city_id=? FOR UPDATE`, world, city).Scan(&old, &since, &rate, &end)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	next, err := strategicBeneficiary(ctx, tx, world, member)
	if err != nil || next == old {
		return err
	}
	at = minTime(at, end)
	if err := creditStrategicScore(ctx, tx, world, old, since, at, rate); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE mist_strategic_city SET beneficiary_alliance_id=?,settled_at=?
 WHERE world_id=? AND city_id=?`, next, at, world, city)
	return err
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func creditStrategicScore(ctx context.Context, tx *sql.Tx, world int64, alliance sql.NullInt64, from, to time.Time, rate int) error {
	units, err := seasonUnits(from, to, rate)
	if err != nil || !alliance.Valid || units == 0 {
		return err
	}
	return siegeWriteOne(ctx, tx, `UPDATE mist_alliance_score SET score_units=score_units+?
 WHERE world_id=? AND alliance_id=?`, units, world, alliance.Int64)
}

func updateSeasonAlliance(ctx context.Context, tx *sql.Tx, world, member, alliance int64, action string, at time.Time) error {
	end, err := mistSeasonEnd(ctx, tx, world)
	if err != nil || !end.Valid || !at.Before(end.Time) {
		return err
	}
	if action == "create" {
		if _, err := tx.ExecContext(ctx, "INSERT INTO mist_alliance_score(world_id,alliance_id) VALUES(?,?)", world, alliance); err != nil {
			return err
		}
	}
	var city int64
	err = tx.QueryRowContext(ctx, `SELECT sc.city_id FROM mist_strategic_city sc JOIN city c ON c.id=sc.city_id AND c.world_id=sc.world_id
 WHERE sc.world_id=? AND c.world_player_id=?`, world, member).Scan(&city)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return changeStrategicBeneficiary(ctx, tx, world, city, member, at)
}

func loadMistRanks(ctx context.Context, tx *sql.Tx, world int64) ([]MistAllianceRank, error) {
	rows, err := tx.QueryContext(ctx, `SELECT a.id,a.name,a.tag,a.status=2,s.score_units FROM mist_alliance_score s
 JOIN alliance a ON a.world_id=s.world_id AND a.id=s.alliance_id WHERE s.world_id=?`, world)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ranks := []MistAllianceRank{}
	for rows.Next() {
		var r MistAllianceRank
		if err := rows.Scan(&r.Alliance, &r.Name, &r.Tag, &r.Disbanded, &r.Units); err != nil {
			return nil, err
		}
		ranks = append(ranks, r)
	}
	return ranks, rows.Err()
}

func rankMistAlliances(ranks []MistAllianceRank) {
	sort.Slice(ranks, func(i, j int) bool {
		if ranks[i].Units == ranks[j].Units {
			return ranks[i].Alliance < ranks[j].Alliance
		}
		return ranks[i].Units > ranks[j].Units
	})
	for i := range ranks {
		ranks[i].Rank = i + 1
		if i > 0 && ranks[i-1].Units == ranks[i].Units {
			ranks[i].Rank = ranks[i-1].Rank
		}
	}
}

func projectSeason(ctx context.Context, tx *sql.Tx, world int64, v *MistSeasonView, at time.Time) error {
	if v.EndsAt == nil {
		return nil
	}
	if !at.Before(*v.EndsAt) {
		v.Finalizing = v.Result == nil
		return nil
	}
	cutoff := at
	if e, err := dueSeasonArrival(ctx, tx, world, cutoff); err != nil {
		return err
	} else if e.ID != 0 {
		v.Syncing = true
		return nil
	}
	ranks, err := loadMistRanks(ctx, tx, world)
	if err != nil {
		return err
	}
	index := map[int64]int{}
	for i, r := range ranks {
		index[r.Alliance] = i
	}
	rows, err := tx.QueryContext(ctx, `SELECT slot,beneficiary_alliance_id,settled_at,vp_per_hour
 FROM mist_strategic_city WHERE world_id=? AND beneficiary_alliance_id IS NOT NULL`, world)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var slot, rate int
		var alliance int64
		var from time.Time
		if err := rows.Scan(&slot, &alliance, &from, &rate); err != nil {
			return err
		}
		units, err := seasonUnits(from, cutoff, rate)
		if err != nil {
			return err
		}
		i, ok := index[alliance]
		if !ok || ranks[i].Units > math.MaxInt64-units {
			return fmt.Errorf("invalid strategic city beneficiary")
		}
		ranks[i].Units += units
		ranks[i].Rate += rate
		v.Cities[slot-1].Alliance = ranks[i].Name
	}
	rankMistAlliances(ranks)
	v.Ranks = ranks
	return rows.Err()
}
