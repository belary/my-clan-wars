package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"my-clan-wars/internal/citystate"
)

const allianceCommand = 8
const reinforcementReturnEvent = 6

type AllianceCommand struct {
	Request  string `json:"request_id"`
	Action   string `json:"action"`
	Alliance int64  `json:"alliance_id,string"`
	Peer     int64  `json:"peer_city_id,string"`
	Name     string `json:"name"`
	Tag      string `json:"tag"`
}

type AllianceReceipt struct {
	City     int64  `json:"city_id,string"`
	Alliance int64  `json:"alliance_id,string"`
	Action   string `json:"action"`
}

type AllianceCity struct {
	Strategic bool   `json:"strategic,omitempty"`
	City      int64  `json:"city_id,string"`
	Name      string `json:"city_name"`
	X         int    `json:"x"`
	Y         int    `json:"y"`
}

type AllianceInfo struct {
	ID         int64         `json:"id,string"`
	Name       string        `json:"name"`
	Tag        string        `json:"tag"`
	Leader     bool          `json:"leader"`
	Partner    *AllianceCity `json:"partner,omitempty"`
	Invitation *AllianceCity `json:"invitation,omitempty"`
}

type AllianceView struct {
	Current     *AllianceInfo  `json:"current,omitempty"`
	Invitations []AllianceInfo `json:"invitations"`
}

const allianceCitySelect = `SELECT c.id,c.name,t.x,t.y FROM city c
 JOIN world_player wp ON wp.id=c.world_player_id AND wp.world_id=c.world_id AND wp.status=1
 JOIN player p ON p.id=wp.player_id AND p.status=1
 JOIN map_tile t ON t.id=c.tile_id AND t.world_id=c.world_id
 WHERE c.world_id=? AND c.is_capital=1 AND c.status=1`

func (s *GameService) Alliance(ctx context.Context, t TrainingTarget) (AllianceView, error) {
	out := AllianceView{Invitations: []AllianceInfo{}}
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
	var info AllianceInfo
	var invite sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT a.id,a.name,a.tag,a.leader_id=m.world_player_id,a.invited_member_id
 FROM alliance_member m JOIN alliance a ON a.id=m.alliance_id AND a.world_id=m.world_id AND a.status=1
 WHERE m.world_id=? AND m.world_player_id=?`, t.World, member).Scan(&info.ID, &info.Name, &info.Tag, &info.Leader, &invite)
	if err == nil {
		var partner AllianceCity
		err = tx.QueryRowContext(ctx, allianceCitySelect+` AND c.world_player_id IN (
   SELECT world_player_id FROM alliance_member WHERE world_id=? AND alliance_id=? AND world_player_id<>?)`, t.World, t.World, info.ID, member).
			Scan(&partner.City, &partner.Name, &partner.X, &partner.Y)
		if err == nil {
			info.Partner = &partner
		} else if !errors.Is(err, sql.ErrNoRows) {
			return out, err
		}
		if info.Leader && invite.Valid {
			var invited AllianceCity
			err = tx.QueryRowContext(ctx, allianceCitySelect+" AND c.world_player_id=?", t.World, invite.Int64).Scan(&invited.City, &invited.Name, &invited.X, &invited.Y)
			if err == nil {
				info.Invitation = &invited
			} else if !errors.Is(err, sql.ErrNoRows) {
				return out, err
			}
		}
		out.Current = &info
		return out, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT a.id,a.name,a.tag,c.id,c.name,t.x,t.y FROM alliance a
 JOIN city c ON c.world_id=a.world_id AND c.capital_owner_id=a.leader_id AND c.status=1
 JOIN map_tile t ON t.id=c.tile_id AND t.world_id=c.world_id
 WHERE a.world_id=? AND a.invited_member_id=? AND a.status=1 ORDER BY a.id`, t.World, member)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var a AllianceInfo
		var leader AllianceCity
		if err = rows.Scan(&a.ID, &a.Name, &a.Tag, &leader.City, &leader.Name, &leader.X, &leader.Y); err != nil {
			return out, err
		}
		a.Partner = &leader
		out.Invitations = append(out.Invitations, a)
	}
	return out, rows.Err()
}

func (s *GameService) AllianceCapital(ctx context.Context, t TrainingTarget, x, y int) (AllianceCity, error) {
	var out AllianceCity
	if t.check() != nil || x < 0 || y < 0 || x >= mistMarchMapSize || y >= mistMarchMapSize {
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
	err = tx.QueryRowContext(ctx, allianceCitySelect+` AND t.x=? AND t.y=? AND wp.id<>?
 AND wp.faction_id=(SELECT faction_id FROM world_player WHERE world_id=? AND id=?) AND NOT EXISTS(
 SELECT 1 FROM alliance_member m WHERE m.world_id=c.world_id AND m.world_player_id=wp.id)`,
		t.World, x, y, member, t.World, member).Scan(&out.City, &out.Name, &out.X, &out.Y)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrMarchTarget
	}
	return out, err
}

var allianceTagPattern = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_-]{0,15}$")

func (s *GameService) ChangeAlliance(ctx context.Context, t TrainingTarget, c AllianceCommand) (AllianceReceipt, error) {
	out := AllianceReceipt{City: t.City, Alliance: c.Alliance, Action: c.Action}
	if t.check() != nil || !validRequestID(c.Request) || c.Peer == t.City || c.Peer < 0 {
		return out, ErrInvalid
	}
	switch c.Action {
	case "create":
		c.Name = strings.TrimSpace(c.Name)
		if c.Alliance != 0 || c.Peer <= 0 || c.Name == "" || utf8.RuneCountInString(c.Name) > 64 || !allianceTagPattern.MatchString(c.Tag) {
			return out, ErrInvalid
		}
	case "invite", "accept", "leave", "remove":
		if c.Peer <= 0 || c.Alliance <= 0 {
			return out, ErrInvalid
		}
	case "cancel", "disband":
		if c.Peer != 0 || c.Alliance <= 0 {
			return out, ErrInvalid
		}
	default:
		return out, ErrInvalid
	}
	if c.Action != "create" && (c.Name != "" || c.Tag != "") {
		return out, ErrInvalid
	}
	err := s.allianceWrite(ctx, t, c.Peer, allianceCommand, c.Request, c, &out, func(ctx context.Context, tx *sql.Tx, w world, own, peer citystate.State, at time.Time, _ int64) error {
		alliance, err := changeMistAlliance(ctx, tx, t, c, own, peer, at)
		if err != nil {
			return err
		}
		out.Alliance = alliance
		if c.Action == "invite" || c.Action == "cancel" {
			return nil
		}
		member := own.Member
		if c.Action == "remove" {
			member = peer.Member
		}
		return updateSeasonAlliance(ctx, tx, t.World, member, alliance, c.Action, at)
	})
	return out, err
}

func allianceMembers(ctx context.Context, tx *sql.Tx, world, first, second int64) (int64, int64, error) {
	var a, b int64
	err := tx.QueryRowContext(ctx, `SELECT
 COALESCE((SELECT alliance_id FROM alliance_member WHERE world_id=? AND world_player_id=?),0),
 COALESCE((SELECT alliance_id FROM alliance_member WHERE world_id=? AND world_player_id=?),0)`, world, first, world, second).Scan(&a, &b)
	return a, b, err
}

// Both capital rows are locked before any alliance row or its membership changes.
func changeMistAlliance(ctx context.Context, tx *sql.Tx, t TrainingTarget, c AllianceCommand, own, peer citystate.State, at time.Time) (int64, error) {
	if c.Peer > 0 && own.Faction != peer.Faction {
		return 0, ErrForbidden
	}
	a, b, err := allianceMembers(ctx, tx, t.World, own.Member, peer.Member)
	if err != nil {
		return 0, err
	}
	if c.Action == "create" {
		if a != 0 || b != 0 {
			return 0, ErrConflict
		}
		row, err := tx.ExecContext(ctx, "INSERT INTO alliance (world_id,name,tag,leader_id,invited_member_id) VALUES(?,?,?,?,?)", t.World, c.Name, c.Tag, own.Member, peer.Member)
		if err != nil {
			return 0, allianceUniqueError(err)
		}
		id, err := row.LastInsertId()
		if err != nil {
			return 0, err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO alliance_member (world_id,alliance_id,world_player_id,role) VALUES(?,?,?,1)", t.World, id, own.Member)
		return id, allianceUniqueError(err)
	}
	var leader int64
	var invite sql.NullInt64
	err = tx.QueryRowContext(ctx, "SELECT leader_id,invited_member_id FROM alliance WHERE world_id=? AND id=? AND status=1 FOR UPDATE", t.World, c.Alliance).Scan(&leader, &invite)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrConflict
	}
	if err != nil {
		return 0, err
	}
	id := c.Alliance
	var count int
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM alliance_member WHERE world_id=? AND alliance_id=?", t.World, id).Scan(&count); err != nil {
		return 0, err
	}
	switch c.Action {
	case "accept":
		if a != 0 || b != id || leader != peer.Member || invite.Int64 != own.Member || !invite.Valid || count != 1 {
			return 0, ErrConflict
		}
		var hostile bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM army_march m
 JOIN city target ON target.id=m.target_city_id AND target.world_id=m.world_id
 WHERE m.world_id=? AND m.status=0 AND m.return_city_id IS NULL
 AND target.occupation_report_id=COALESCE(m.terms_snapshot->>'$.target_occupation',0)
 AND ((m.world_player_id=? AND target.world_player_id=?) OR (m.world_player_id=? AND target.world_player_id=?)))`,
			t.World, own.Member, peer.Member, peer.Member, own.Member).Scan(&hostile)
		if err != nil {
			return 0, err
		}
		if hostile {
			return 0, ErrConflict
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO alliance_member(world_id,alliance_id,world_player_id,role) VALUES(?,?,?,3)", t.World, id, own.Member); err != nil {
			return 0, allianceUniqueError(err)
		}
		_, err = tx.ExecContext(ctx, "UPDATE alliance SET invited_member_id=NULL WHERE id=?", id)
	case "invite", "cancel":
		if a != id || own.Member != leader || count != 1 || b != 0 {
			return 0, ErrConflict
		}
		var invited any
		if c.Action == "invite" {
			invited = peer.Member
		}
		_, err = tx.ExecContext(ctx, "UPDATE alliance SET invited_member_id=? WHERE id=?", invited, id)
	case "remove", "leave", "disband":
		if a != id || c.Action == "leave" && (leader != peer.Member || b != id || leader == own.Member) ||
			c.Action == "remove" && (leader != own.Member || b != id) ||
			c.Action == "disband" && (leader != own.Member || count != 1) {
			return 0, ErrConflict
		}
		var active bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM city_reinforcement WHERE world_id=? AND active_alliance_id=?)", t.World, id).Scan(&active); err != nil {
			return 0, err
		}
		if active {
			return 0, ErrConflict
		}
		leaving := own.Member
		if c.Action == "remove" {
			leaving = peer.Member
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM alliance_member WHERE world_id=? AND alliance_id=? AND world_player_id=?", t.World, id, leaving); err != nil {
			return 0, err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE mist_operation_plan SET membership_ended_at=?
 WHERE world_id=? AND alliance_id=? AND membership_ended_at IS NULL`, at, t.World, id); err != nil {
			return 0, err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE mist_defense_request SET closed_at=?
 WHERE world_id=? AND alliance_id=? AND closed_at IS NULL`, at, t.World, id); err != nil {
			return 0, err
		}
		if c.Action == "disband" {
			_, err = tx.ExecContext(ctx, "UPDATE alliance SET status=2,invited_member_id=NULL WHERE id=?", id)
		}
	}
	return id, err
}

func allianceUniqueError(err error) error {
	if errors.Is(commandInsertError(err), errCommandRace) {
		return ErrConflict
	}
	return err
}

type allianceMutation func(context.Context, *sql.Tx, world, citystate.State, citystate.State, time.Time, int64) error

func (s *GameService) allianceWrite(ctx context.Context, t TrainingTarget, peer int64, kind int, request string, input, out any, apply allianceMutation) error {
	key, err := commandKey(request, struct {
		Target TrainingTarget
		Input  any
	}{t, input})
	if err != nil {
		return err
	}
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	replay := func(tx *sql.Tx) (bool, error) {
		member, _, err := authorize(ctx, tx, t.World, t.Player, t.City)
		if err != nil {
			return false, err
		}
		var actual int
		var hash string
		var raw []byte
		err = tx.QueryRowContext(ctx, `SELECT command_type,payload_hash,result FROM command_request
 WHERE world_id=? AND world_player_id=? AND request_id=?`, t.World, member, request).Scan(&actual, &hash, &raw)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if actual != kind || hash != key.hash {
			return false, ErrConflict
		}
		return true, json.Unmarshal(raw, out)
	}
	for n := 0; n <= s.MaxCatchup; n++ {
		due, err := s.allianceAttempt(ctx, t, peer, kind, key, out, replay, apply)
		if errors.Is(err, errCommandRace) {
			return s.readWinner(ctx, replay)
		}
		if err != nil || due.ID == 0 {
			return err
		}
		if due.Global {
			return ErrBlocked
		}
		if n == s.MaxCatchup {
			break
		}
		if _, err = s.processHead(ctx, t.World, due.City, 0, "alliance"); err != nil {
			return err
		}
	}
	return ErrBacklog
}

func (s *GameService) allianceAttempt(ctx context.Context, t TrainingTarget, peer int64, kind int, key buildKey, out any, replay func(*sql.Tx) (bool, error), apply allianceMutation) (event, error) {
	turn, err := s.enterCities(ctx, t.World, t.City, peer)
	if err != nil {
		return event{}, err
	}
	defer turn.finish(false)
	defer s.releaseActorTickets(ctx, turn)
	ctx = s.fencedContext(ctx, turn)
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return event{}, err
	}
	defer tx.Rollback()
	if found, err := replay(tx); found || err != nil {
		return event{}, err
	}
	var w world
	var a, b citystate.State
	cities := []int64{t.City}
	// Acceptance changes hostility for every city of both members.
	if kind == allianceCommand {
		if _, err = lockWorld(ctx, tx, t.World, false); err != nil {
			return event{}, err
		}
	}
	if peer > 0 {
		w, a, b, err = lockMistPair(ctx, tx, t.World, t.City, peer)
		cities = append(cities, peer)
	} else {
		w, err = lockScope(ctx, tx, t.World, t.City)
		a = w.State
	}
	if err != nil {
		return event{}, err
	}
	if found, err := replay(tx); found || err != nil {
		return event{}, err
	}
	if a.Player != t.Player || w.Code != MistRuleset {
		return event{}, ErrForbidden
	}
	var due event
	now, err := s.businessTime(ctx, tx)
	if err != nil {
		return event{}, err
	}
	at := now.Truncate(time.Second)
	w.Through = sql.NullTime{Time: a.Economy.SettledAt, Valid: true}
	if err = w.commandAt(at); err != nil {
		return event{}, err
	}
	if peer > 0 && at.Before(b.Economy.SettledAt) {
		return event{}, ErrTime
	}
	for i, id := range cities {
		var capital bool
		err = tx.QueryRowContext(ctx, `SELECT c.is_capital FROM city c JOIN world_player wp ON wp.id=c.world_player_id
 JOIN player p ON p.id=wp.player_id WHERE c.id=? AND c.world_id=? AND c.status=1 AND wp.status=1 AND p.status=1`, id, t.World).Scan(&capital)
		allowBranch := kind == reinforcementCommand || i == 1 && (kind == operationCommand || kind == defenseRequestCommand)
		if errors.Is(err, sql.ErrNoRows) || err == nil && !capital && !allowBranch {
			return event{}, ErrForbidden
		}
		if err != nil {
			return event{}, err
		}
		h, err := head(ctx, tx, t.World, id, w.Code)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return event{}, err
		}
		if err == nil && !h.Due.After(at) && (due.ID == 0 || earlierEvent(h, due)) {
			due = h
		}
	}
	if due.ID != 0 {
		return due, nil
	}
	if kind == allianceCommand {
		end, err := mistSeasonEnd(ctx, tx, t.World)
		if err != nil {
			return event{}, err
		}
		if end.Valid && !at.Before(end.Time) {
			var finalized bool
			if err := tx.QueryRowContext(ctx, "SELECT finalized_at IS NOT NULL FROM mist_season WHERE world_id=?", t.World).Scan(&finalized); err != nil {
				return event{}, err
			}
			if !finalized {
				return event{}, ErrSeasonFinalizing
			}
		}
		if end.Valid && at.Before(end.Time) {
			due, err := dueSeasonArrival(ctx, tx, t.World, at)
			if err != nil || due.ID != 0 {
				return due, err
			}
		}
	}
	row, err := tx.ExecContext(ctx, `INSERT INTO command_request(world_id,world_player_id,request_id,command_type,payload_hash,effective_at,result)
 VALUES(?,?,?,?,?,?,'{}')`, t.World, a.Member, key.id, kind, key.hash, at)
	if err != nil {
		return event{}, commandInsertError(err)
	}
	id, err := row.LastInsertId()
	if err != nil {
		return event{}, err
	}
	if err = apply(ctx, tx, w, a, b, at, id); err != nil {
		return event{}, err
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return event{}, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE command_request SET result=? WHERE id=?", raw, id); err != nil {
		return event{}, err
	}
	return event{}, s.commitCities(ctx, tx, now, w, t.World, cities...)
}
