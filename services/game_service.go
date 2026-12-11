package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"my-clan-wars/models"
	"time"
)

var (
	ErrUnavailable = errors.New("world unavailable")
	ErrBlocked     = errors.New("world event head blocked; retry later")
	ErrBacklog     = errors.New("world backlog; retry later")
	ErrForbidden   = errors.New("city or player unavailable")
	ErrConflict    = errors.New("request_id payload conflict")
	ErrTime        = errors.New("logical time reversal")
	ErrInvalid     = errors.New("invalid command")
	ErrPending     = errors.New("building already has a pending order")
	ErrFunds       = errors.New("insufficient resources")
)

type GameService struct {
	DB         *sql.DB
	Now        func() time.Time
	MaxCatchup int
}

func New(db *gorm.DB) (*GameService, error) {
	pool, err := db.DB()
	if err != nil {
		return nil, err
	}
	return &GameService{DB: pool, Now: time.Now, MaxCatchup: 64}, nil
}
func (s *GameService) now() time.Time { return s.Now().UTC().Truncate(time.Second) }

type world struct {
	Ruleset      int64
	Status       int
	Speed        string
	Start        time.Time
	End, Through sql.NullTime
}

func lockWorld(ctx context.Context, tx *sql.Tx, id int64) (world, error) {
	var w world
	err := tx.QueryRowContext(ctx, `SELECT ruleset_id,status,speed_multiplier,start_at,end_at,processed_through_at FROM game_world WHERE id=? FOR UPDATE`, id).Scan(&w.Ruleset, &w.Status, &w.Speed, &w.Start, &w.End, &w.Through)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrUnavailable
	}
	return w, err
}
func (w world) commandAt(now time.Time) error {
	if w.Status != 1 || w.Speed != "1.00" || now.Before(w.Start) || (w.End.Valid && !now.Before(w.End.Time)) {
		return ErrUnavailable
	}
	if w.Through.Valid && now.Before(w.Through.Time) {
		return ErrTime
	}
	return nil
}

type event struct {
	ID, Subject                                  int64
	Type, SubjectType, Priority, Status, Retries int
	Due                                          time.Time
	Retry                                        sql.NullTime
}

func head(ctx context.Context, tx *sql.Tx, worldID int64) (event, error) {
	var e event
	err := tx.QueryRowContext(ctx, `SELECT id,subject_id,event_type,subject_type,priority,status,retry_count,due_at,retry_after FROM world_event WHERE world_id=? AND status<>1 ORDER BY due_at,priority,id LIMIT 1`, worldID).Scan(&e.ID, &e.Subject, &e.Type, &e.SubjectType, &e.Priority, &e.Status, &e.Retries, &e.Due, &e.Retry)
	return e, err
}
func watermark(ctx context.Context, tx *sql.Tx, id int64, at time.Time) error {
	_, err := tx.ExecContext(ctx, "UPDATE game_world SET processed_through_at=? WHERE id=? AND (processed_through_at IS NULL OR processed_through_at<=?)", at, id, at)
	return err
}

// mutate drains one event per transaction, then rechecks under the world lock.
func (s *GameService) mutate(ctx context.Context, id int64, replay func(*sql.Tx) (bool, error), apply func(*sql.Tx, world, time.Time) error) error {
	for n := 0; n <= s.MaxCatchup; n++ {
		tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
		if err != nil {
			return err
		}
		w, err := lockWorld(ctx, tx, id)
		if err != nil {
			tx.Rollback()
			return err
		}
		if replay != nil {
			done, e := replay(tx)
			if done || e != nil {
				tx.Rollback()
				return e
			}
		}
		now := s.now()
		if err = w.commandAt(now); err != nil {
			tx.Rollback()
			return err
		}
		e, err := head(ctx, tx, id)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			tx.Rollback()
			return err
		}
		if err == nil && !e.Due.After(now) {
			tx.Rollback()
			if n == s.MaxCatchup {
				return ErrBacklog
			}
			if _, err = s.ProcessOne(ctx, id); err != nil {
				return err
			}
			continue
		}
		err = apply(tx, w, now)
		if err == nil {
			err = watermark(ctx, tx, id, now)
		}
		if err != nil {
			tx.Rollback()
			return err
		}
		return tx.Commit()
	}
	return ErrBacklog
}

func (s *GameService) Join(ctx context.Context, worldID, playerID, factionID int64, name string) (models.JoinResult, error) {
	var out models.JoinResult
	if name == "" || len([]rune(name)) > 64 || playerID <= 0 {
		return out, ErrInvalid
	}
	lookup := func(tx *sql.Tx) (bool, error) {
		err := tx.QueryRowContext(ctx, `SELECT wp.id,c.id FROM world_player wp JOIN city c ON c.world_player_id=wp.id AND c.is_capital=1 JOIN player p ON p.id=wp.player_id WHERE wp.world_id=? AND wp.player_id=? AND wp.status=1 AND p.status=1`, worldID, playerID).Scan(&out.WorldPlayerID, &out.CityID)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return err == nil, err
	}
	err := s.mutate(ctx, worldID, lookup, func(tx *sql.Tx, w world, now time.Time) error {
		var valid int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM cfg_faction f JOIN player p ON p.id=? AND p.status=1 WHERE f.ruleset_id=? AND f.id=?`, playerID, w.Ruleset, factionID).Scan(&valid); err != nil {
			return err
		}
		if valid != 1 {
			return ErrInvalid
		}
		var tile int64
		if err := tx.QueryRowContext(ctx, `SELECT t.id FROM map_tile t JOIN game_world w ON w.id=t.world_id LEFT JOIN city c ON c.tile_id=t.id WHERE t.world_id=? AND t.x<w.map_width AND t.y<w.map_height AND t.can_found_city=1 AND c.id IS NULL ORDER BY t.y,t.x LIMIT 1`, worldID).Scan(&tile); err != nil {
			return fmt.Errorf("no free founding tile: %w", err)
		}
		r, err := tx.ExecContext(ctx, `INSERT INTO world_player(world_id,ruleset_id,player_id,faction_id,lord_name) VALUES(?,?,?,?,?)`, worldID, w.Ruleset, playerID, factionID, name)
		if err != nil {
			return err
		}
		out.WorldPlayerID, err = r.LastInsertId()
		if err != nil {
			return err
		}
		r, err = tx.ExecContext(ctx, `INSERT INTO city(world_id,world_player_id,tile_id,name,is_capital) VALUES(?,?,?,?,1)`, worldID, out.WorldPlayerID, tile, name)
		if err != nil {
			return err
		}
		out.CityID, err = r.LastInsertId()
		if err != nil {
			return err
		}
		// Initial resources and buildings are part of the explicitly versioned dev ruleset.
		var code string
		if err = tx.QueryRowContext(ctx, "SELECT code FROM cfg_ruleset WHERE id=?", w.Ruleset).Scan(&code); err != nil {
			return err
		}
		if code != "dev-economy-v1" {
			return fmt.Errorf("initialization unsupported for ruleset %s", code)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO city_building(city_id,building_type_id,slot_no,level) SELECT ?,id,ROW_NUMBER() OVER(ORDER BY id),IF(code='castle',1,0) FROM cfg_building WHERE ruleset_id=? AND (faction_id IS NULL OR faction_id=?)`, out.CityID, w.Ruleset, factionID)
		if err != nil {
			return err
		}
		initial := models.Values{Wood: 200 * models.Unit, Stone: 200 * models.Unit, Iron: 200 * models.Unit, Food: 200 * models.Unit, Crystal: 200 * models.Unit}
		_, err = tx.ExecContext(ctx, `INSERT INTO city_resource(city_id,wood,stone,iron,food,crystal,warehouse_capacity,granary_capacity,crystal_capacity,settled_at) VALUES(?,?,?,?,?,?,?,?,?,?)`, out.CityID, initial.Wood, initial.Stone, initial.Iron, initial.Food, initial.Crystal, 1000*models.Unit, 1000*models.Unit, 1000*models.Unit, now)
		if err != nil {
			return err
		}
		return models.Ledger(ctx, tx, worldID, out.CityID, 3, out.CityID, 1, 5, models.Values{}, initial, now)
	})
	return out, err
}

func authorize(ctx context.Context, tx *sql.Tx, worldID, playerID, cityID int64) (int64, int64, error) {
	var wp, faction int64
	err := tx.QueryRowContext(ctx, `SELECT wp.id,wp.faction_id FROM city c JOIN world_player wp ON wp.id=c.world_player_id JOIN player p ON p.id=wp.player_id WHERE c.id=? AND c.world_id=? AND wp.player_id=? AND c.status=1 AND wp.status=1 AND p.status=1`, cityID, worldID, playerID).Scan(&wp, &faction)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrForbidden
	}
	return wp, faction, err
}

func (s *GameService) City(ctx context.Context, worldID, playerID, cityID int64) (models.City, error) {
	out := models.City{ID: cityID, Buildings: []models.Building{}, Orders: []models.Order{}}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	out.WorldPlayerID, _, err = authorize(ctx, tx, worldID, playerID, cityID)
	if err != nil {
		return out, err
	}
	r, err := models.LoadResources(ctx, tx, cityID)
	if err != nil {
		return out, err
	}
	at := s.now()
	e, err := head(ctx, tx, worldID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	// Do not estimate past an unprocessed change of production. Reads never write.
	if err == nil && !e.Due.After(at) {
		at = e.Due
		out.PendingEvents = true
	}
	out.Resources, err = r.At(at)
	if err != nil {
		return out, err
	}
	out.EstimatedAt = at
	rows, err := tx.QueryContext(ctx, `SELECT cb.id,b.code,cb.level FROM city_building cb JOIN cfg_building b ON b.id=cb.building_type_id WHERE cb.city_id=? ORDER BY cb.slot_no`, cityID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var b models.Building
		if err = rows.Scan(&b.ID, &b.Code, &b.Level); err != nil {
			rows.Close()
			return out, err
		}
		out.Buildings = append(out.Buildings, b)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	rows, err = tx.QueryContext(ctx, `SELECT id,building_id,target_level,status,start_at,finish_at FROM game_order WHERE city_id=? AND queue_type=1 ORDER BY id`, cityID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var o models.Order
		if err = rows.Scan(&o.ID, &o.BuildingID, &o.TargetLevel, &o.Status, &o.StartAt, &o.FinishAt); err != nil {
			return out, err
		}
		out.Orders = append(out.Orders, o)
	}
	return out, rows.Err()
}
