package services

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"my-clan-wars/internal/citystate"
)

const operationCommand = 15

type OperationCommand struct {
	Request        string    `json:"request_id"`
	Action         string    `json:"action"`
	Plan           int64     `json:"plan_id,string"`
	Alliance       int64     `json:"alliance_id,string"`
	Partner        int64     `json:"partner_id,string"`
	Target         int64     `json:"target_city_id,string"`
	Version        string    `json:"target_version"`
	OwnMode        string    `json:"own_mode"`
	PartnerMode    string    `json:"partner_mode"`
	OwnArrival     time.Time `json:"own_arrival"`
	PartnerArrival time.Time `json:"partner_arrival"`
}

type OperationTarget struct {
	AllianceCity
	Title             string     `json:"strategic_title,omitempty"`
	Lord              string     `json:"lord"`
	Siege             bool       `json:"siege"`
	ProtectedUntil    *time.Time `json:"siege_protected_until,omitempty"`
	Version           string     `json:"target_version,omitempty"`
	owner, occupation int64
}

type OperationWave struct {
	Member     int64            `json:"member_id,string"`
	Mode       string           `json:"mode"`
	Planned    time.Time        `json:"planned_arrival_at"`
	March      int64            `json:"march_id,string,omitempty"`
	Status     string           `json:"status"`
	Arrival    *time.Time       `json:"arrival_at,omitempty"`
	Departure  *time.Time       `json:"departure_at,omitempty"`
	Return     *time.Time       `json:"return_at,omitempty"`
	Source     AllianceCity     `json:"source"`
	Troops     []OperationTroop `json:"troops,omitempty"`
	Loss       int64            `json:"loss,string"`
	Result     int              `json:"result,omitempty"`
	Occupied   bool             `json:"occupied,omitempty"`
	Withdrawal string           `json:"withdrawal,omitempty"`
	Report     int64            `json:"own_report_id,string,omitempty"`
}

type OperationTroop struct {
	Code    string `json:"troop_code"`
	Initial int64  `json:"quantity,string"`
}

type OperationPlan struct {
	ID      int64           `json:"id,string"`
	Creator int64           `json:"creator_id,string"`
	Target  OperationTarget `json:"target"`
	Status  string          `json:"status"`
	Waves   []OperationWave `json:"waves"`
}

type OperationView struct {
	Now        time.Time       `json:"now"`
	Member     int64           `json:"member_id,string"`
	Alliance   int64           `json:"alliance_id,string,omitempty"`
	Partner    int64           `json:"partner_id,string,omitempty"`
	Plans      []OperationPlan `json:"plans"`
	AidTargets []AllianceCity  `json:"aid_targets,omitempty"`
}

func operationMembership(ctx context.Context, tx *sql.Tx, world, member int64) (alliance, partner int64, err error) {
	err = tx.QueryRowContext(ctx, `SELECT l.id, other.world_player_id
 FROM alliance_member m JOIN alliance l ON l.world_id=m.world_id AND l.id=m.alliance_id AND l.status=1
 JOIN alliance_member other ON other.world_id=l.world_id AND other.alliance_id=l.id AND other.world_player_id<>m.world_player_id
 WHERE m.world_id=? AND m.world_player_id=?`, world, member).Scan(&alliance, &partner)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return
}

const operationCity = `SELECT c.id,c.name,t.x,t.y,wp.lord_name,c.world_player_id,c.occupation_report_id
 FROM city c JOIN map_tile t ON t.id=c.tile_id AND t.world_id=c.world_id
 JOIN world_player wp ON wp.id=c.world_player_id AND wp.world_id=c.world_id AND wp.status=1
 JOIN player p ON p.id=wp.player_id AND p.status=1 WHERE c.world_id=? AND c.status=1`

func operationTarget(ctx context.Context, tx *sql.Tx, world, member, partner, city int64, x, y int) (OperationTarget, error) {
	var out OperationTarget
	err := tx.QueryRowContext(ctx, operationCity+` AND (c.id=? OR (?=0 AND t.x=? AND t.y=?))`, world, city, city, x, y).
		Scan(&out.City, &out.Name, &out.X, &out.Y, &out.Lord, &out.owner, &out.occupation)
	if errors.Is(err, sql.ErrNoRows) || err == nil && (out.owner == member || out.owner == partner) {
		return OperationTarget{}, ErrMarchTarget
	}
	if err != nil {
		return out, err
	}
	var season bool
	var slot int
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM mist_season WHERE world_id=?),
 COALESCE((SELECT slot FROM mist_strategic_city WHERE world_id=? AND city_id=?),0)`, world, world, out.City).Scan(&season, &slot); err != nil {
		return out, err
	}
	out.Title = operationStrategicTitle(slot)
	if !season || slot != 0 {
		var target int64
		if season {
			target = out.City
		}
		objective, err := loadSiegeObjective(ctx, tx, world, member, target)
		if err != nil {
			return out, err
		}
		if objective != nil && objective.ID == out.City {
			out.Siege = true
			out.ProtectedUntil = &objective.ProtectedUntil
		}
	}
	key, err := commandKey("", struct{ World, City, Owner, Occupation int64 }{world, out.City, out.owner, out.occupation})
	out.Version = key.hash
	return out, err
}

func operationStrategicTitle(slot int) string {
	if slot >= 1 && slot <= len(strategicCityNames) {
		return strategicCityNames[slot-1]
	}
	return ""
}

func (s *GameService) OperationTarget(ctx context.Context, t TrainingTarget, x, y int) (OperationTarget, error) {
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return OperationTarget{}, err
	}
	defer tx.Rollback()
	member, _, err := authorize(ctx, tx, t.World, t.Player, t.City)
	if err != nil {
		return OperationTarget{}, err
	}
	alliance, partner, err := operationMembership(ctx, tx, t.World, member)
	if err != nil {
		return OperationTarget{}, err
	}
	if alliance == 0 {
		return OperationTarget{}, ErrForbidden
	}
	return operationTarget(ctx, tx, t.World, member, partner, 0, x, y)
}

func validOperationMode(mode string) bool {
	return mode == modeAttack || mode == modeRaid || mode == modeSiege
}

func (s *GameService) ChangeOperation(ctx context.Context, t TrainingTarget, c OperationCommand) (OperationPlan, error) {
	var out OperationPlan
	if t.check() != nil || c.Alliance <= 0 || !validRequestID(c.Request) {
		return out, ErrInvalid
	}
	switch c.Action {
	case "create":
		if c.Plan != 0 || c.Target <= 0 || c.Target == t.City || c.Partner <= 0 || !validRequestID(c.Version) ||
			!validOperationMode(c.OwnMode) || !validOperationMode(c.PartnerMode) ||
			c.OwnArrival.Nanosecond() != 0 || c.PartnerArrival.Nanosecond() != 0 {
			return out, ErrInvalid
		}
		c.OwnArrival, c.PartnerArrival = c.OwnArrival.UTC(), c.PartnerArrival.UTC()
	case "cancel":
		if c.Plan <= 0 || c.Target != 0 || c.Partner != 0 || c.Version != "" || c.OwnMode != "" || c.PartnerMode != "" ||
			!c.OwnArrival.IsZero() || !c.PartnerArrival.IsZero() {
			return out, ErrInvalid
		}
	default:
		return out, ErrInvalid
	}
	err := s.allianceWrite(ctx, t, c.Target, operationCommand, c.Request, c, &out, func(ctx context.Context, tx *sql.Tx, w world, a, b citystate.State, at time.Time, _ int64) error {
		alliance, partner, err := operationMembership(ctx, tx, t.World, a.Member)
		if err != nil {
			return err
		}
		if alliance != c.Alliance {
			return ErrForbidden
		}
		if c.Action == "cancel" {
			row, err := tx.ExecContext(ctx, `UPDATE mist_operation_plan SET cancelled_at=?
 WHERE world_id=? AND alliance_id=? AND id=? AND creator_member_id=? AND cancelled_at IS NULL AND membership_ended_at IS NULL`, at, t.World, alliance, c.Plan, a.Member)
			if err != nil {
				return err
			}
			n, err := row.RowsAffected()
			if err != nil {
				return err
			}
			if n != 1 {
				return ErrConflict
			}
			out.ID, out.Status = c.Plan, "cancelled"
			return nil
		}
		if partner != c.Partner {
			return ErrForbidden
		}
		for _, planned := range []time.Time{c.OwnArrival, c.PartnerArrival} {
			if !planned.After(at) || planned.Year() > 9999 || w.End.Valid && planned.After(w.End.Time) {
				return ErrInvalid
			}
		}
		target, err := operationTarget(ctx, tx, t.World, a.Member, partner, c.Target, 0, 0)
		if err != nil {
			return err
		}
		if c.Version != target.Version || target.owner != b.Member {
			return ErrQuoteChanged
		}
		for _, wave := range []struct {
			mode string
			at   time.Time
		}{{c.OwnMode, c.OwnArrival}, {c.PartnerMode, c.PartnerArrival}} {
			if wave.mode == modeSiege {
				if !target.Siege {
					return ErrMarchTarget
				}
				if err = requireSeasonArrival(ctx, tx, t.World, wave.at); err != nil {
					return err
				}
			}
		}
		row, err := tx.ExecContext(ctx, `INSERT INTO mist_operation_plan
 (world_id,alliance_id,creator_member_id,target_city_id,target_occupation_report_id,created_at)
 VALUES(?,?,?,?,?,?)`, t.World, alliance, a.Member, c.Target, target.occupation, at)
		if err != nil {
			return err
		}
		id, err := row.LastInsertId()
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO mist_operation_wave(plan_id,world_player_id,mode,planned_arrival_at) VALUES(?,?,?,?),(?,?,?,?)`,
			id, a.Member, c.OwnMode, c.OwnArrival, id, partner, c.PartnerMode, c.PartnerArrival)
		out.ID, out.Status = id, "open"
		return err
	})
	return out, err
}

func operationWaveForMarch(ctx context.Context, tx *sql.Tx, world, member, target, occupation int64, sel MarchSelection, at time.Time, lock bool) (time.Time, error) {
	var planned time.Time
	if sel.Plan == 0 {
		return planned, nil
	}
	var alliance, city, generation int64
	var ended bool
	// The world lock serializes membership changes against march acceptance.
	query := `SELECT alliance_id,target_city_id,target_occupation_report_id,cancelled_at IS NOT NULL OR membership_ended_at IS NOT NULL
 FROM mist_operation_plan WHERE id=? AND world_id=?`
	if lock {
		query += " FOR UPDATE"
	}
	err := tx.QueryRowContext(ctx, query, sel.Plan, world).Scan(&alliance, &city, &generation, &ended)
	if errors.Is(err, sql.ErrNoRows) {
		return planned, ErrForbidden
	}
	if err != nil {
		return planned, err
	}
	current, _, err := operationMembership(ctx, tx, world, member)
	if err != nil {
		return planned, err
	}
	if current != alliance {
		return planned, ErrForbidden
	}
	if ended || target != city || occupation != generation {
		return planned, ErrConflict
	}
	var mode string
	var march sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT mode,planned_arrival_at,march_id FROM mist_operation_wave WHERE plan_id=? AND world_player_id=?`, sel.Plan, member).
		Scan(&mode, &planned, &march)
	if errors.Is(err, sql.ErrNoRows) {
		return planned, ErrForbidden
	}
	if err != nil {
		return planned, err
	}
	if march.Valid || !at.Before(planned) || storedMarchMode(mode) != sel.Mode {
		return planned, ErrConflict
	}
	return planned, nil
}

func (s *GameService) Operations(ctx context.Context, t TrainingTarget) (OperationView, error) {
	out := OperationView{Plans: []OperationPlan{}}
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	out.Member, _, err = authorize(ctx, tx, t.World, t.Player, t.City)
	if err != nil {
		return out, err
	}
	out.Now, err = s.businessTime(ctx, tx)
	if err != nil {
		return out, err
	}
	out.Alliance, out.Partner, err = operationMembership(ctx, tx, t.World, out.Member)
	if err != nil || out.Alliance == 0 {
		return out, err
	}
	out.AidTargets, err = reinforcementTargets(ctx, tx, t.World, out.Partner)
	if err != nil {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT p.id,p.creator_member_id,p.cancelled_at IS NOT NULL,
 c.id,c.name,t.x,t.y,wp.lord_name,p.target_occupation_report_id<>c.occupation_report_id,COALESCE(sc.slot,0)
 FROM mist_operation_plan p JOIN city c ON c.world_id=p.world_id AND c.id=p.target_city_id
 JOIN map_tile t ON t.world_id=c.world_id AND t.id=c.tile_id JOIN world_player wp ON wp.world_id=c.world_id AND wp.id=c.world_player_id
 LEFT JOIN mist_strategic_city sc ON sc.world_id=c.world_id AND sc.city_id=c.id
 WHERE p.world_id=? AND p.alliance_id=? AND p.membership_ended_at IS NULL
 ORDER BY EXISTS(SELECT 1 FROM mist_operation_wave v LEFT JOIN army_march m ON m.id=v.march_id
 WHERE v.plan_id=p.id AND (m.status IN (0,1) OR
 v.march_id IS NULL AND v.planned_arrival_at>? AND p.cancelled_at IS NULL AND p.target_occupation_report_id=c.occupation_report_id)) DESC,p.id DESC LIMIT 30`,
		t.World, out.Alliance, out.Now)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var p OperationPlan
		var cancelled, changed bool
		var slot int
		if err = rows.Scan(&p.ID, &p.Creator, &cancelled, &p.Target.City, &p.Target.Name, &p.Target.X, &p.Target.Y, &p.Target.Lord, &changed, &slot); err != nil {
			return out, err
		}
		p.Target.Title = operationStrategicTitle(slot)
		p.Status = "open"
		if cancelled {
			p.Status = "cancelled"
		} else if changed {
			p.Status = "target_occupied"
		}
		out.Plans = append(out.Plans, p)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	rows.Close()
	for i := range out.Plans {
		if err = operationWaves(ctx, tx, t.World, out.Member, out.Now, &out.Plans[i]); err != nil {
			return out, err
		}
	}
	return out, nil
}

func operationWaves(ctx context.Context, tx *sql.Tx, world, viewer int64, now time.Time, p *OperationPlan) error {
	rows, err := tx.QueryContext(ctx, `SELECT v.world_player_id,v.mode,v.planned_arrival_at,COALESCE(m.id,0),m.arrival_at,m.status,m.departure_at,m.return_at,
 COALESCE(c.id,0),COALESCE(c.name,''),COALESCE(t.x,0),COALESCE(t.y,0),COALESCE(m.no_battle_reason,''),
 COALESCE(b.id,0),COALESCE(b.result,0),COALESCE(b.casualties->>'$.AttackerLoss',0)
 FROM mist_operation_wave v LEFT JOIN army_march m ON m.id=v.march_id AND m.world_id=? AND m.world_player_id=v.world_player_id
 LEFT JOIN city c ON c.id=m.source_city_id AND c.world_id=m.world_id
 LEFT JOIN map_tile t ON t.id=c.tile_id AND t.world_id=c.world_id
 LEFT JOIN battle_report b ON b.world_id=m.world_id AND b.march_id=m.id AND b.attacker_id=m.world_player_id
 WHERE v.plan_id=? ORDER BY COALESCE(m.arrival_at,v.planned_arrival_at),m.id,v.world_player_id`, world, p.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	open := false
	for rows.Next() {
		var v OperationWave
		var arrival, departure, returning sql.NullTime
		var status sql.NullInt64
		if err = rows.Scan(&v.Member, &v.Mode, &v.Planned, &v.March, &arrival, &status, &departure, &returning,
			&v.Source.City, &v.Source.Name, &v.Source.X, &v.Source.Y, &v.Withdrawal, &v.Report, &v.Result, &v.Loss); err != nil {
			return err
		}
		switch {
		case v.March != 0:
			v.Arrival, v.Departure = &arrival.Time, &departure.Time
			if returning.Valid {
				v.Return = &returning.Time
			}
			v.Occupied = v.Mode == modeSiege && v.Result == 1
			if v.Member != viewer {
				v.Report = 0
			}
			v.Status = "settled"
			if status.Int64 == 0 {
				v.Status = "outbound"
			} else if status.Int64 == 1 {
				v.Status = "returning"
			}
		case p.Status != "open":
			v.Status = p.Status
		case !now.Before(v.Planned):
			v.Status = "missed"
		default:
			v.Status = "ready"
			open = true
		}
		p.Waves = append(p.Waves, v)
	}
	if p.Status == "open" && !open {
		p.Status = "closed"
	}
	if err = rows.Err(); err != nil {
		return err
	}
	rows.Close()
	for i := range p.Waves {
		v := &p.Waves[i]
		if v.March != 0 {
			if err = operationRoster(ctx, tx, v); err != nil {
				return err
			}
		}
	}
	return nil
}

func operationRoster(ctx context.Context, tx *sql.Tx, v *OperationWave) error {
	rows, err := tx.QueryContext(ctx, `SELECT t.code,mt.initial_quantity
 FROM march_troop mt JOIN cfg_troop t ON t.id=mt.troop_type_id WHERE mt.march_id=? ORDER BY mt.troop_type_id`, v.March)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var troop OperationTroop
		if err = rows.Scan(&troop.Code, &troop.Initial); err != nil {
			return err
		}
		v.Troops = append(v.Troops, troop)

	}
	return rows.Err()
}
