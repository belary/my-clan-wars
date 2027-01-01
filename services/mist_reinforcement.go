package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
)

const (
	reinforcementCommand = 9
	reinforcementStay    = 2 * time.Hour
)

type ReinforcementCommand struct {
	Request  string `json:"request_id"`
	Action   string `json:"action"`
	Alliance int64  `json:"alliance_id,string"`
	Peer     int64  `json:"peer_city_id,string"`
	Team     int64  `json:"team_id,string"`
	Code     string `json:"troop_code"`
	Quantity int64  `json:"quantity,string"`
	Quote    string `json:"quote"`
	Defense  int64  `json:"defense_version,string,omitempty"`
}

type ReinforcementQuote struct {
	Peer       AllianceCity `json:"peer"`
	Code       string       `json:"troop_code"`
	Quantity   int64        `json:"quantity,string"`
	Remaining  int64        `json:"remaining,string"`
	Seconds    int64        `json:"seconds,string"`
	Food       int64        `json:"food_per_hour,string"`
	Arrival    time.Time    `json:"arrival_at"`
	Leave      time.Time    `json:"leave_at"`
	Return     time.Time    `json:"return_at"`
	Version    string       `json:"quote"`
	DefenseDue *time.Time   `json:"defense_due_at,omitempty"`
	Coverage   string       `json:"coverage,omitempty"`
	occupation sql.NullInt64
}

type ReinforcementBattle struct {
	Time      time.Time `json:"battle_at"`
	Loss      int64     `json:"loss,string"`
	Remaining int64     `json:"remaining,string"`
}

type ReinforcementTeam struct {
	ID                         int64                 `json:"id,string"`
	Alliance                   int64                 `json:"alliance_id,string"`
	Source                     int64                 `json:"source_city_id,string"`
	Target                     int64                 `json:"target_city_id,string"`
	Troop                      int64                 `json:"-"`
	Code                       string                `json:"troop_code"`
	Upkeep                     int64                 `json:"-"`
	Food                       int64                 `json:"food_per_hour,string"`
	Initial                    int64                 `json:"initial,string"`
	Quantity                   int64                 `json:"remaining,string"`
	Depart                     time.Time             `json:"departure_at"`
	Arrival                    time.Time             `json:"arrival_at"`
	Leave                      time.Time             `json:"leave_at"`
	Return                     time.Time             `json:"return_at"`
	Settled                    sql.NullTime          `json:"-"`
	Status                     string                `json:"status"`
	Battles                    []ReinforcementBattle `json:"battles,omitempty"`
	TargetName                 string                `json:"target_name,omitempty"`
	SentByMe                   bool                  `json:"sent_by_me,omitempty"`
	TargetChanged              bool                  `json:"target_changed,omitempty"`
	occupation                 sql.NullInt64
	sourceMember, targetMember int64
}

const reinforcementSelect = `SELECT r.id,r.alliance_id,r.source_city_id,r.target_city_id,r.source_member_id,r.target_member_id,
 r.troop_type_id,t.code,r.upkeep,r.initial_quantity,r.quantity,r.departure_at,r.arrival_at,r.leave_at,r.return_at,r.settled_at,
 r.target_occupation_report_id, c.name, r.target_occupation_report_id IS NOT NULL AND r.target_occupation_report_id<>c.occupation_report_id
 FROM city_reinforcement r JOIN cfg_troop t ON t.id=r.troop_type_id
 JOIN city c ON c.world_id=r.world_id AND c.id=r.target_city_id WHERE r.world_id=?`

func (r *ReinforcementTeam) scan(row interface{ Scan(...any) error }) error {
	return row.Scan(&r.ID, &r.Alliance, &r.Source, &r.Target, &r.sourceMember, &r.targetMember, &r.Troop, &r.Code, &r.Upkeep,
		&r.Initial, &r.Quantity, &r.Depart, &r.Arrival, &r.Leave, &r.Return, &r.Settled, &r.occupation, &r.TargetName, &r.TargetChanged)
}

func (r *ReinforcementTeam) statusAt(at time.Time) {
	r.Food = r.Initial * r.Upkeep
	switch {
	case r.Settled.Valid:
		r.Status = "settled"
		r.Food = 0
	case r.TargetChanged:
		r.Status = "target_occupied"
	case at.Before(r.Arrival):
		r.Status = "outbound"
	case !at.Before(r.Leave):
		r.Status = "returning"
	case r.Quantity == 0:
		r.Status = "wiped"
	default:
		r.Status = "stationed"
	}
}

func (s *GameService) Reinforcements(ctx context.Context, t TrainingTarget) ([]ReinforcementTeam, error) {
	out := []ReinforcementTeam{}
	if t.check() != nil {
		return out, ErrInvalid
	}
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	member, _, err := authorize(ctx, tx, t.World, t.Player, t.City)
	if err != nil {
		return nil, err
	}
	now, err := s.businessTime(ctx, tx)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, reinforcementSelect+` AND (r.source_member_id=? OR r.target_member_id=?)
 ORDER BY r.settled_at IS NULL DESC,r.id DESC LIMIT 12`, t.World, member, member)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r ReinforcementTeam
		if err = r.scan(rows); err != nil {
			return nil, err
		}
		r.statusAt(now)
		r.SentByMe = r.sourceMember == member
		out = append(out, r)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for i := range out {
		if !out[i].SentByMe {
			continue
		}
		out[i].Battles, err = reinforcementBattles(ctx, tx, t.World, out[i])
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func reinforcementBattles(ctx context.Context, tx *sql.Tx, world int64, r ReinforcementTeam) ([]ReinforcementBattle, error) {
	rows, err := tx.QueryContext(ctx, `SELECT battle_at,defender_snapshot FROM battle_report
 WHERE world_id=? AND reinforcement_id=? AND defender_city_id=? ORDER BY battle_at DESC,id DESC LIMIT 12`, world, r.ID, r.Target)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ReinforcementBattle
	for rows.Next() {
		var summary ReinforcementBattle
		var raw []byte
		if err = rows.Scan(&summary.Time, &raw); err != nil {
			return nil, err
		}
		var defender battleDefenderSnapshot
		if err = json.Unmarshal(raw, &defender); err != nil {
			return nil, err
		}
		if defender.Aid == nil || defender.Aid.Team != r.ID {
			return nil, fmt.Errorf("invalid reinforcement battle summary")
		}
		summary.Loss = defender.Aid.Loss
		summary.Remaining = defender.Aid.Quantity - defender.Aid.Loss
		out = append(out, summary)
	}
	return out, rows.Err()
}

func (s *GameService) PreviewReinforcement(ctx context.Context, t TrainingTarget, c ReinforcementCommand) (ReinforcementQuote, error) {
	if !validReinforcement(t, c) {
		return ReinforcementQuote{}, ErrInvalid
	}
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return ReinforcementQuote{}, err
	}
	defer tx.Rollback()
	var row citystate.Record
	var clock time.Time
	var global sql.NullTime
	err = tx.QueryRowContext(ctx, stateReadSQL, t.World, MistRuleset, t.City, t.World, t.Player).Scan(append([]any{&clock, &global}, row.Dest()...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return ReinforcementQuote{}, ErrForbidden
	}
	if err != nil {
		return ReinforcementQuote{}, err
	}
	if err = row.Decode(); err != nil {
		return ReinforcementQuote{}, err
	}
	now, err := s.businessTime(ctx, tx)
	if err != nil {
		return ReinforcementQuote{}, err
	}
	now = now.Truncate(time.Second)
	w, err := loadMarchWorld(ctx, tx, MarchTarget(t))
	if err != nil {
		return ReinforcementQuote{}, err
	}
	w.Through = sql.NullTime{Time: row.Economy.SettledAt, Valid: true}
	if err = w.commandAt(now); err != nil {
		return ReinforcementQuote{}, err
	}
	if global.Valid && !global.Time.After(now) || row.Due.Valid && !row.Due.Time.After(now) {
		return ReinforcementQuote{}, ErrBacklog
	}
	h, err := head(ctx, tx, t.World, c.Peer, w.Code)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return ReinforcementQuote{}, err
	}
	if err == nil && !h.Due.After(now) {
		return ReinforcementQuote{}, ErrBacklog
	}
	quote, _, _, err := reinforcementPlan(ctx, tx, t, row.State, w, c, now)
	return quote, err
}

func validReinforcement(t TrainingTarget, c ReinforcementCommand) bool {
	return t.check() == nil && c.Peer > 0 && c.Peer != t.City && c.Alliance > 0 &&
		(c.Action == "send" && c.Team == 0 && validTrainingCode(c.Code) && c.Quantity > 0 && c.Defense >= 0 ||
			c.Action == "recall" && c.Team > 0 && c.Code == "" && c.Quantity == 0 && c.Quote == "" && c.Defense == 0)
}

const reinforcementCitySelect = `SELECT c.id,c.name,t.x,t.y,c.world_player_id,IF(c.is_capital,NULL,c.occupation_report_id)
 FROM city c JOIN world_player wp ON wp.id=c.world_player_id AND wp.world_id=c.world_id AND wp.status=1
 JOIN player p ON p.id=wp.player_id AND p.status=1 JOIN map_tile t ON t.world_id=c.world_id AND t.id=c.tile_id
 WHERE c.world_id=? AND c.status=1 AND (c.is_capital OR EXISTS(
 SELECT 1 FROM mist_strategic_city sc WHERE sc.world_id=c.world_id AND sc.city_id=c.id))`

func reinforcementTargets(ctx context.Context, tx *sql.Tx, world, partner int64) ([]AllianceCity, error) {
	rows, err := tx.QueryContext(ctx, reinforcementCitySelect+` AND wp.id=? ORDER BY c.is_capital DESC,c.id`, world, partner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AllianceCity
	for rows.Next() {
		var city AllianceCity
		var member int64
		var occupation sql.NullInt64
		if err = rows.Scan(&city.City, &city.Name, &city.X, &city.Y, &member, &occupation); err != nil {
			return nil, err
		}
		city.Strategic = occupation.Valid
		out = append(out, city)
	}
	return out, rows.Err()
}

func reinforcementPlan(ctx context.Context, tx *sql.Tx, t TrainingTarget, state citystate.State, w world, c ReinforcementCommand, at time.Time) (ReinforcementQuote, models.GarrisonTroop, int64, error) {
	var q ReinforcementQuote
	var troop models.GarrisonTroop
	var mate int64
	err := tx.QueryRowContext(ctx, reinforcementCitySelect+` AND c.id=? AND wp.faction_id=? AND wp.ruleset_id=? AND wp.id<>? AND EXISTS(
 SELECT 1 FROM alliance_member a JOIN alliance_member b ON b.world_id=a.world_id AND b.alliance_id=a.alliance_id
 JOIN alliance l ON l.id=a.alliance_id AND l.world_id=a.world_id AND l.status=1
 WHERE a.world_id=c.world_id AND a.world_player_id=? AND a.alliance_id=? AND b.world_player_id=wp.id)`,
		t.World, c.Peer, state.Faction, state.Rule, state.Member, state.Member, c.Alliance).Scan(&q.Peer.City, &q.Peer.Name, &q.Peer.X, &q.Peer.Y, &mate, &q.occupation)
	if errors.Is(err, sql.ErrNoRows) {
		return q, troop, 0, ErrForbidden
	}
	if err != nil {
		return q, troop, 0, err
	}
	var busy bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM city_reinforcement
 WHERE world_id=? AND active_alliance_id=?)`, t.World, c.Alliance).Scan(&busy)
	if err != nil {
		return q, troop, 0, err
	}
	if busy {
		return q, troop, 0, ErrConflict
	}
	own, _, err := loadMarchCity(ctx, tx, t.World, t.City, 0, 0)
	if err != nil {
		return q, troop, 0, err
	}
	var capital bool
	if err = tx.QueryRowContext(ctx, "SELECT is_capital FROM city WHERE world_id=? AND id=?", t.World, t.City).Scan(&capital); err != nil {
		return q, troop, 0, err
	}
	if !own.Active || own.Player != t.Player || !capital {
		return q, troop, 0, ErrForbidden
	}
	cutoff := at.Add(-24 * time.Hour)
	var first, second bool
	if err = tx.QueryRowContext(ctx, "SELECT "+protectedCapital+","+protectedCapital, cutoff, t.World, t.City, cutoff, t.World, c.Peer).Scan(&first, &second); err != nil {
		return q, troop, 0, err
	}
	if first || second {
		return q, troop, 0, ErrMarchProtected
	}
	rally := false
	for _, b := range state.Buildings {
		if b.Code == "rally" && b.Level > 0 {
			rally = true
			break
		}
	}
	if !rally {
		return q, troop, 0, ErrPrerequisite
	}
	var speed int64
	err = tx.QueryRowContext(ctx, `SELECT t.id,t.code,ct.quantity,t.upkeep_crop_per_hour,CAST(t.speed_tiles_per_hour*1000 AS UNSIGNED)
 FROM city_troop ct JOIN cfg_troop t ON t.id=ct.troop_type_id
 WHERE ct.city_id=? AND t.code=? AND t.ruleset_id=? AND t.faction_id=? AND t.unit_class IN (1,3)`,
		t.City, c.Code, state.Rule, state.Faction).Scan(&troop.Troop, &troop.Code, &troop.Quantity, &troop.Upkeep, &speed)
	if errors.Is(err, sql.ErrNoRows) {
		return q, troop, 0, ErrMarchTroops
	}
	if err != nil {
		return q, troop, 0, err
	}
	if c.Quantity > troop.Quantity {
		return q, troop, 0, ErrMarchTroops
	}
	matched := false
	for _, g := range state.Garrison {
		if g == troop {
			matched = true
			break
		}
	}
	if !matched || troop.Upkeep <= 0 || c.Quantity > math.MaxInt64/troop.Upkeep {
		return q, troop, 0, ErrInvalid
	}
	q.Seconds, err = mistMarchSeconds(own.X, own.Y, q.Peer.X, q.Peer.Y, speed)
	if err != nil {
		return q, troop, 0, err
	}
	q.Code, q.Quantity, q.Remaining, q.Food = troop.Code, c.Quantity, troop.Quantity-c.Quantity, c.Quantity*troop.Upkeep
	q.Arrival = at.Add(time.Duration(q.Seconds) * time.Second)
	q.Leave = q.Arrival.Add(reinforcementStay)
	q.Return = q.Leave.Add(time.Duration(q.Seconds) * time.Second)
	if q.Return.Year() > 9999 || w.End.Valid && !q.Return.Before(w.End.Time) {
		return q, troop, 0, ErrUnavailable
	}
	if c.Defense != 0 {
		var due time.Time
		err = tx.QueryRowContext(ctx, `SELECT r.due_at`+activeDefenseRequest+` AND r.target_city_id=? AND r.command_id=?
 AND r.owner_member_id=? AND r.helper_member_id=?`, t.World, c.Alliance, at, c.Peer, c.Defense, mate, state.Member).Scan(&due)
		if errors.Is(err, sql.ErrNoRows) {
			return q, troop, 0, ErrQuoteChanged
		}
		if err != nil {
			return q, troop, 0, err
		}
		q.DefenseDue = &due
		q.Coverage = defenseCoverage(due, q.Arrival, q.Leave)
		if q.Coverage != "covered" {
			return q, troop, mate, nil
		}
	}
	var targetMember int64
	var occupation *int64
	if q.occupation.Valid {
		targetMember, occupation = mate, &q.occupation.Int64
	}
	hash, err := commandKey("reinforcement", struct {
		World, Alliance, Source, Peer, Troop, Quantity, Remaining, Seconds, Food int64
		TargetMember                                                             int64  `json:",omitempty"`
		Occupation                                                               *int64 `json:",omitempty"`
		Defense                                                                  int64  `json:",omitempty"`
	}{t.World, c.Alliance, t.City, c.Peer, troop.Troop, c.Quantity, q.Remaining, q.Seconds, q.Food, targetMember, occupation, c.Defense})
	q.Version = hash.hash
	return q, troop, mate, err
}

func (s *GameService) ChangeReinforcement(ctx context.Context, t TrainingTarget, c ReinforcementCommand) (ReinforcementTeam, error) {
	var out ReinforcementTeam
	if !validReinforcement(t, c) || !validRequestID(c.Request) || c.Action == "send" && !validRequestID(c.Quote) {
		return out, ErrInvalid
	}
	err := s.allianceWrite(ctx, t, c.Peer, reinforcementCommand, c.Request, c, &out, func(ctx context.Context, tx *sql.Tx, w world, a, b citystate.State, at time.Time, command int64) error {
		var err error
		if c.Action == "recall" {
			out, err = recallReinforcement(ctx, tx, c, a, b, t.City, at)
			return err
		}
		if _, err = loadMarchWorld(ctx, tx, MarchTarget(t)); err != nil {
			return err
		}
		q, troop, mate, err := reinforcementPlan(ctx, tx, t, a, w, c, at)
		if err != nil {
			return err
		}
		if q.Coverage != "" && q.Coverage != "covered" {
			return ErrDefenseWindow
		}
		if q.Version != c.Quote || mate != b.Member {
			return ErrQuoteChanged
		}
		out, err = sendReinforcement(ctx, tx, c, q, troop, a, b, t.City, command, at)
		return err
	})
	return out, err
}

func sendReinforcement(ctx context.Context, tx *sql.Tx, c ReinforcementCommand, q ReinforcementQuote, troop models.GarrisonTroop, a, b citystate.State, city, command int64, at time.Time) (ReinforcementTeam, error) {
	r := ReinforcementTeam{Alliance: c.Alliance, Source: city, Target: c.Peer, Code: troop.Code, Troop: troop.Troop, Upkeep: troop.Upkeep,
		Initial: c.Quantity, Quantity: c.Quantity, Depart: at, Arrival: q.Arrival, Leave: q.Leave, Return: q.Return,
		sourceMember: a.Member, targetMember: b.Member, occupation: q.occupation, TargetName: q.Peer.Name, SentByMe: true}
	row, err := tx.ExecContext(ctx, `INSERT INTO city_reinforcement(world_id,alliance_id,source_city_id,target_city_id,source_member_id,target_member_id,
 troop_type_id,upkeep,initial_quantity,quantity,departure_at,arrival_at,leave_at,return_at,target_occupation_report_id) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		a.World, r.Alliance, r.Source, r.Target, r.sourceMember, r.targetMember, r.Troop, r.Upkeep, r.Initial, r.Quantity, r.Depart, r.Arrival, r.Leave, r.Return, r.occupation)
	if err != nil {
		return r, allianceUniqueError(err)
	}
	r.ID, err = row.LastInsertId()
	if err != nil {
		return r, err
	}
	if err = changeDefenderTroops(ctx, tx, city, troop, q.Remaining); err != nil {
		return r, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO world_event(world_id,city_id,peer_city_id,event_type,subject_type,subject_id,due_at,priority,publish_after)
 VALUES(?,?,?,6,3,?,?,30,UTC_TIMESTAMP(3))`, a.World, city, c.Peer, r.ID, r.Return); err != nil {
		return r, err
	}
	stock, err := a.Economy.At(at)
	if err != nil {
		return r, err
	}
	if err = models.MistLedger(ctx, tx, a.World, city, 1, command, 1, 1, a.Economy.Balance, stock.Balance, at); err != nil {
		return r, err
	}
	next, err := citystate.Derive(ctx, tx, city, stock)
	if err != nil {
		return r, err
	}
	if next.Economy.Rate != a.Economy.Rate {
		return r, fmt.Errorf("reinforcement departure changed upkeep")
	}
	next.Revision = a.Revision
	if err = next.Save(ctx, tx, city, false); err != nil {
		return r, err
	}
	r.statusAt(at)
	return r, b.Save(ctx, tx, c.Peer, false)
}

func changeDefenderTroops(ctx context.Context, tx *sql.Tx, city int64, troop models.GarrisonTroop, remaining int64) error {
	if remaining == troop.Quantity {
		return nil
	}
	var row sql.Result
	var err error
	if remaining == 0 {
		row, err = tx.ExecContext(ctx, "DELETE FROM city_troop WHERE city_id=? AND troop_type_id=? AND quantity=?", city, troop.Troop, troop.Quantity)
	} else {
		row, err = tx.ExecContext(ctx, "UPDATE city_troop SET quantity=? WHERE city_id=? AND troop_type_id=? AND quantity=?", remaining, city, troop.Troop, troop.Quantity)
	}
	if err != nil {
		return err
	}
	if n, err := row.RowsAffected(); err != nil || n != 1 {
		return errors.Join(err, fmt.Errorf("garrison quantity changed"))
	}
	return nil
}

func recallReinforcement(ctx context.Context, tx *sql.Tx, c ReinforcementCommand, a, b citystate.State, city int64, at time.Time) (ReinforcementTeam, error) {
	var r ReinforcementTeam
	err := r.scan(tx.QueryRowContext(ctx, reinforcementSelect+" AND r.id=? AND r.settled_at IS NULL FOR UPDATE OF r", a.World, c.Team))
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrConflict
	}
	if err != nil {
		return r, err
	}
	pair := r.Source == city && r.Target == c.Peer && r.sourceMember == a.Member && r.targetMember == b.Member ||
		r.Source == c.Peer && r.Target == city && r.sourceMember == b.Member && r.targetMember == a.Member
	if !pair || r.Alliance != c.Alliance || r.TargetChanged {
		return r, ErrForbidden
	}
	if at.Before(r.Arrival) || !at.Before(r.Leave) {
		return r, ErrConflict
	}
	ret := at.Add(r.Arrival.Sub(r.Depart))
	updated, err := tx.ExecContext(ctx, `UPDATE world_event SET due_at=?,publish_after=UTC_TIMESTAMP(3),published_at=NULL,
 publish_attempts=publish_attempts+1 WHERE world_id=? AND city_id=? AND peer_city_id=? AND event_type=6
 AND subject_type=3 AND subject_id=? AND status=0 AND due_at=? AND retry_after IS NULL`,
		ret, a.World, r.Source, r.Target, r.ID, r.Return)
	if err != nil {
		return r, err
	}
	if n, err := updated.RowsAffected(); err != nil || n != 1 {
		return r, errors.Join(err, ErrConflict)
	}
	if _, err = tx.ExecContext(ctx, "UPDATE city_reinforcement SET leave_at=?,return_at=? WHERE id=?", at, ret, r.ID); err != nil {
		return r, err
	}
	r.Leave, r.Return = at, ret
	r.statusAt(at)
	if err = a.Save(ctx, tx, city, false); err != nil {
		return r, err
	}
	return r, b.Save(ctx, tx, c.Peer, false)
}

func completeReinforcementReturn(ctx context.Context, tx *sql.Tx, e event, a, b citystate.State, now time.Time) error {
	var r ReinforcementTeam
	err := r.scan(tx.QueryRowContext(ctx, reinforcementSelect+" AND r.id=? AND r.settled_at IS NULL FOR UPDATE OF r", a.World, e.Subject))
	if err != nil {
		return err
	}
	if e.SubjectType != 3 || e.Priority != 30 || r.Source != e.City || r.Target != e.Peer || r.sourceMember != a.Member ||
		!r.TargetChanged && r.targetMember != b.Member || !e.Due.Equal(r.Return) || r.Return.Sub(r.Leave) != r.Arrival.Sub(r.Depart) ||
		now.Before(e.Due) || a.ReinforcementUpkeep != r.Upkeep*r.Initial {
		return fmt.Errorf("invalid reinforcement return")
	}
	first, second, err := allianceMembers(ctx, tx, a.World, r.sourceMember, r.targetMember)
	if err != nil {
		return err
	}
	if first != r.Alliance || second != r.Alliance || !r.TargetChanged && a.Faction != b.Faction || a.Rule != b.Rule {
		return fmt.Errorf("invalid reinforcement alliance")
	}
	var troopOK bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM cfg_troop WHERE id=? AND ruleset_id=? AND faction_id=? AND upkeep_crop_per_hour=?)`, r.Troop, a.Rule, a.Faction, r.Upkeep).Scan(&troopOK); err != nil {
		return err
	}
	if !troopOK {
		return fmt.Errorf("invalid reinforcement troop")
	}
	if r.Quantity > 0 {
		if _, err = tx.ExecContext(ctx, `INSERT INTO city_troop(city_id,troop_type_id,quantity) VALUES(?,?,?) AS incoming
 ON DUPLICATE KEY UPDATE quantity=city_troop.quantity+incoming.quantity`, e.City, r.Troop, r.Quantity); err != nil {
			return err
		}
	}
	stock, err := a.Economy.At(e.Due)
	if err != nil {
		return err
	}
	if err = models.MistLedger(ctx, tx, a.World, e.City, 2, e.ID, 1, 1, a.Economy.Balance, stock.Balance, e.Due); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE city_reinforcement SET settled_at=? WHERE id=?", e.Due, r.ID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE world_event SET status=1,processed_at=?,retry_after=NULL,last_error='' WHERE id=?", now, e.ID); err != nil {
		return err
	}
	next, err := citystate.Derive(ctx, tx, e.City, stock)
	if err != nil {
		return err
	}
	next.Revision = a.Revision
	if got, want := next.Economy.Rate.Crop, a.Economy.Rate.Crop+(r.Initial-r.Quantity)*r.Upkeep; got != want {
		return fmt.Errorf("reinforcement return crop rate %d want %d", got, want)
	}
	if err = next.Save(ctx, tx, e.City, false); err != nil {
		return err
	}
	return b.Save(ctx, tx, e.Peer, false)
}
