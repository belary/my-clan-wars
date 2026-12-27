package citystate

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"time"

	"my-clan-wars/models"
)

// Memory is a per-city snapshot. Its pointers always reference immutable
// values so a shallow copy is a private transaction candidate.
type Memory struct {
	identity   materialKey
	slots      [41]*siteEffect
	siteBytes  int
	production *siteProduction
	projection *projectionMemory
	material   *materialSnapshot
	generation materialGeneration
	assets     *assetSnapshot
	assetGen   assetGeneration
}
type materialKey struct {
	world, member, player, faction, rule int64
	published                            time.Time
}
type materialGeneration struct{ city, catalog uint64 }
type materialSnapshot struct{ sites []models.Site }

// PrepareMaterial is called only after the SQL transaction has locked both
// generation rows FOR SHARE. No result is published until the pair commits.
func (m *Memory) PrepareMaterial(city, catalog uint64) {
	if m == nil {
		return
	}
	g := materialGeneration{city, catalog}
	if m.generation != g {
		m.material = nil
		m.assets = nil
		m.slots = [41]*siteEffect{}
		m.siteBytes = 0
		m.production = nil
		m.generation = g
	}
}

func (m *Memory) readBattleSites(ctx context.Context, tx *sql.Tx, city, rule int64) ([]models.Site, error) {
	if m != nil && m.generation.city != 0 && m.generation.catalog != 0 && m.material != nil {
		return m.material.sites, nil
	}
	sites, err := readSites(ctx, tx, city, rule, m)
	if err == nil && m != nil && m.generation.city != 0 && m.generation.catalog != 0 && len(sites) <= 40 {
		m.material = &materialSnapshot{sites: slices.Clone(sites)}
	}
	return sites, err
}

type siteEffect struct {
	building Building
	raw      []byte
	effect   Effect
}
type siteProduction struct {
	sites []models.Site
	gross models.MistEconomy
}

func (m *Memory) bind(s State) {
	if m == nil {
		return
	}
	k := materialKey{s.World, s.Member, s.Player, s.Faction, s.Rule, s.Published}
	if m.identity != k {
		*m = Memory{identity: k}
	}
}

// Only called on buildings verified against this transaction's ReadSites.
func (m *Memory) BuildingEffect(b Building) (Effect, bool) {
	if m != nil && b.Slot > 0 && b.Slot < len(m.slots) {
		if v := m.slots[b.Slot]; v != nil && v.building == b {
			return v.effect, true
		}
	}
	return Effect{}, false
}

func (m *Memory) decode(p models.Site, raw []byte) (Effect, error) {
	b := Building{p.Building, p.TypeID}
	if e, ok := m.BuildingEffect(b); ok && bytes.Equal(m.slots[p.Slot].raw, raw) {
		return e, nil
	}
	var e Effect
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&e); err != nil {
		return e, err
	}
	if m != nil && p.Slot > 0 && p.Slot < len(m.slots) {
		if old := m.slots[p.Slot]; old != nil {
			m.siteBytes -= len(old.raw)
		}
		m.slots[p.Slot] = nil
		// Limit the retained raw material per city even with custom rules.
		if len(raw) <= 4096 && m.siteBytes+len(raw) <= 16*1024 {
			// SQL JSON paths for defenses are case sensitive. Preserve that
			// behavior even though encoding/json matches struct tags loosely.
			if p.Code == "wall" || p.Code == "hide" {
				var exact map[string]json.RawMessage
				if err := json.Unmarshal(raw, &exact); err != nil {
					return e, err
				}
				keys := []string{"wall_defense_permille", "wall_flat_defense"}
				if p.Code == "hide" {
					keys = []string{"hide_per_resource_micro"}
				}
				for _, k := range keys {
					var v int64
					if json.Unmarshal(exact[k], &v) != nil || v <= 0 {
						return e, nil
					}
					switch k {
					case "wall_defense_permille":
						e.WallDefense = v
					case "wall_flat_defense":
						e.WallFlat = v
					default:
						e.Hide = v
					}
				}
			}
			m.slots[p.Slot] = &siteEffect{b, bytes.Clone(raw), e}
			m.siteBytes += len(raw)
		}
	}
	return e, nil
}

// Never cache balances, time, carries or troop upkeep. Only reuse the
// output of WithSites when every ordered site input still matches.
func (m *Memory) withSites(r models.MistEconomy, sites []models.Site) (models.MistEconomy, error) {
	if m == nil {
		return r.WithSites(sites)
	}
	if m.production == nil || !slices.Equal(m.production.sites, sites) {
		gross, err := (models.MistEconomy{}).WithSites(sites)
		if err != nil {
			return r, err
		}
		m.production = &siteProduction{slices.Clone(sites), gross}
	}
	g := m.production.gross
	g.Balance, g.SettledAt, g.Carry = r.Balance, r.SettledAt, r.Carry
	return g, nil
}
