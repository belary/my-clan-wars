// Package identity provides a small, file-backed allowlist for isolated API tests.
package identity

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

type Registry struct{ path string }
type entry struct{ player, expires int64 }

var errFile = errors.New("invalid or unreadable SLG_TEST_IDENTITIES_FILE")

func Open(path string) (*Registry, error) {
	r := &Registry{path: path}
	entries, err := r.read()
	if err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	for _, e := range entries {
		if e.expires > now {
			return r, nil
		}
	}
	return nil, errors.New("SLG_TEST_IDENTITIES_FILE requires an unexpired identity")
}

func validHex(s string) bool {
	if len(s) != 64 || strings.ToLower(s) != s {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func (r *Registry) read() (map[string]entry, error) {
	const limit = 64 << 10
	f, err := os.Open(r.path)
	if err != nil {
		return nil, errFile
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(raw) > limit {
		return nil, errFile
	}
	entries := make(map[string]entry)
	for line := range bytes.Lines(raw) {
		fields := strings.Fields(string(line))
		if len(fields) == 0 {
			continue
		}
		if len(fields) != 3 || !validHex(fields[0]) {
			return nil, errFile
		}
		player, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil || player <= 0 {
			return nil, errFile
		}
		expires, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil || expires <= 0 {
			return nil, errFile
		}
		if _, exists := entries[fields[0]]; exists {
			return nil, errFile
		}
		entries[fields[0]] = entry{player, expires}
	}
	return entries, nil
}

// A zero ID is an authentication rejection. Errors mean we could not check.
func (r *Registry) Resolve(ctx context.Context, db *sql.DB, token string) (int64, error) {
	if !validHex(token) {
		return 0, nil
	}
	entries, err := r.read()
	if err != nil {
		return 0, err
	}
	e := entries[digest(token)]
	if e.expires <= time.Now().Unix() {
		return 0, nil
	}
	var id int64
	err = db.QueryRowContext(ctx, "SELECT id FROM player WHERE id=? AND status=1", e.player).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

func digest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
