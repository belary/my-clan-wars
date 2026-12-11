package services

import (
	"my-clan-wars/models"
	"testing"
)

func TestRuleJSONValidation(t *testing.T) {
	for _, raw := range []string{
		`{"wood":"1"}`,
		`{"wood":1,"stone":"0","iron":"0","food":"0","crystal":"0"}`,
		`{"wood":"-1","stone":"0","iron":"0","food":"0","crystal":"0"}`,
		`{"wood":"1","stone":"0","iron":"0","food":"0","crystal":"0","gold":"1"}`,
	} {
		if _, err := costConfig([]byte(raw)); err == nil {
			t.Fatalf("invalid cost accepted %s", raw)
		}
	}
	r := models.Resources{Warehouse: 1000, Granary: 1000, CrystalCap: 1000}
	for _, raw := range []string{`{"rates":{"gold":1}}`, `{"rates":{"wood":-1}}`, `{"warehouse_capacity":999}`, `{"unexpected":1}`, `{} {}`} {
		if _, err := applyEffects(r, []byte(raw)); err == nil {
			t.Fatalf("invalid effect accepted %s", raw)
		}
	}
}
