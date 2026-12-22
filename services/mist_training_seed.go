package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

func insertMistTroop(ctx context.Context, tx *sql.Tx, rule int64, troop mistTroopDefinition) error {
	cost, err := json.Marshal(troop.Cost)
	if err != nil {
		return err
	}
	requirements, err := json.Marshal(map[string]int{troop.Facility: troop.RequiredLevel})
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO cfg_troop
 (ruleset_id,faction_id,code,name,unit_class,attack,defense,speed_tiles_per_hour,carry_capacity,cost,
 train_seconds,training_building_type_id,requirements,upkeep_crop_per_hour)
 SELECT f.ruleset_id,f.id,?,?,?,?,?,?,?,?,?,b.id,?,?
 FROM cfg_faction f JOIN cfg_building b ON b.ruleset_id=f.ruleset_id AND b.code=? AND b.faction_id IS NULL
 WHERE f.ruleset_id=? AND f.code=?`, troop.Code, troop.Name, troop.UnitClass, troop.Attack, troop.Defense,
		troop.Speed, troop.Carry, cost, troop.BaseSeconds, requirements, troop.Upkeep, troop.Facility, rule, troop.Faction)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return fmt.Errorf("missing training faction or facility for %s", troop.Code)
	}
	return nil
}
