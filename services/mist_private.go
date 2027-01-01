package services

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"my-clan-wars/models"
)

var (
	ErrPrivateMissing = errors.New("private record unavailable")
	ErrFeedChanged    = errors.New("city changed; reload first page")
)

type FeedQuery struct {
	ID     int64
	Limit  int
	Cursor string
}
type PrivatePage[T any] struct {
	LastGather  int64     `json:"last_gather_id,string,omitempty"`
	ScoutReturn time.Time `json:"scout_return_at,omitzero"`
	ScoutLimit  int       `json:"scout_limit,omitempty"`
	AttackLimit int       `json:"attack_limit,omitempty"`
	Revision    int64     `json:"read_rev,string"`
	Now         time.Time `json:"server_time"`
	Items       []T       `json:"items"`
	Next        string    `json:"next_cursor,omitempty"`
}
type MarchView struct {
	Troops         []MarchTroopSelection `json:"troops,omitempty"`
	ReturnedTroops []marchReturnedTroop  `json:"returned_troops,omitempty"`
	Siege          bool                  `json:"siege,omitempty"`
	Withdrawal     string                `json:"withdrawal,omitempty"`
	Disbanded      int64                 `json:"disbanded,string,omitempty"`
	ResourceCode   string                `json:"resource_code,omitempty"`
	Raid           bool                  `json:"raid,omitempty"`
	Scout          bool                  `json:"scout,omitempty"`
	CampName       string                `json:"camp_name,omitempty"`
	Kind           string                `json:"kind"`
	X              int                   `json:"x"`
	Y              int                   `json:"y"`
	Due            time.Time             `json:"due_at"`
	ID             int64                 `json:"id,string,omitempty"`
	Quantity       string                `json:"quantity,omitempty"`
	Troop          string                `json:"troop_code,omitempty"`
	Cargo          *models.Goods         `json:"cargo,omitempty"`
	Received       *models.Goods         `json:"received,omitempty"`
	Overflow       *models.Goods         `json:"overflow,omitempty"`
}
type ReportView struct {
	AttackerTroops []ReportTroop      `json:"attacker_troops,omitempty"`
	Weighted       *weightedBattleLog `json:"weighted,omitempty"`
	Siege          bool               `json:"siege,omitempty"`
	PreviousLord   string             `json:"previous_lord,omitempty"`
	CurrentLord    string             `json:"battle_lord,omitempty"`
	Raid           bool               `json:"raid,omitempty"`
	Intel          *ScoutIntel        `json:"intel,omitempty"`
	CampName       string             `json:"camp_name,omitempty"`
	CampGuard      string             `json:"camp_guard,omitempty"`
	ID             int64              `json:"id,string"`
	MarchID        int64              `json:"march_id,string,omitempty"`
	Role           string             `json:"role"`
	At             time.Time          `json:"battle_at"`
	Winner         int                `json:"winner"`
	Attack         int64              `json:"attackers,string"`
	Defense        int64              `json:"defenders,string"`
	AttackLoss     int64              `json:"attacker_loss,string"`
	DefenseLoss    int64              `json:"defender_loss,string"`
	Loot           models.Goods       `json:"loot"`
	Formula        string             `json:"formula,omitempty"`
	AttackerTroop  string             `json:"attacker_troop,omitempty"`
	AttackPower    string             `json:"attack_power,omitempty"`
	DefensePower   string             `json:"defense_power,omitempty"`
	DefenderTroops []ReportTroop      `json:"defender_troops,omitempty"`
	Reinforcement  *ReportTroop       `json:"reinforcement,omitempty"`
}

type ReportTroop struct {
	Code     string `json:"troop_code"`
	Quantity int64  `json:"quantity,string"`
	Loss     int64  `json:"loss,string"`
}

// Even the tie breaker for an incoming march is private. Never put it in
// a cleartext cursor. A restart invalidates the page, not the authority check.
var feedCipher = func() cipher.AEAD {
	key := make([]byte, 32)
	rand.Read(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		panic(err)
	}
	a, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		panic(err)
	}
	return a
}()

// ConfigureFeedKey is called before serving requests. Replicas can share
// the same random key without sharing sessions or a cursor table.
func (s *GameService) ConfigureFeedKey(value string) error {
	key, err := hex.DecodeString(value)
	if err != nil || len(key) != 32 {
		return errors.New("SLG_MARCH_CURSOR_KEY requires 32 hex-encoded bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	s.feedKey, err = cipher.NewGCMWithRandomNonce(block)
	return err
}

type feedAnchor struct {
	At      time.Time
	ID, Rev int64
}

func privateRead[T any](ctx context.Context, s *GameService, t MarchTarget, q FeedQuery, kind string, load func(context.Context, *sql.Tx, int64, feedAnchor) ([]T, feedAnchor, error)) (PrivatePage[T], error) {
	var page PrivatePage[T]
	if q.ID < 0 || q.ID == 0 && (q.Limit < 1 || q.Limit > 50) || q.ID > 0 && (q.Cursor != "" || q.Limit != 0) || len(q.Cursor) > 256 {
		return page, ErrInvalid
	}
	codec := s.feedKey
	if codec == nil {
		codec = feedCipher
	}
	scope, _ := json.Marshal(struct {
		Target MarchTarget
		Kind   string
	}{t, kind})
	var start feedAnchor
	if q.Cursor != "" {
		raw, err := base64.RawURLEncoding.Strict().DecodeString(q.Cursor)
		if err != nil || base64.RawURLEncoding.EncodeToString(raw) != q.Cursor {
			return page, ErrInvalid
		}
		plain, err := codec.Open(nil, nil, raw, scope)
		if err != nil || json.Unmarshal(plain, &start) != nil {
			return page, ErrInvalid
		}
	}
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return page, err
	}
	defer tx.Rollback()
	var member int64
	err = tx.QueryRowContext(ctx, "SELECT wp.id,st.read_rev FROM city c "+cityRelations+" JOIN city_mist_stock st ON st.city_id=c.id "+cityOwnerFilter, t.City, t.World, t.Player).Scan(&member, &page.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return page, ErrPrivateMissing
	}
	if err != nil {
		return page, err
	}
	if q.Cursor != "" && page.Revision != start.Rev {
		return page, ErrFeedChanged
	}
	if kind == "marches" {
		var next sql.NullTime
		if err = tx.QueryRowContext(ctx, `SELECT scout_limit,attack_limit,
 COALESCE((SELECT MAX(id) FROM army_march WHERE world_id=? AND world_player_id=? AND source_city_id=? AND march_type=6 AND status=2),0),
 (SELECT MIN(COALESCE(return_at,TIMESTAMPADD(SECOND,TIMESTAMPDIFF(SECOND,departure_at,arrival_at),arrival_at)))
 FROM army_march WHERE world_id=? AND active_source_city_id=? AND is_scout=1)
 FROM game_world WHERE id=?`, t.World, member, t.City, t.World, t.City, t.World).Scan(&page.ScoutLimit, &page.AttackLimit, &page.LastGather, &next); err != nil {
			return page, err
		}
		page.ScoutReturn = next.Time
	}
	page.Now, err = s.businessTime(ctx, tx)
	if err != nil {
		return page, err
	}
	items, last, err := load(ctx, tx, member, start)
	if err != nil {
		return page, err
	}
	if q.ID > 0 && len(items) != 1 {
		return page, ErrPrivateMissing
	}
	if err = tx.Commit(); err != nil {
		return page, err
	}
	page.Items = items
	if q.ID == 0 && len(items) > q.Limit {
		page.Items = items[:q.Limit]
		last.Rev = page.Revision
		raw, err := json.Marshal(last)
		if err != nil {
			return page, err
		}
		page.Next = base64.RawURLEncoding.EncodeToString(codec.Seal(nil, nil, raw, scope))
	}
	return page, nil
}

// Bound the incoming index scan before merging.
const ownMarchSQL = `SELECT m.id,m.status,t.x,t.y,COALESCE(m.return_at,m.arrival_at) due,
 CAST((SELECT SUM(mt.quantity) FROM march_troop mt WHERE mt.march_id=m.id) AS CHAR),COALESCE(NULLIF(m.terms_snapshot->>'$.troop_code',''),IF(JSON_LENGTH(m.terms_snapshot->'$.troops')=1,m.terms_snapshot->>'$.troops[0].troop_code',''),''),m.loot_wood,m.loot_clay,m.loot_iron,m.loot_crop,m.return_result,COALESCE(m.terms_snapshot->>'$.camp.name',''),m.is_scout,COALESCE(m.terms_snapshot->>'$.mode','')='raid',
 COALESCE(m.terms_snapshot->>'$.gather.code',''),COALESCE(m.terms_snapshot->>'$.mode','')='siege',m.no_battle_reason,
 IF(m.terms_snapshot->>'$.formula'='mist-battle-v3',(SELECT JSON_ARRAYAGG(JSON_OBJECT('troop_code',t.code,'quantity',CAST(mt.quantity AS CHAR)))
 FROM march_troop mt JOIN cfg_troop t ON t.id=mt.troop_type_id WHERE mt.march_id=m.id AND mt.quantity>0),NULL)
 FROM army_march m JOIN map_tile t ON t.id=m.target_tile_id AND t.world_id=m.world_id
 WHERE m.world_id=? AND m.world_player_id=? AND COALESCE(m.return_city_id,m.source_city_id)=?`
const incomingSQL = `SELECT m.id, -1,t.x,t.y,m.arrival_at,NULL,NULL,0,0,0,0,NULL,'',0,0,'',COALESCE(m.terms_snapshot->>'$.mode','')='siege','',NULL` + incomingFrom
const incomingFrom = ` FROM army_march m JOIN city c ON c.id=m.source_city_id AND c.world_id=m.world_id
 JOIN map_tile t ON t.id=c.tile_id AND t.world_id=m.world_id
  JOIN city dest ON dest.id=m.target_city_id AND dest.world_id=m.world_id
 WHERE m.world_id=? AND m.target_city_id=? AND ` + incomingActive
const incomingActive = `m.status=0 AND m.is_scout=0 AND m.return_city_id IS NULL
 AND dest.occupation_report_id=COALESCE(m.terms_snapshot->>'$.target_occupation',0)`

// IncomingAlert exposes only the nearest origin and ETA, plus the total number of armies.
type IncomingAlert struct {
	Siege bool      `json:"siege,omitempty"`
	Count int64     `json:"count,string"`
	X     int       `json:"x"`
	Y     int       `json:"y"`
	Due   time.Time `json:"due_at"`
}

func (s *GameService) IncomingMarches(ctx context.Context, t MarchTarget) (PrivatePage[IncomingAlert], error) {
	return privateRead(ctx, s, t, FeedQuery{Limit: 1}, "incoming", func(ctx context.Context, tx *sql.Tx, _ int64, _ feedAnchor) ([]IncomingAlert, feedAnchor, error) {
		// Count on idx_march_target_city and look up coordinates only for the first arrival.
		const query = `SELECT (SELECT COUNT(*) FROM army_march pending JOIN city objective ON objective.id=pending.target_city_id AND objective.world_id=pending.world_id
 WHERE pending.world_id=? AND pending.target_city_id=? AND pending.status=0 AND pending.is_scout=0 AND pending.return_city_id IS NULL
 AND objective.occupation_report_id=COALESCE(pending.terms_snapshot->>'$.target_occupation',0)),
 t.x,t.y,m.arrival_at,COALESCE(m.terms_snapshot->>'$.mode','')='siege'` + incomingFrom + ` ORDER BY m.arrival_at,m.id LIMIT 1`
		var alert IncomingAlert
		err := tx.QueryRowContext(ctx, query, t.World, t.City, t.World, t.City).Scan(&alert.Count, &alert.X, &alert.Y, &alert.Due, &alert.Siege)
		if errors.Is(err, sql.ErrNoRows) {
			return []IncomingAlert{}, feedAnchor{}, nil
		}
		if err != nil {
			return nil, feedAnchor{}, err
		}
		return []IncomingAlert{alert}, feedAnchor{}, nil
	})
}

func (s *GameService) Marches(ctx context.Context, t MarchTarget, q FeedQuery) (PrivatePage[MarchView], error) {
	return privateRead(ctx, s, t, q, "marches", func(ctx context.Context, tx *sql.Tx, member int64, start feedAnchor) ([]MarchView, feedAnchor, error) {
		query := ownMarchSQL
		args := []any{t.World, member, t.City}
		if q.ID != 0 {
			query += " AND m.id=?"
			args = append(args, q.ID)
		} else {
			query += " AND (m.active_source_city_id=? OR m.return_city_id=? AND m.status IN (0,1))"
			args = append(args, t.City, t.City)
			if start.ID != 0 {
				query += " AND (COALESCE(m.return_at,m.arrival_at),m.id)>(?,?)"
				args = append(args, start.At, start.ID)
			}
			query += " UNION ALL (" + incomingSQL
			args = append(args, t.World, t.City)
			if start.ID != 0 {
				query += " AND (m.arrival_at>? OR (m.arrival_at=? AND m.id>?))"
				args = append(args, start.At, start.At, start.ID)
			}
			query += " ORDER BY m.arrival_at,m.id LIMIT ?) ORDER BY due,id LIMIT ?"
			args = append(args, q.Limit+1, q.Limit+1)
		}
		var last feedAnchor
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, last, err
		}
		defer rows.Close()
		out := make([]MarchView, 0, q.Limit+1)
		for rows.Next() {
			var v MarchView
			var status int
			var qty, code sql.NullString
			var cargo models.Goods
			var raw, troops []byte
			if err = rows.Scan(&v.ID, &status, &v.X, &v.Y, &v.Due, &qty, &code, &cargo.Wood, &cargo.Clay, &cargo.Iron, &cargo.Crop, &raw, &v.CampName, &v.Scout, &v.Raid, &v.ResourceCode, &v.Siege, &v.Withdrawal, &troops); err != nil {
				return nil, last, err
			}
			if len(out) < q.Limit {
				last = feedAnchor{At: v.Due, ID: v.ID}
			}
			v.Quantity, v.Troop = qty.String, code.String
			if len(troops) > 0 {
				if err = decode(troops, &v.Troops); err != nil {
					return nil, last, err
				}
				sort.Slice(v.Troops, func(i, j int) bool { return v.Troops[i].Code < v.Troops[j].Code })
			}
			switch status {
			case -1:
				v.Kind = "incoming"
				v.ID = 0
			case 0:
				v.Kind = "outbound"
			case 1:
				v.Kind = "returning"
				if !v.Scout {
					v.Cargo = &cargo
				}
			case 2:
				v.Kind = "defeated"
				if len(raw) > 0 {
					var r marchReturnResult
					if err = json.Unmarshal(raw, &r); err != nil {
						return nil, last, err
					}
					v.Kind = "returned"
					v.Quantity = fmt.Sprint(r.Quantity)
					v.Disbanded = r.Disbanded
					v.ReturnedTroops = r.Troops
					if !v.Scout {
						v.Received = &r.Received
						v.Overflow = &r.Overflow
					}
				}
			default:
				return nil, last, ErrPrivateMissing
			}
			out = append(out, v)
		}
		return out, last, rows.Err()
	})
}

// Each role scans its own ordered index. Join the bounded IDs back to fetch
// public battle terms only. Return accounting is never part of a report.
const reportFields = `SELECT r.id,r.battle_at,r.result,
 r.attacker_snapshot->>'$.quantity',COALESCE(r.defender_snapshot->>'$.troop.quantity',r.defender_snapshot->>'$.quantity','0'),
 r.casualties->>'$.AttackerLoss',r.casualties->>'$.DefenderLoss',r.loot,
 IF(r.attacker_id=?,r.march_id,0),
 IF(r.report_type=4,r.defender_snapshot->>'$.name',''),
 IF(r.report_type=4,r.defender_snapshot->>'$.guard',''), IF(r.report_type=3,r.defender_snapshot,NULL), COALESCE(r.attacker_snapshot->>'$.terms.mode','')='raid',
 r.attacker_snapshot->>'$.terms.formula',COALESCE(NULLIF(r.attacker_snapshot->>'$.terms.troop_code',''),IF(JSON_LENGTH(r.attacker_snapshot->'$.troops')=1,r.attacker_snapshot->>'$.troops[0].troop_code',''),''),r.casualties->>'$.Attack',r.casualties->>'$.Defense',
 COALESCE(r.defender_snapshot->>'$.troop.troop_code',''),JSON_EXTRACT(r.defender_snapshot,'$.troops'),
 JSON_EXTRACT(r.defender_snapshot,'$.reinforcement'),
 COALESCE(r.attacker_snapshot->>'$.terms.mode','')='siege',
 IF(r.attacker_snapshot->>'$.terms.mode'='siege',COALESCE((SELECT lord_name FROM world_player WHERE world_id=r.world_id AND id=r.defender_id),''),''),
 IF(r.attacker_snapshot->>'$.terms.mode'='siege',COALESCE((SELECT lord_name FROM world_player WHERE world_id=r.world_id AND id=IF(r.result=1,r.attacker_id,r.defender_id)),''),'')
, JSON_EXTRACT(r.attacker_snapshot,'$.troops'),
 IF(r.attacker_snapshot->>'$.terms.formula'='mist-battle-v3',r.combat_log,NULL)
 FROM battle_report r `

func reportCity(role, alias string) string {
	field := role + "_city_id"
	return "(" + field + "=? OR ? AND EXISTS(SELECT 1 FROM city lost WHERE lost.id=" + field + " AND lost.world_id=" + alias + ".world_id AND lost.world_player_id<>" + role + "_id))"
}

func reportBranch(role string, start feedAnchor) string {
	where := "world_id=? AND " + role + "_id=? AND " + reportCity(role, role)
	if role == "defender" {
		where += " AND report_type<>3"
	}
	if start.ID != 0 {
		where += " AND (battle_at<? OR (battle_at=? AND id<?))"
	}
	return "(SELECT id,battle_at FROM battle_report AS " + role + " WHERE " + where + " ORDER BY battle_at DESC,id DESC LIMIT ?)"
}
func (s *GameService) Reports(ctx context.Context, t MarchTarget, q FeedQuery) (PrivatePage[ReportView], error) {
	return privateRead(ctx, s, t, q, "reports", func(ctx context.Context, tx *sql.Tx, member int64, start feedAnchor) ([]ReportView, feedAnchor, error) {
		query := reportFields
		var capital bool
		if err := tx.QueryRowContext(ctx, "SELECT is_capital FROM city WHERE id=?", t.City).Scan(&capital); err != nil {
			return nil, feedAnchor{}, err
		}
		args := []any{member}
		if q.ID != 0 {
			query += "WHERE r.world_id=? AND r.id=? AND ((r.attacker_id=? AND " + reportCity("attacker", "r") + ") OR (r.report_type<>3 AND r.defender_id=? AND " + reportCity("defender", "r") + "))"
			args = append(args, t.World, q.ID, member, t.City, capital, member, t.City, capital)
		} else {
			query += "JOIN (" + reportBranch("attacker", start) + " UNION ALL " + reportBranch("defender", start) + ") k ON k.id=r.id ORDER BY k.battle_at DESC,k.id DESC LIMIT ?"
			for range 2 {
				args = append(args, t.World, member, t.City, capital)
				if start.ID != 0 {
					args = append(args, start.At, start.At, start.ID)
				}
				args = append(args, q.Limit+1)
			}
			args = append(args, q.Limit+1)
		}
		var last feedAnchor
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, last, err
		}
		defer rows.Close()
		out := make([]ReportView, 0, q.Limit+1)
		for rows.Next() {
			var v ReportView
			var loot, intel, mixed, aid, attackTroops, weighted []byte
			var formula, attacker, attackPower, defensePower, defender string
			if err = rows.Scan(&v.ID, &v.At, &v.Winner, &v.Attack, &v.Defense, &v.AttackLoss, &v.DefenseLoss, &loot, &v.MarchID, &v.CampName, &v.CampGuard, &intel, &v.Raid, &formula, &attacker, &attackPower, &defensePower, &defender, &mixed, &aid, &v.Siege, &v.PreviousLord, &v.CurrentLord, &attackTroops, &weighted); err != nil {
				return nil, last, err
			}
			if err = json.Unmarshal(loot, &v.Loot); err != nil {
				return nil, last, err
			}
			if intel != nil {
				if err = decode(intel, &v.Intel); err != nil {
					return nil, last, err
				}
			} else {
				v.Formula, v.AttackerTroop, v.AttackPower, v.DefensePower = formula, attacker, attackPower, defensePower
				if weighted != nil {
					v.Weighted = new(weightedBattleLog)
					if err = decode(weighted, v.Weighted); err != nil {
						return nil, last, err
					}
					var troops []battleAttackerTroop
					if err = decode(attackTroops, &troops); err != nil {
						return nil, last, err
					}
					for _, g := range troops {
						v.AttackerTroops = append(v.AttackerTroops, ReportTroop{g.Code, g.Quantity, g.Loss})
					}
				}

				if mixed != nil {
					var groups []battleDefenderTroop
					if err = decode(mixed, &groups); err != nil {
						return nil, last, err
					}
					for _, g := range groups {
						v.DefenderTroops = append(v.DefenderTroops, ReportTroop{g.Troop.Code, g.Troop.Quantity, g.Loss})
					}
				} else if defender != "" && v.Defense > 0 {
					v.DefenderTroops = []ReportTroop{{defender, v.Defense, v.DefenseLoss}}
				}
			}
			v.Role = "defender"
			if v.MarchID != 0 {
				v.Role = "attacker"
			} else if aid != nil {
				var share battleReinforcement
				if err = decode(aid, &share); err != nil {
					return nil, last, err
				}
				v.Reinforcement = &ReportTroop{share.Code, share.Quantity, share.Loss}
			}
			if len(out) < q.Limit {
				last = feedAnchor{At: v.At, ID: v.ID}
			}
			out = append(out, v)
		}
		return out, last, rows.Err()
	})
}
