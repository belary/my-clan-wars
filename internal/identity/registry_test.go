package identity

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRegistry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "identities")
	put := func(content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	token := strings.Repeat("ab", 32)
	hash := digest(token)
	row := fmt.Sprintf("%s 1 %d\r\n", hash, time.Now().Add(time.Hour).Unix())
	if _, err := Open(path); err == nil {
		t.Fatal("missing file")
	}
	for _, bad := range []string{"", row + row, row + "bad", row + strings.Repeat(" ", 65536), hash + " 1 1", hash + " 0 9999999999", hash + " 2 invalid", strings.ToUpper(row)} {
		put(bad)
		if _, err := Open(path); err == nil || strings.Contains(err.Error(), hash) {
			t.Fatal("invalid startup file or digest leak")
		}
	}
	put(row)
	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	// Rejected credentials must never reach the database.
	reject := func(s string) {
		t.Helper()
		if id, err := r.Resolve(t.Context(), nil, s); id != 0 || err != nil {
			t.Fatal(id, err)
		}
	}
	reject(hash)
	reject(strings.ToUpper(token))
	reject("wrong")
	put(fmt.Sprintf("%s 1 %d", hash, time.Now().Unix()))
	reject(token)
	put("")
	reject(token)
	put(row + "bad")
	if _, err := r.Resolve(t.Context(), nil, token); err == nil {
		t.Fatal("partial list accepted")
	}
	put(row)
	reject(hash)
}
