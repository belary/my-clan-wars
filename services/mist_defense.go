package services

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"my-clan-wars/internal/citystate"
)

const incomingSiege = " AND m.terms_snapshot->>'$.mode'='siege'"

var ErrDefenseWindow = errors.New("reinforcement window does not cover the requested attack")

type defenseWave struct {
	X     int       `json:"x"`
	Y     int       `json:"y"`
	Due   time.Time `json:"due_at"`
	Siege bool      `json:"siege,omitempty"`
	Token string    `json:"token,omitempty"`
	id    int64
}

type defenseCity struct {
	City       int64        `json:"city_id,string"`
	Name       string       `json:"name"`
	Capital    bool         `json:"capital"`
	Count      int64        `json:"count,string"`
	First      defenseWave  `json:"first"`
	Siege      *defenseWave `json:"first_siege,omitempty"`
	occupation int64
	eligible   bool
}

func firstDefenseWave(ctx context.Context, tx *sql.Tx, world, city int64, siege bool) (defenseWave, error) {
	var wave defenseWave
	query := `SELECT m.id,t.x,t.y,m.arrival_at,COALESCE(m.terms_snapshot->>'$.mode','')='siege'` + incomingFrom
	if siege {
		query += incomingSiege
	}
	err := tx.QueryRowContext(ctx, query+` ORDER BY m.arrival_at,m.id LIMIT 1`, world, city).
		Scan(&wave.id, &wave.X, &wave.Y, &wave.Due, &wave.Siege)
	return wave, err
}

type defenseOverview struct {
	PrivatePage[defenseCity]
	Requests []defenseRequest `json:"requests"`
}

func (s *GameService) DefenseOverview(ctx context.Context, t MarchTarget) (defenseOverview, error) {
	var out defenseOverview
	page, err := privateRead(ctx, s, t, FeedQuery{Limit: 10}, "defense", func(ctx context.Context, tx *sql.Tx, member int64, _ feedAnchor) ([]defenseCity, feedAnchor, error) {
		items, err := defenseCities(ctx, tx, t.World, member)
		if err != nil {
			return nil, feedAnchor{}, err
		}
		alliance, helper, err := operationMembership(ctx, tx, t.World, member)
		if err != nil || helper == 0 {
			return items, feedAnchor{}, err
		}
		now, err := s.businessTime(ctx, tx)
		if err != nil {
			return nil, feedAnchor{}, err
		}
		now = now.Truncate(time.Second)
		out.Requests, err = defenseRequests(ctx, tx, t.World, alliance, member, helper, now)
		if err != nil {
			return nil, feedAnchor{}, err
		}
		for i := range items {
			c := &items[i]
			if !c.eligible {
				continue
			}
			for _, wave := range []*defenseWave{&c.First, c.Siege} {
				if wave != nil && wave.Due.After(now) {
					wave.Token = s.defenseToken(defenseWaveKey{t.World, c.City, c.occupation, member, alliance, helper, wave.id, wave.Siege})
				}
			}
		}
		return items, feedAnchor{}, nil
	})
	out.PrivatePage = page
	return out, err
}

func defenseCities(ctx context.Context, tx *sql.Tx, world, member int64) ([]defenseCity, error) {
	rows, err := tx.QueryContext(ctx, `SELECT c.id,c.name,c.is_capital,c.occupation_report_id,
 c.is_capital OR EXISTS(SELECT 1 FROM mist_strategic_city s WHERE s.world_id=c.world_id AND s.city_id=c.id)
 FROM city c WHERE c.world_id=? AND c.world_player_id=? AND c.status=1 ORDER BY c.id`, world, member)
	if err != nil {
		return nil, err
	}
	var cities []defenseCity
	for rows.Next() {
		var c defenseCity
		if err = rows.Scan(&c.City, &c.Name, &c.Capital, &c.occupation, &c.eligible); err != nil {
			rows.Close()
			return nil, err
		}
		cities = append(cities, c)
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	alerts := make([]defenseCity, 0, len(cities))
	for _, c := range cities {
		c.First, err = firstDefenseWave(ctx, tx, world, c.City, false)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if err = tx.QueryRowContext(ctx, `SELECT COUNT(*)`+incomingFrom, world, c.City).Scan(&c.Count); err != nil {
			return nil, err
		}
		if !c.First.Siege {
			wave, err := firstDefenseWave(ctx, tx, world, c.City, true)
			if err == nil {
				c.Siege = &wave
			} else if !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
		}
		alerts = append(alerts, c)
	}
	sort.SliceStable(alerts, func(i, j int) bool { return alerts[i].First.Due.Before(alerts[j].First.Due) })
	return alerts, nil
}

const defenseRequestCommand = 17

type DefenseRequestCommand struct {
	Request string `json:"request_id"`
	Action  string `json:"action"`
	Target  int64  `json:"target_city_id,string"`
	Token   string `json:"wave_token,omitempty"`
	Version int64  `json:"version,string,omitempty"`
}

type defenseRequest struct {
	Version  int64     `json:"version,string"`
	City     int64     `json:"city_id,string"`
	Name     string    `json:"city_name"`
	Lord     string    `json:"lord"`
	X        int       `json:"x"`
	Y        int       `json:"y"`
	Due      time.Time `json:"due_at"`
	Siege    bool      `json:"siege,omitempty"`
	Own      bool      `json:"own,omitempty"`
	Coverage string    `json:"coverage,omitempty"`
}

type defenseWaveKey struct {
	World, City, Occupation, Owner, Alliance, Helper, March int64
	Siege                                                   bool
}

const defenseTokenScope = "mist-defense-wave"

func (s *GameService) defenseToken(key defenseWaveKey) string {
	codec := s.feedKey
	if codec == nil {
		codec = feedCipher
	}
	raw, _ := json.Marshal(key)
	return base64.RawURLEncoding.EncodeToString(codec.Seal(nil, nil, raw, []byte(defenseTokenScope)))
}

func (s *GameService) readDefenseToken(value string) (defenseWaveKey, error) {
	var key defenseWaveKey
	codec := s.feedKey
	if codec == nil {
		codec = feedCipher
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(value)
	if err == nil && len(raw) >= codec.Overhead() {
		raw, err = codec.Open(nil, nil, raw, []byte(defenseTokenScope))
	}
	if err != nil || json.Unmarshal(raw, &key) != nil {
		return key, ErrQuoteChanged
	}
	return key, nil
}

const activeDefenseRequest = ` FROM mist_defense_request r JOIN city dest
 ON dest.world_id=r.world_id AND dest.id=r.target_city_id AND dest.status=1
 AND dest.world_player_id=r.owner_member_id AND dest.occupation_report_id=r.target_occupation_report_id
 JOIN army_march m ON m.world_id=r.world_id AND m.id=r.march_id AND m.target_city_id=dest.id AND m.arrival_at=r.due_at
 JOIN map_tile tile ON tile.world_id=r.world_id AND tile.id=dest.tile_id
 JOIN world_player owner ON owner.world_id=r.world_id AND owner.id=r.owner_member_id AND owner.status=1
 JOIN player p ON p.id=owner.player_id AND p.status=1
 WHERE r.world_id=? AND r.alliance_id=? AND r.closed_at IS NULL AND r.due_at>? AND ` + incomingActive

func defenseRequests(ctx context.Context, tx *sql.Tx, world, alliance, member, helper int64, now time.Time) ([]defenseRequest, error) {
	rows, err := tx.QueryContext(ctx, `SELECT r.command_id,dest.id,dest.name,owner.lord_name,tile.x,tile.y,
 r.due_at,COALESCE(m.terms_snapshot->>'$.mode','')='siege',r.owner_member_id=?`+activeDefenseRequest+
		` AND ((r.owner_member_id=? AND r.helper_member_id=?) OR (r.owner_member_id=? AND r.helper_member_id=?))
 ORDER BY r.due_at,r.target_city_id`, member, world, alliance, now, member, helper, helper, member)
	if err != nil {
		return nil, err
	}
	var out []defenseRequest
	for rows.Next() {
		var r defenseRequest
		if err = rows.Scan(&r.Version, &r.City, &r.Name, &r.Lord, &r.X, &r.Y, &r.Due, &r.Siege, &r.Own); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, r)
	}
	rows.Close()
	if err = rows.Err(); err != nil || len(out) == 0 {
		return out, err
	}
	var team ReinforcementTeam
	err = team.scan(tx.QueryRowContext(ctx, reinforcementSelect+` AND r.active_alliance_id=?`, world, alliance))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if err == nil {
		for i := range out {
			r := &out[i]
			expectedSource := member
			if r.Own {
				expectedSource = helper
			}
			switch {
			case r.City != team.Target || team.sourceMember != expectedSource || team.TargetChanged:
				r.Coverage = "occupied"
			case team.Quantity == 0:
				r.Coverage = "wiped"
			default:
				r.Coverage = defenseCoverage(r.Due, team.Arrival, team.Leave)
			}
		}
	}
	return out, nil
}

func defenseCoverage(due, arrival, leave time.Time) string {
	if due.Before(arrival) {
		return "late"
	}
	if !due.Before(leave) {
		return "left"
	}
	return "covered"
}

func (s *GameService) ChangeDefenseRequest(ctx context.Context, t TrainingTarget, c DefenseRequestCommand) (struct {
	OK bool `json:"ok"`
}, error) {
	var out struct {
		OK bool `json:"ok"`
	}
	valid := c.Action == "publish" && len(c.Token) > 0 && len(c.Token) <= 256 && c.Version == 0 ||
		c.Action == "cancel" && c.Token == "" && c.Version > 0
	if c.Target <= 0 || !valid || !validRequestID(c.Request) {
		return out, ErrInvalid
	}
	peer := c.Target
	if peer == t.City {
		peer = 0
	}
	err := s.allianceWrite(ctx, t, peer, defenseRequestCommand, c.Request, c, &out,
		func(ctx context.Context, tx *sql.Tx, _ world, a, b citystate.State, at time.Time, command int64) error {
			if peer == 0 {
				b = a
			}
			if a.Member != b.Member {
				return ErrForbidden
			}
			err := s.writeDefenseRequest(ctx, tx, t.World, b, c, at, command)
			out.OK = err == nil
			return err
		})
	return out, err
}

func (s *GameService) writeDefenseRequest(ctx context.Context, tx *sql.Tx, world int64, b citystate.State, c DefenseRequestCommand, at time.Time, command int64) error {
	alliance, helper, err := operationMembership(ctx, tx, world, b.Member)
	if err != nil {
		return err
	}
	if helper == 0 {
		return ErrForbidden
	}
	if c.Action == "cancel" {
		res, err := tx.ExecContext(ctx, `UPDATE mist_defense_request SET closed_at=? WHERE world_id=? AND target_city_id=?
 AND owner_member_id=? AND alliance_id=? AND command_id=? AND closed_at IS NULL`, at, world, c.Target, b.Member, alliance, c.Version)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err == nil && n != 1 {
			return ErrQuoteChanged
		}
		return err
	}
	var eligible bool
	var occupation int64
	err = tx.QueryRowContext(ctx, `SELECT c.is_capital OR EXISTS(SELECT 1 FROM mist_strategic_city s
 WHERE s.world_id=c.world_id AND s.city_id=c.id),c.occupation_report_id FROM city c WHERE c.world_id=? AND c.id=?`, world, c.Target).Scan(&eligible, &occupation)
	if err != nil {
		return err
	}
	if !eligible {
		return ErrForbidden
	}
	key, err := s.readDefenseToken(c.Token)
	if err != nil {
		return err
	}
	if key.World != world || key.City != c.Target || key.Occupation != occupation ||
		key.Owner != b.Member || key.Alliance != alliance || key.Helper != helper {
		return ErrQuoteChanged
	}
	var due time.Time
	err = tx.QueryRowContext(ctx, `SELECT m.arrival_at`+incomingFrom+` AND m.id=? AND m.arrival_at>?`, world, c.Target, key.March, at).Scan(&due)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrQuoteChanged
	}
	if err != nil {
		return err
	}
	var active bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1`+activeDefenseRequest+` AND r.target_city_id=?)`, world, alliance, at, c.Target).Scan(&active)
	if err != nil {
		return err
	}
	if active {
		return ErrConflict
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM mist_defense_request WHERE world_id=? AND target_city_id=?", world, c.Target); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO mist_defense_request(world_id,target_city_id,target_occupation_report_id,
 alliance_id,owner_member_id,helper_member_id,march_id,due_at,command_id,created_at) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		world, c.Target, occupation, alliance, b.Member, helper, key.March, due, command, at)
	return err
}
