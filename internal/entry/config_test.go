package entry

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsJSONAndAddressValidation(t *testing.T) {
	dir := t.TempDir()
	c := Config{Prefix: dir, Nginx: filepath.Join(dir, "nginx.exe"), Listen: "127.0.0.1:18443", VersionListen: "127.0.0.1:18444", ControlListen: "127.0.0.1:18445", Nodes: []Node{{"A", "127.0.0.1:18081"}, {"B", "172.20.178.134:18081"}}}
	path := filepath.Join(dir, "entry.json")
	for _, bad := range []bool{false, true} {
		if bad {
			c.Nodes[1].Address = "172.20.178.134:18081;bad"
		}
		b, e := json.Marshal(c)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(path, append([]byte{0xef, 0xbb, 0xbf}, b...), 0600); e != nil {
			t.Fatal(e)
		}
		_, e = Load(path)
		if (e != nil) != bad {
			t.Fatal("BOM or unsafe address validation")
		}
	}
}
