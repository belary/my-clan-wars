package services

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"time"

	"my-clan-wars/internal/citystate"
)

type TroopTransferSelection struct {
	Target int64                 `json:"target_city_id,string"`
	Troops []MarchTroopSelection `json:"troops"`
}

func (p *TroopTransferSelection) normalize() bool {
	if p.Target <= 0 || len(p.Troops) < 1 || len(p.Troops) > 2 {
		return false
	}
	for _, pick := range p.Troops {
		if !validTrainingCode(pick.Code) || pick.Quantity <= 0 {
			return false
		}
	}
	if len(p.Troops) == 2 {
		a, b := p.Troops[0], p.Troops[1]
		if a.Code == b.Code {
			return false
		}
		if a.Code > b.Code {
			p.Troops = []MarchTroopSelection{b, a}
		}
	}
	return true
}

type transferCity struct {
	ID   int64  `json:"id,string"`
	Name string `json:"name"`
	X    int    `json:"x"`
	Y    int    `json:"y"`
}

type transferTroop struct {
	ID        int64  `json:"troop_id,string"`
	Code      string `json:"troop_code"`
	Quantity  int64  `json:"quantity,string"`
	Speed     int64  `json:"speed_milli,string"`
	Upkeep    int64  `json:"upkeep,string"`
	Remaining int64  `json:"remaining,string"`
}

type TroopTransferQuote struct {
	Source    transferCity    `json:"source"`
	Target    transferCity    `json:"target"`
	Troops    []transferTroop `json:"troops"`
	Departure time.Time       `json:"departure_at"`
	Arrival   time.Time       `json:"arrival_at"`
	Seconds   int64           `json:"seconds,string"`
	Upkeep    int64           `json:"upkeep,string"`
	SourceNet int64           `json:"source_net,string"`
	TargetNet int64           `json:"target_net,string"`
	Available int64           `json:"available_crop,string"`
	Shortfall int64           `json:"shortfall,string"`
	Incoming  *time.Time      `json:"incoming_at,omitempty"`
	Siege     *time.Time      `json:"siege_at,omitempty"`
	Version   string          `json:"version"`
}

func transferReadState(ctx context.Context, tx *sql.Tx, t TrainingTarget) (citystate.State, error) {
	var row citystate.Record
	var clock time.Time
	var global sql.NullTime
	err := tx.QueryRowContext(ctx, stateReadSQL, t.World, MistRuleset, t.City, t.World, t.Player).
		Scan(append([]any{&clock, &global}, row.Dest()...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return row.State, ErrForbidden
	}
	if err != nil {
		return row.State, err
	}
	if err = row.Decode(); err != nil {
		return row.State, err
	}
	row.Due = earliestBoundary(row.Due, global)
	return row.State, nil
}

func earliestBoundary(a, b sql.NullTime) sql.NullTime {
	if b.Valid && (!a.Valid || b.Time.Before(a.Time)) {
		return b
	}
	return a
}

func (s *GameService) PreviewTroopTransfer(ctx context.Context, t TrainingTarget, p TroopTransferSelection) (TroopTransferQuote, error) {
	var q TroopTransferQuote
	if !p.normalize() || p.Target == t.City {
		return q, ErrInvalid
	}
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return q, err
	}
	defer tx.Rollback()
	src, err := transferReadState(ctx, tx, t)
	if err != nil {
		return q, err
	}
	dst, err := transferReadState(ctx, tx, TrainingTarget{t.World, t.Player, p.Target})
	if err != nil {
		return q, err
	}
	now, err := s.businessTime(ctx, tx)
	if err != nil {
		return q, err
	}
	at := now.Truncate(time.Second)
	for _, state := range []citystate.State{src, dst} {
		if state.Due.Valid && !state.Due.Time.After(at) {
			return q, ErrBacklog
		}
	}
	return troopTransferPlan(ctx, tx, t, src, dst, p, at, true)
}

func troopTransferPlan(ctx context.Context, tx *sql.Tx, t TrainingTarget, src, dst citystate.State, p TroopTransferSelection, at time.Time, preview bool) (TroopTransferQuote, error) {
	var q TroopTransferQuote
	w, err := loadMarchWorld(ctx, tx, MarchTarget(t))
	if err != nil {
		return q, err
	}
	w.Through = sql.NullTime{Time: src.Economy.SettledAt, Valid: true}
	if err = w.commandAt(at); err != nil {
		return q, err
	}
	if at.Before(dst.Economy.SettledAt) {
		return q, ErrTime
	}
	a, err := loadMarketCity(ctx, tx, t.World, t.City)
	if err != nil {
		return q, err
	}
	b, err := loadMarketCity(ctx, tx, t.World, p.Target)
	if err != nil {
		return q, err
	}
	var sourceCapital, targetCapital bool
	err = tx.QueryRowContext(ctx, `SELECT a.is_capital,b.is_capital FROM city a JOIN city b ON a.world_id=b.world_id WHERE a.id=? AND b.id=?`, a.ID, b.ID).Scan(&sourceCapital, &targetCapital)
	if err != nil {
		return q, err
	}
	if a.Player != t.Player || b.Member != a.Member || !sourceCapital || targetCapital || a.Rule != w.Ruleset || b.Rule != a.Rule {
		return q, ErrForbidden
	}
	rally := false
	for _, building := range src.Buildings {
		if building.Code == "rally" && building.Level > 0 {
			rally = true
			break
		}
	}
	if !rally {
		return q, ErrPrerequisite
	}
	terms := make([]marchTroopTerms, 0, len(p.Troops))
	for _, pick := range p.Troops {
		item, remaining, err := loadMarchTroopTerms(ctx, tx, a.ID, src, pick, false)
		if err != nil {
			return q, err
		}
		terms = append(terms, item)
		q.Troops = append(q.Troops, transferTroop{item.Troop, item.Code, item.Quantity, item.Speed, item.Upkeep, remaining})
	}
	sort.Slice(q.Troops, func(i, j int) bool { return q.Troops[i].ID < q.Troops[j].ID })
	totals, err := totalMarchTroops(terms)
	if err != nil {
		return q, err
	}
	q.Seconds, err = mistMarchSeconds(a.X, a.Y, b.X, b.Y, totals.Speed)
	if err != nil {
		return q, err
	}
	q.Departure, q.Upkeep = at, totals.Upkeep
	q.Arrival = at.Add(time.Duration(q.Seconds) * time.Second)
	latest := q.Arrival.Add(time.Duration(q.Seconds) * time.Second)
	if latest.Year() > 9999 || w.End.Valid && !latest.Before(w.End.Time) {
		return q, ErrUnavailable
	}
	q.Source = transferCity{a.ID, a.Name, a.X, a.Y}
	q.Target = transferCity{b.ID, b.Name, b.X, b.Y}
	q.SourceNet, q.TargetNet = src.Economy.Rate.Crop, dst.Economy.Rate.Crop
	budget, err := trainingCrop(ctx, tx, dst, b.ID)
	if err != nil {
		return q, err
	}
	q.Available, err = budget.available()
	if err != nil && !errors.Is(err, ErrCrop) {
		return q, err
	}
	if q.Available < q.Upkeep {
		if !preview {
			return q, ErrCrop
		}
		q.Shortfall = q.Upkeep - q.Available
	}
	if preview {
		if err = transferSlot(ctx, tx, a.World, a.Member); err != nil {
			return q, err
		}
		var incoming, siege sql.NullTime
		err = tx.QueryRowContext(ctx, "SELECT MIN(m.arrival_at),MIN(IF(m.terms_snapshot->>'$.mode'='siege',m.arrival_at,NULL))"+incomingFrom,
			t.World, b.ID).Scan(&incoming, &siege)
		if err != nil {
			return q, err
		}
		if incoming.Valid {
			q.Incoming = &incoming.Time
		}
		if siege.Valid {
			q.Siege = &siege.Time
		}
	}
	key, err := commandKey("", struct {
		World, Source, Target, Occupation, Seconds, Crop int64
		Troops                                           []transferTroop
	}{t.World, a.ID, b.ID, b.Occupation, q.Seconds, q.Available, q.Troops})
	q.Version = key.hash
	if q.Shortfall > 0 {
		q.Version = ""
	}
	return q, err
}
