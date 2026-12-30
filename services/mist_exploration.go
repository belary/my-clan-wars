package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"my-clan-wars/models"
)

const (
	explorationTime          = 30 * time.Minute
	explorationStartCommand  = 5
	explorationChoiceCommand = 6
	explorationRewardReason  = 6
	ghostMerchant            = "ghost_merchant"
)

var (
	ErrExplorationUsed     = errors.New("exploration opportunity already used")
	ErrExplorationTarget   = errors.New("exploration signal unavailable")
	ErrExplorationNotReady = errors.New("exploration is still underway")
	ErrExplorationResolved = errors.New("exploration already resolved")
)

type ExplorationView struct {
	Status     string             `json:"status"`
	ServerTime time.Time          `json:"server_time"`
	X          *int               `json:"x,omitempty"`
	Y          *int               `json:"y,omitempty"`
	ID         int64              `json:"id,string,omitempty"`
	ReadyAt    *time.Time         `json:"ready_at,omitempty"`
	Discovery  string             `json:"discovery,omitempty"`
	Reward     *models.Goods      `json:"reward,omitempty"`
	Result     *ExplorationResult `json:"result,omitempty"`
	CanAct     bool               `json:"can_act,omitempty"`
}

type ExplorationResult struct {
	Choice     string       `json:"choice"`
	ResolvedAt time.Time    `json:"resolved_at"`
	Received   models.Goods `json:"received"`
	Overflow   models.Goods `json:"overflow"`
}

type explorationRecord struct {
	id, city  int64
	x, y      int
	readyAt   time.Time
	discovery string
	reward    models.Goods
	result    *ExplorationResult
}

func readExploration(ctx context.Context, tx *sql.Tx, world, member int64, lock bool) (explorationRecord, error) {
	query := `SELECT id,city_id,x,y,ready_at,discovery,reward_wood,reward_crop,result
 FROM mist_exploration WHERE world_id=? AND world_player_id=?`
	if lock {
		query += " FOR UPDATE"
	}
	var r explorationRecord
	var raw []byte
	err := tx.QueryRowContext(ctx, query, world, member).Scan(&r.id, &r.city, &r.x, &r.y, &r.readyAt, &r.discovery, &r.reward.Wood, &r.reward.Crop, &raw)
	if err != nil {
		return r, err
	}
	if len(raw) != 0 {
		r.result = new(ExplorationResult)
		err = decode(raw, r.result)
	}
	return r, err
}

func explorationSignal(ctx context.Context, tx *sql.Tx, world int64, x, y int) (id int64, targetX, targetY int, err error) {
	// 16*dx²+64*dy² > 1024 is the existing 8x4 ellipse expressed exactly.
	err = tx.QueryRowContext(ctx, `SELECT t.id,t.x,t.y FROM map_tile t
 WHERE t.world_id=? AND t.x BETWEEN ? AND ? AND t.y BETWEEN ? AND ?
 AND t.resource_bonus->>'$.kind'='sea'
 AND 16*POWER(CAST(t.x AS SIGNED)-?,2)+64*POWER(CAST(t.y AS SIGNED)-?,2)>1024
 AND NOT EXISTS (SELECT 1 FROM city c WHERE c.world_id=t.world_id AND c.tile_id=t.id)
 ORDER BY 16*POWER(CAST(t.x AS SIGNED)-?,2)+64*POWER(CAST(t.y AS SIGNED)-?,2), t.id LIMIT 1`,
		world, max(0, x-10), x+10, max(0, y-6), y+6, x, y, x, y).Scan(&id, &targetX, &targetY)
	return
}

func explorationHome(ctx context.Context, tx *sql.Tx, t TrainingTarget, member int64) (x, y int, err error) {
	err = tx.QueryRowContext(ctx, `SELECT mt.x,mt.y FROM city c
 JOIN map_tile mt ON mt.id=c.tile_id AND mt.world_id=c.world_id
 WHERE c.id=? AND c.world_id=? AND c.world_player_id=? AND c.is_capital=1 AND c.status=1`,
		t.City, t.World, member).Scan(&x, &y)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrForbidden
	}
	return
}

func explorationView(ctx context.Context, tx *sql.Tx, world, member, city int64, x, y int, at time.Time, open, canStart bool) (ExplorationView, error) {
	v := ExplorationView{Status: "unavailable", ServerTime: at}
	r, err := readExploration(ctx, tx, world, member, false)
	if errors.Is(err, sql.ErrNoRows) {
		if !canStart {
			return v, nil
		}
		_, targetX, targetY, err := explorationSignal(ctx, tx, world, x, y)
		if errors.Is(err, sql.ErrNoRows) {
			return v, nil
		}
		if err == nil {
			v.Status, v.X, v.Y, v.CanAct = "available", &targetX, &targetY, true
		}
		return v, err
	}
	if err != nil {
		return v, err
	}
	if r.city != city {
		return v, nil
	}
	v.Status, v.ID, v.X, v.Y, v.ReadyAt = "outbound", r.id, &r.x, &r.y, &r.readyAt
	if r.result != nil {
		v.Status = "left"
		if r.result.Choice == "recover" {
			v.Status = "recovered"
		}
		v.Discovery, v.Result = r.discovery, r.result
	} else if !at.Before(r.readyAt) {
		v.Status, v.Discovery, v.Reward, v.CanAct = "discovered", r.discovery, &r.reward, open
	}
	return v, nil
}

func explorationOpen(start time.Time, end sql.NullTime, status int, at time.Time) (open, canStart bool) {
	open = status == 1 && !at.Before(start) && (!end.Valid || at.Before(end.Time))
	canStart = open && (!end.Valid || at.Add(explorationTime).Before(end.Time))
	return
}

func (s *GameService) Exploration(ctx context.Context, t TrainingTarget) (ExplorationView, error) {
	var out ExplorationView
	if t.check() != nil {
		return out, ErrInvalid
	}
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	member, _, err := authorize(ctx, tx, t.World, t.Player, t.City)
	if err != nil {
		return out, err
	}
	x, y, err := explorationHome(ctx, tx, t, member)
	if err != nil {
		return out, err
	}
	var start time.Time
	var end sql.NullTime
	var status int
	var code string
	err = tx.QueryRowContext(ctx, `SELECT w.start_at,w.end_at,w.status,r.code FROM game_world w JOIN cfg_ruleset r ON r.id=w.ruleset_id WHERE w.id=?`, t.World).Scan(&start, &end, &status, &code)
	if err != nil {
		return out, err
	}
	if code != MistRuleset {
		return out, ErrInvalid
	}
	at, err := s.businessTime(ctx, tx)
	if err != nil {
		return out, err
	}
	at = at.Truncate(time.Second)
	open, canStart := explorationOpen(start, end, status, at)
	return explorationView(ctx, tx, t.World, member, t.City, x, y, at, open, canStart)
}

type ExplorationDeparture struct {
	ID      int64     `json:"id,string"`
	X       int       `json:"x"`
	Y       int       `json:"y"`
	ReadyAt time.Time `json:"ready_at"`
}

func (s *GameService) StartExploration(ctx context.Context, t TrainingTarget, request string, x, y int) (ExplorationDeparture, error) {
	var out ExplorationDeparture
	if t.check() != nil || !validRequestID(request) || x < 0 || x >= 128 || y < 0 || y >= 128 {
		return out, ErrInvalid
	}
	key, err := commandKey(request, struct {
		World, City int64
		X, Y        int
	}{t.World, t.City, x, y})
	if err != nil {
		return out, err
	}
	err = s.explorationCommand(ctx, t, key, explorationStartCommand, &out, func(tx *sql.Tx, w world, at time.Time) (int64, error) {
		_, canStart := explorationOpen(w.Start, w.End, w.Status, at)
		if !canStart {
			return 0, ErrUnavailable
		}
		_, err := readExploration(ctx, tx, t.World, w.State.Member, false)
		if err == nil {
			return 0, ErrExplorationUsed
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
		hx, hy, err := explorationHome(ctx, tx, t, w.State.Member)
		if err != nil {
			return 0, err
		}
		tile, txX, txY, err := explorationSignal(ctx, tx, t.World, hx, hy)
		if errors.Is(err, sql.ErrNoRows) || err == nil && (txX != x || txY != y) {
			return 0, ErrExplorationTarget
		}
		if err != nil {
			return 0, err
		}
		ready := at.Add(explorationTime)
		created, err := tx.ExecContext(ctx, `INSERT INTO mist_exploration
 (world_id,world_player_id,city_id,tile_id,x,y,departed_at,ready_at,discovery,reward_wood,reward_crop)
 VALUES(?,?,?,?,?,?,?,?,?,?,?)`, t.World, w.State.Member, t.City, tile, x, y, at, ready, ghostMerchant, 40*models.Unit, 30*models.Unit)
		if err != nil {
			return 0, err
		}
		id, err := created.LastInsertId()
		out = ExplorationDeparture{ID: id, X: x, Y: y, ReadyAt: ready}
		return 0, err
	})
	if err != nil {
		return ExplorationDeparture{}, err
	}
	return out, nil
}

func (s *GameService) ChooseExploration(ctx context.Context, t TrainingTarget, request string, id int64, choice string) (ExplorationResult, error) {
	var out ExplorationResult
	if t.check() != nil || !validRequestID(request) || id <= 0 || (choice != "recover" && choice != "leave") {
		return out, ErrInvalid
	}
	key, err := commandKey(request, struct {
		World, City, Discovery int64
		Choice                 string
	}{t.World, t.City, id, choice})
	if err != nil {
		return out, err
	}
	err = s.explorationCommand(ctx, t, key, explorationChoiceCommand, &out, func(tx *sql.Tx, w world, at time.Time) (int64, error) {
		r, err := readExploration(ctx, tx, t.World, w.State.Member, true)
		if errors.Is(err, sql.ErrNoRows) || err == nil && (r.id != id || r.city != t.City) {
			return 0, ErrPrivateMissing
		}
		if err != nil {
			return 0, err
		}
		if at.Before(r.readyAt) {
			return 0, ErrExplorationNotReady
		}
		if r.result != nil {
			return 0, ErrExplorationResolved
		}
		out = ExplorationResult{Choice: choice, ResolvedAt: at}
		var requestID int64
		if choice == "recover" {
			requestID, err = creditExploration(ctx, tx, t, key, w, r.reward, &out)
			if err != nil {
				return 0, err
			}
		}
		raw, err := json.Marshal(out)
		if err != nil {
			return 0, err
		}
		_, err = tx.ExecContext(ctx, "UPDATE mist_exploration SET choice=?,resolved_at=?,result=? WHERE id=?", choice, at, raw, id)
		return requestID, err
	})
	if err != nil {
		return ExplorationResult{}, err
	}
	return out, nil
}

func creditExploration(ctx context.Context, tx *sql.Tx, t TrainingTarget, key buildKey, w world, reward models.Goods, out *ExplorationResult) (int64, error) {
	at := out.ResolvedAt
	stock := w.State.Economy
	settled, err := stock.At(at)
	if err != nil {
		return 0, err
	}
	credited, err := returnMistLoot(stock, at, reward)
	if err != nil {
		return 0, err
	}
	command, err := tx.ExecContext(ctx, `INSERT INTO command_request
 (world_id,world_player_id,request_id,command_type,payload_hash,effective_at,result) VALUES(?,?,?,?,?,?,'{}')`,
		t.World, w.State.Member, key.id, explorationChoiceCommand, key.hash, at)
	if err != nil {
		return 0, commandInsertError(err)
	}
	requestID, err := command.LastInsertId()
	if err != nil {
		return 0, err
	}
	if err = models.MistLedger(ctx, tx, t.World, t.City, 1, requestID, 1, 1, stock.Balance, settled.Balance, at); err != nil {
		return 0, err
	}
	if err = models.MistLedger(ctx, tx, t.World, t.City, 1, requestID, 2, explorationRewardReason, settled.Balance, credited.Stock.Balance, at); err != nil {
		return 0, err
	}
	w.State.Economy = credited.Stock
	if err = w.State.Save(ctx, tx, t.City, false); err != nil {
		return 0, err
	}
	out.Received, out.Overflow = credited.Received, credited.Overflow
	return requestID, nil
}

// apply returns the reserved command ID when the choice needs a ledger source.
// Exploration admission has no resource writes and stores its final receipt directly.
func (s *GameService) explorationCommand(ctx context.Context, t TrainingTarget, key buildKey, kind int, out any,
	apply func(*sql.Tx, world, time.Time) (int64, error)) error {
	replay := func(tx *sql.Tx) (bool, error) {
		member, _, err := authorize(ctx, tx, t.World, t.Player, t.City)
		if err != nil {
			return false, err
		}
		var storedKind int
		var hash string
		var raw []byte
		err = tx.QueryRowContext(ctx, `SELECT command_type,payload_hash,result FROM command_request
 WHERE world_id=? AND world_player_id=? AND request_id=?`, t.World, member, key.id).Scan(&storedKind, &hash, &raw)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if storedKind != kind || hash != key.hash {
			return false, ErrConflict
		}
		return true, decode(raw, out)
	}
	err := s.mutate(ctx, t.World, t.City, replay, func(tx *sql.Tx, w world, at time.Time) error {
		id, err := apply(tx, w, at)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(out)
		if err != nil {
			return err
		}
		if id != 0 {
			_, err = tx.ExecContext(ctx, "UPDATE command_request SET result=? WHERE id=?", raw, id)
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO command_request
 (world_id,world_player_id,request_id,command_type,payload_hash,effective_at,result) VALUES(?,?,?,?,?,?,?)`,
			t.World, w.State.Member, key.id, kind, key.hash, at, raw)
		return commandInsertError(err)
	})
	if errors.Is(err, errCommandRace) {
		return s.readWinner(ctx, replay)
	}
	return err
}
