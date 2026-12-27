package citystate

import (
	"my-clan-wars/models"
	"testing"
)

func TestActorMemory(t *testing.T) {
	var m Memory
	s := State{Rule: 1}
	m.bind(s)
	p := models.Site{TypeID: 7, Building: models.Building{Slot: 22, Code: "wall", Level: 1}}
	raw := []byte(`{"wall_defense_permille":100,"wall_flat_defense":10}`)
	if _, err := m.decode(p, raw); err != nil {
		t.Fatal(err)
	}
	a := m.slots[22]
	next := m
	if _, err := next.decode(p, raw); err != nil || a == nil || next.slots[22] != a {
		t.Fatal("miss", err)
	}
	raw[len(raw)-3] = '2'
	if e, err := next.decode(p, raw); err != nil || e.WallFlat != 20 || m.slots[22].effect.WallFlat != 10 {
		t.Fatal("aliased or stale", err)
	}
	p.Level++
	if _, ok := next.BuildingEffect(Building{p.Building, p.TypeID}); ok {
		t.Fatal("upgrade hit")
	}
	next.bind(State{Rule: 2})
	if next.slots[22] != nil {
		t.Fatal("rule change")
	}
	r := models.MistEconomy{}
	sites := []models.Site{{Building: models.Building{Code: "crop"}, Value: 3}}
	if _, err := m.withSites(r, sites); err != nil {
		t.Fatal(err)
	}
	prod := m.production
	r.Carry[3] = 2
	r.Balance.Crop = 42
	got, err := m.withSites(r, sites)
	if err != nil || m.production != prod || got.Carry != r.Carry || got.Balance != r.Balance {
		t.Fatal(got, err)
	}
	sites[0].Value++
	if updated, err := m.withSites(r, sites); err != nil || updated.Rate.Crop == got.Rate.Crop {
		t.Fatal("rate", err)
	}
}
