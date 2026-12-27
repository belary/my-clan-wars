package citystate

import (
	"bytes"
	"encoding/json"
	"my-clan-wars/models"
	"testing"
	"time"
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

func TestProjectionMemoryExactInputs(t *testing.T) {
	var m Memory
	at := time.Unix(3000, 0).UTC()
	base := State{World: 1, Member: 2, Player: 3, Faction: 4, Rule: 5, Published: at, Revision: 6}
	base.Economy.Rate.Crop = 100 * models.Unit
	var buildings []Building
	for i, code := range starterFields {
		buildings = append(buildings, Building{Building: models.Building{ID: int64(i + 1), Slot: i + 1, Code: code, Level: 0}, TypeID: 1})
	}
	sites, err := json.Marshal(buildings)
	if err != nil {
		t.Fatal(err)
	}
	first := Record{State: base, sites: sites}
	// Marshal the model to use the actual field tags.
	troop := models.GarrisonTroop{Troop: 1, Code: "obs_shield", Quantity: 4, Upkeep: models.Unit}
	first.garrison, err = json.Marshal([]models.GarrisonTroop{troop})
	if err != nil {
		t.Fatal(err)
	}
	if err = first.DecodeWithMemory(&m); err != nil {
		t.Fatal(err)
	}
	second := m
	// Mutations of returned data cannot change the snapshot that other
	// turns will receive after a successful commit.
	first.Buildings[0].Level = 5
	first.Garrison[0].Quantity = 2
	first.Revision++
	second.RememberBattle(first.State)
	next := Record{State: base, sites: sites, garrison: bytes.Clone(m.projection.raw[3])}
	if err = next.DecodeWithMemory(&second); err != nil || next.Garrison[0].Quantity != 4 || next.Buildings[0].Level != 0 {
		t.Fatal("uncommitted candidate leaked", err)
	}
	troop.Quantity = 7
	next = Record{State: base, sites: sites}
	next.garrison, err = json.Marshal([]models.GarrisonTroop{troop})
	if err != nil {
		t.Fatal(err)
	}
	if err = next.DecodeWithMemory(&m); err != nil || next.Garrison[0].Quantity != 7 {
		t.Fatal("same revision stale", err)
	}
}
