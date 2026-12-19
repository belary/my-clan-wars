package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"my-clan-wars/models"
	"sync"
	"time"
)

var (
	ErrUnavailable = errors.New("world unavailable")
	ErrBlocked     = errors.New("event head blocked; retry later")
	ErrEarly       = errors.New("event not due")
	ErrBacklog     = errors.New("world backlog; retry later")
	ErrForbidden   = errors.New("city or player unavailable")
	ErrConflict    = errors.New("request_id payload conflict")
	ErrTime        = errors.New("logical time reversal")
	ErrInvalid     = errors.New("invalid command")
	ErrPending     = errors.New("building already has a pending order")
	ErrFunds       = errors.New("insufficient resources")
	ErrNameTaken   = errors.New("village name already taken")
)

type GameService struct {
	CheckUTC        func(time.Time, time.Time, time.Time) error
	Ready           func(context.Context) error
	DatabaseTimeout time.Duration
	scanOnce        sync.Once
	scanner         *Scanner
	DB              *sql.DB
	Now             func() time.Time
	MaxCatchup      int
	Observer        Observer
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
	Code         string
	Status       int
	Speed        string
	Start        time.Time
	End, Through sql.NullTime
}

// City writes take a shared world lock (maintenance barrier), then one
// exclusive city lock. World commands and legacy writes stay exclusive.
func lockScope(ctx context.Context, tx *sql.Tx, id, city int64) (world, error) {
	lock := " FOR UPDATE OF w"
	if city != 0 {
		lock = " FOR SHARE OF w"
	}
	var w world
	err := tx.QueryRowContext(ctx, `SELECT w.ruleset_id,w.status,w.speed_multiplier,w.start_at,w.end_at,w.processed_through_at,r.code FROM game_world w JOIN cfg_ruleset r ON r.id=w.ruleset_id WHERE w.id=?`+lock, id).Scan(&w.Ruleset, &w.Status, &w.Speed, &w.Start, &w.End, &w.Through, &w.Code)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrUnavailable
	}
	if err == nil && city != 0 {
		if w.Code != MistRuleset {
			return w, ErrInvalid
		}
		// Every successful city write settles the stock in the same transaction.
		// Its timestamp is also this city's logical watermark.
		err = tx.QueryRowContext(ctx, `SELECT s.settled_at FROM city c JOIN city_mist_stock s ON s.city_id=c.id WHERE c.id=? AND c.world_id=? FOR UPDATE OF c,s`, city, id).Scan(&w.Through)
		if errors.Is(err, sql.ErrNoRows) {
			err = ErrForbidden
		}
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
	Global                                       bool
	ID, Subject                                  int64
	Type, SubjectType, Priority, Status, Retries int
	Due                                          time.Time
	Retry                                        sql.NullTime
}

func head(ctx context.Context, tx *sql.Tx, worldID, city int64, rule string) (event, error) {
	var e event
	scopeColumn := "0"
	if rule == MistRuleset {
		scopeColumn = "city_id"
	}
	var scope int64
	query := "SELECT " + scopeColumn + ",id,subject_id,event_type,subject_type,priority,status,retry_count,due_at,retry_after FROM world_event WHERE world_id=? AND status IN (0,2)"
	args := []any{worldID}
	if rule == MistRuleset {
		query += " AND city_id IN (0,?)"
		args = append(args, city)
	}
	err := tx.QueryRowContext(ctx, query+" ORDER BY due_at,priority,id LIMIT 1", args...).Scan(&scope, &e.ID, &e.Subject, &e.Type, &e.SubjectType, &e.Priority, &e.Status, &e.Retries, &e.Due, &e.Retry)
	if err == nil && scope != city && rule == MistRuleset {
		e.Global = true
	}
	return e, err
}
func watermark(ctx context.Context, tx *sql.Tx, id int64, at time.Time) error {
	_, err := tx.ExecContext(ctx, "UPDATE game_world SET processed_through_at=? WHERE id=? AND (processed_through_at IS NULL OR processed_through_at<=?)", at, id, at)
	return err
}

// mutate drains one event per transaction, then rechecks under the world lock.
func (s *GameService) mutate(ctx context.Context, id, city int64, replay func(*sql.Tx) (bool, error), apply func(*sql.Tx, world, time.Time) error) error {
	ctx, cancelDatabase := s.databaseContext(ctx)
	defer cancelDatabase()
	for n := 0; n <= s.MaxCatchup; n++ {
		tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
		if err != nil {
			return err
		}
		started := time.Now()
		w, err := s.timedLock(ctx, tx, id, city)
		if err != nil {
			tx.Rollback()
			return err
		}
		if replay != nil {
			done, e := replay(tx)
			if done || e != nil {
				tx.Rollback()
				if done {
					s.count("replay")
				} else if errors.Is(e, ErrConflict) {
					s.count("request_conflict")
				}
				return e
			}
		}
		ref, err := s.businessTime(ctx, tx)
		if err != nil {
			tx.Rollback()
			return err
		}
		now := ref.Truncate(time.Second)
		if err = w.commandAt(now); err != nil {
			tx.Rollback()
			return err
		}
		e, err := head(ctx, tx, id, city, w.Code)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			tx.Rollback()
			return err
		}
		if err == nil && !e.Due.After(now) {
			tx.Rollback()
			if e.Global {
				return ErrBlocked
			}
			if n == s.MaxCatchup {
				return ErrBacklog
			}
			if _, err = s.processHead(ctx, id, city, 0, "catchup"); err != nil {
				return err
			}
			continue
		}
		err = apply(tx, w, now)
		if err == nil && city == 0 {
			err = watermark(ctx, tx, id, now)
		}
		if err != nil {
			tx.Rollback()
			return err
		}
		err = s.commitAt(ctx, tx, ref)
		if s.Observer != nil && err == nil {
			s.Observer.Duration("command_tx", time.Since(started))
		}
		return err
	}
	return ErrBacklog
}

func (s *GameService) Join(ctx context.Context, worldID, playerID, factionID int64, name string) (models.JoinResult, error) {
	return s.join(ctx, worldID, playerID, factionID, name, "")
}

// JoinMist protects the preview from founding in a legacy world by mistake.
func (s *GameService) JoinMist(ctx context.Context, worldID, playerID, factionID int64, name string) (models.JoinResult, error) {
	return s.join(ctx, worldID, playerID, factionID, name, MistRuleset)
}

func (s *GameService) join(ctx context.Context, worldID, playerID, factionID int64, name, expectedRule string) (models.JoinResult, error) {
	var out models.JoinResult
	if name == "" || len([]rune(name)) > 64 || playerID <= 0 {
		return out, ErrInvalid
	}
	lookup := func(tx *sql.Tx) (bool, error) {
		var rule string
		err := tx.QueryRowContext(ctx, `SELECT wp.id,c.id,r.code FROM city c `+cityRelations+`
            JOIN cfg_ruleset r ON r.id=w.ruleset_id WHERE c.is_capital=1 AND c.world_id=? AND wp.player_id=? AND c.status=1 AND wp.status=1 AND p.status=1`, worldID, playerID).Scan(&out.WorldPlayerID, &out.CityID, &rule)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err == nil && expectedRule != "" && rule != expectedRule {
			return false, ErrInvalid
		}
		return err == nil, err
	}
	err := s.mutate(ctx, worldID, 0, lookup, func(tx *sql.Tx, w world, now time.Time) error {
		if expectedRule != "" && w.Code != expectedRule {
			return ErrInvalid
		}
		// A membership without a valid capital must never create another city.
		var exists bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM world_player WHERE world_id=? AND player_id=?)", worldID, playerID).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return ErrForbidden
		}
		var valid int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM cfg_faction f JOIN player p ON p.id=? AND p.status=1 WHERE f.ruleset_id=? AND f.id=?`, playerID, w.Ruleset, factionID).Scan(&valid); err != nil {
			return err
		}
		if valid != 1 {
			return ErrInvalid
		}
		var tile int64
		tileQuery := `SELECT t.id FROM map_tile t JOIN game_world w ON w.id=t.world_id LEFT JOIN city c ON c.tile_id=t.id WHERE t.world_id=? AND t.x<w.map_width AND t.y<w.map_height AND t.can_found_city=1 AND c.id IS NULL`
		if w.Code == MistRuleset {
			var taken bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM world_player WHERE world_id=? AND lord_name=?)", worldID, name).Scan(&taken); err != nil {
				return err
			}
			if taken {
				return ErrNameTaken
			}
			tileQuery += ` AND t.resource_bonus->>'$.kind'='meadow' ORDER BY CASE WHEN t.x=61 AND t.y=63 THEN 0 WHEN t.x=56 AND t.y=62 THEN 1 WHEN t.x=66 AND t.y=64 THEN 2 ELSE 3 END,t.y,t.x LIMIT 1`
		} else {
			tileQuery += " ORDER BY t.y,t.x LIMIT 1"
		}
		if err := tx.QueryRowContext(ctx, tileQuery, worldID).Scan(&tile); err != nil {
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
		if w.Code == MistRuleset {
			if err := initMistCity(ctx, tx, worldID, w.Ruleset, out.CityID, now); err != nil {
				return err
			}
			// This transaction already owns the exclusive world lock.
			policy, err := latestGoldPolicy(ctx, tx, worldID)
			if err != nil || !policy.Grant {
				return err
			}
			_, err = grantWelcome(ctx, tx, worldID, out.WorldPlayerID, out.CityID, policy, goldFounding, now)
			return err
		}
		if w.Code != "dev-economy-v1" {
			return fmt.Errorf("initialization unsupported for ruleset %s", w.Code)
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
	if err != nil {
		return models.JoinResult{}, err
	}
	return out, nil
}

// Commands, reads and event workers must agree on the complete ownership
// chain. A city ID or player ID alone does not establish world membership.
const cityRelations = `
 JOIN game_world w ON w.id=c.world_id
 JOIN world_player wp ON wp.id=c.world_player_id AND wp.world_id=c.world_id AND wp.ruleset_id=w.ruleset_id
 JOIN cfg_faction f ON f.id=wp.faction_id AND f.ruleset_id=w.ruleset_id
 JOIN player p ON p.id=wp.player_id
 JOIN map_tile t ON t.id=c.tile_id AND t.world_id=c.world_id `

func authorize(ctx context.Context, tx *sql.Tx, worldID, playerID, cityID int64) (int64, int64, error) {
	var wp, faction int64
	err := tx.QueryRowContext(ctx, `SELECT wp.id,wp.faction_id FROM city c `+cityRelations+` WHERE c.id=? AND c.world_id=? AND wp.player_id=? AND c.status=1 AND wp.status=1 AND p.status=1`, cityID, worldID, playerID).Scan(&wp, &faction)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrForbidden
	}
	return wp, faction, err
}

func (s *GameService) City(ctx context.Context, worldID, playerID, cityID int64) (models.City, error) {
	ctx, cancelDatabase := s.databaseContext(ctx)
	defer cancelDatabase()
	out := models.City{ID: cityID, Buildings: []models.Building{}, Orders: []models.Order{}}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var faction int64
	out.WorldPlayerID, faction, err = authorize(ctx, tx, worldID, playerID, cityID)
	if err != nil {
		return out, err
	}
	var ruleID int64
	var ruleCode string
	if err = tx.QueryRowContext(ctx, "SELECT r.id,r.code FROM game_world w JOIN cfg_ruleset r ON r.id=w.ruleset_id WHERE w.id=?", worldID).Scan(&ruleID, &ruleCode); err != nil {
		return out, err
	}
	ref, err := s.businessTime(ctx, tx)
	if err != nil {
		return out, err
	}
	at := ref.Truncate(time.Second)
	e, err := head(ctx, tx, worldID, cityID, ruleCode)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	// Do not estimate past an unprocessed change of production. Reads never write.
	if err == nil && !e.Due.After(at) {
		at = e.Due
		out.PendingEvents = true
	}
	out.EstimatedAt = at
	if ruleCode == MistRuleset {
		r, sites, err := mistState(ctx, tx, cityID, ruleID)
		if err != nil {
			return out, err
		}
		settled, err := r.At(at)
		if err != nil {
			return out, err
		}
		out.Economy = &settled
		for _, p := range sites {
			out.Buildings = append(out.Buildings, p.Building)
		}
	} else {
		r, err := models.LoadResources(ctx, tx, cityID)
		if err != nil {
			return out, err
		}
		out.Resources, err = r.At(at)
		if err != nil {
			return out, err
		}
		rows, err := tx.QueryContext(ctx, `SELECT cb.id,b.code,cb.level FROM city_building cb JOIN cfg_building b ON b.id=cb.building_type_id WHERE cb.city_id=? AND b.ruleset_id=? AND (b.faction_id IS NULL OR b.faction_id=?) ORDER BY cb.slot_no`, cityID, ruleID, faction)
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
	}
	rows, err := tx.QueryContext(ctx, `SELECT o.id,o.building_id,o.target_level,o.status,o.start_at,o.finish_at
 FROM game_order o JOIN city_building cb ON cb.id=o.building_id AND cb.city_id=o.city_id
 WHERE o.city_id=? AND o.world_id=? AND o.queue_type=1 ORDER BY o.id`, cityID, worldID)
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
