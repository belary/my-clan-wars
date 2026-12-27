package services

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrNoticeCursor = errors.New("reset notice history")
var noticeEncoding = base64.RawURLEncoding.Strict()

type NoticeReader struct {
	db      *sql.DB
	seal    cipher.AEAD
	display []byte
}

func NewNoticeReader(db *sql.DB, key []byte) (*NoticeReader, error) {
	if len(key) != 32 {
		return nil, errors.New("notice key must be 32 bytes")
	}
	derive := func(label string) []byte {
		h := hmac.New(sha256.New, key)
		h.Write([]byte("world-notices/v1/" + label))
		return h.Sum(nil)
	}
	block, err := aes.NewCipher(derive("cursor"))
	if err != nil {
		return nil, err
	}
	a, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return &NoticeReader{db, a, derive("display")}, nil
}

type Notice struct {
	Kind string  `json:"kind"`
	Name string  `json:"lord_name"`
	Date *string `json:"joined_date"`
	Key  string  `json:"notice_key"`
}
type NoticePage struct {
	Mode   string   `json:"mode"`
	Items  []Notice `json:"items"`
	Cursor string   `json:"next_cursor"`
	More   bool     `json:"has_more"`
}
type noticePosition struct{ Version, World, Member, After, High, Expiry int64 }

func (r *NoticeReader) encode(p noticePosition) string {
	b, _ := json.Marshal(p)
	return noticeEncoding.EncodeToString(r.seal.Seal(nil, nil, b, nil))
}

func (r *NoticeReader) position(raw string, w, m, now int64) (noticePosition, error) {
	p := noticePosition{1, w, m, m, 0, now + 86400}
	if raw == "" || raw == "self" {
		return p, nil
	}
	if len(raw) > 512 || strings.ContainsAny(raw, "\r\n") {
		return noticePosition{}, ErrInvalid
	}
	b, err := noticeEncoding.DecodeString(raw)
	if err != nil {
		return noticePosition{}, ErrInvalid
	}
	data, err := r.seal.Open(nil, nil, b, nil)
	var old noticePosition
	if err != nil || json.Unmarshal(data, &old) != nil || old.Version != 1 || old.World != w || old.Member != m || old.Expiry <= now || old.After < m || (old.High != 0 && old.High <= old.After) {
		return noticePosition{}, ErrNoticeCursor
	}
	p.After, p.High = old.After, old.High
	return p, nil
}

func (r *NoticeReader) displayKey(w, m, id int64) string {
	h := hmac.New(sha256.New, r.display)
	b, _ := json.Marshal([3]int64{w, m, id})
	h.Write(b)
	return noticeEncoding.EncodeToString(h.Sum(nil))
}

func joinedDate(t time.Time) *string {
	if t.IsZero() {
		return nil
	}
	d := t.UTC().Add(8 * time.Hour).Format(time.DateOnly)
	return &d
}

const noticeMembers = ` JOIN player p ON p.id=wp.player_id
 WHERE wp.world_id=? AND wp.ruleset_id=? AND wp.status=1 AND p.status=1
 AND EXISTS (SELECT 1 FROM city c WHERE c.capital_owner_id=wp.id AND c.world_id=wp.world_id
 AND c.world_player_id=wp.id AND c.is_capital=1 AND c.status=1) `

// Drive pagination from the ordered world index. Otherwise MySQL can turn
// EXISTS into a capital-first semijoin and sort every member before LIMIT.
const noticeRange = "SELECT STRAIGHT_JOIN wp.id,wp.lord_name,wp.joined_at FROM world_player wp FORCE INDEX (uk_world_player_id)" + noticeMembers +
	" AND wp.id>? AND wp.id<=? AND CHAR_LENGTH(TRIM(wp.lord_name))>0 ORDER BY wp.id"

func (r *NoticeReader) Brief(ctx context.Context, w, player int64, after string) (NoticePage, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return NoticePage{}, err
	}
	defer tx.Rollback()
	var rule, m, now int64
	err = tx.QueryRowContext(ctx, `SELECT w.ruleset_id,UNIX_TIMESTAMP() FROM game_world w
 JOIN cfg_ruleset r ON r.id=w.ruleset_id AND r.status=1 AND r.published_at IS NOT NULL
 WHERE w.id=? AND w.status=1 AND w.start_at<=UTC_TIMESTAMP(3) AND (w.end_at IS NULL OR w.end_at>UTC_TIMESTAMP(3))`, w).Scan(&rule, &now)
	if errors.Is(err, sql.ErrNoRows) {
		return NoticePage{}, ErrUnavailable
	}
	if err != nil {
		return NoticePage{}, err
	}
	err = tx.QueryRowContext(ctx, "SELECT wp.id FROM world_player wp"+noticeMembers+" AND wp.player_id=?", w, rule, player).Scan(&m)
	if errors.Is(err, sql.ErrNoRows) {
		return NoticePage{}, ErrForbidden
	}
	if err != nil {
		return NoticePage{}, err
	}
	pos, err := r.position(after, w, m, now)
	if err != nil {
		return NoticePage{}, err
	}
	if pos.High == 0 {
		if err = tx.QueryRowContext(ctx, "SELECT MAX(id) FROM world_player WHERE world_id=?", w).Scan(&pos.High); err != nil {
			return NoticePage{}, err
		}
		if pos.High < pos.After {
			return NoticePage{}, ErrNoticeCursor
		}
	}
	page := NoticePage{Mode: "delta", Items: []Notice{}}
	order := " ASC LIMIT 21"
	if after == "" {
		page.Mode = "history"
		order = " DESC LIMIT 20"
	}
	rows, err := tx.QueryContext(ctx, noticeRange+order, w, rule, pos.After, pos.High)
	if err != nil {
		return NoticePage{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name string
		var joined sql.NullTime
		if err = rows.Scan(&id, &name, &joined); err != nil {
			return NoticePage{}, err
		}
		if len(page.Items) == 20 {
			page.More = true
			continue
		}
		if !utf8.ValidString(name) || utf8.RuneCountInString(name) > 64 {
			return NoticePage{}, errors.New("invalid notice name")
		}
		page.Items = append(page.Items, Notice{"lord_joined", name, joinedDate(joined.Time), r.displayKey(w, m, id)})
		pos.After = id
	}
	if err = rows.Err(); err != nil {
		return NoticePage{}, err
	}
	if !page.More {
		pos.After, pos.High = pos.High, 0
	}
	if err = tx.Commit(); err != nil {
		return NoticePage{}, err
	}
	page.Cursor = r.encode(pos)
	return page, nil
}
