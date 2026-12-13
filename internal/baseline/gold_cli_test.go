package baseline

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"my-clan-wars/services"
)

func TestGoldCLI(t *testing.T) {
	d := newDataset(t, 3, time.Now().UTC().Truncate(time.Second))
	bin := filepath.Join(t.TempDir(), "gold.exe")
	cfg := filepath.Join(t.TempDir(), "test.yaml")
	must(t, os.WriteFile(cfg, []byte("worker: false\n"), 0600))
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", bin, "../..").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	call := func(action string, revision int, wantOK bool) []string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), bin, "-config", cfg, "-action", "gold-"+action, "-world-id", fmt.Sprint(d.world), "-gold-revision", fmt.Sprint(revision), "-page-size", "1")
		cmd.Dir = "../.."
		cmd.Env = append(os.Environ(), "SLG_DSN="+d.dsn)
		out, err := cmd.CombinedOutput()
		if (err == nil) != wantOK {
			t.Fatal(action, err, string(out))
		}
		return strings.Split(strings.TrimSpace(string(out)), "\n")
	}
	lines := call("preview", -1, true)
	var p services.GoldPreview
	must(t, json.Unmarshal([]byte(lines[0]), &p))
	if p.Eligible != 3 || p.PendingCoins != 12 || p.Grant || p.Spend {
		t.Fatal(p)
	}
	call("enable-grants", -1, false)
	call("enable-grants", 0, true)
	call("audit", -1, false)
	call("backfill", 0, false)
	if got := call("backfill", 1, true); len(got) != 5 {
		t.Fatal(got)
	}
	call("backfill", 1, true)
	call("disable-grants", 1, true)
	var result services.GoldAudit
	must(t, json.Unmarshal([]byte(call("audit", -1, true)[0]), &result))
	if result.Balance != 12 || result.Wallets != 3 || result.Mismatches != 0 || result.Grant || result.Spend || result.Revision != 2 {
		t.Fatal(result)
	}
}
