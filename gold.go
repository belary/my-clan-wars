package main

import (
	"context"
	"encoding/json"
	"fmt"

	"my-clan-wars/services"
)

func runGold(ctx context.Context, g *services.GameService, action string, world, revision int64, size int, out *json.Encoder) error {
	if world < 1 {
		return fmt.Errorf("specify -world-id")
	}
	if action == "gold-audit" {
		audit, err := g.AuditGold(ctx, world)
		if err != nil {
			return err
		}
		if err = out.Encode(audit); err != nil {
			return err
		}
		if audit.Mismatches != 0 || audit.OrderMismatches != 0 {
			return fmt.Errorf("gold ledger mismatch")
		}
		if audit.Grant && audit.PendingCoins != 0 {
			return fmt.Errorf("incomplete gold distribution")
		}
		return nil
	}
	preview, err := g.PreviewGold(ctx, world)
	if err != nil {
		return err
	}
	if err = out.Encode(preview); err != nil {
		return err
	}
	if action == "gold-preview" {
		return nil
	}
	if revision < 0 || revision != preview.Revision {
		return fmt.Errorf("review gold-preview and supply the current -gold-revision")
	}
	switch action {
	case "gold-enable-grants", "gold-disable-grants":
		_, err = g.SetGoldGrants(ctx, world, revision, action == "gold-enable-grants")
		if err != nil {
			return err
		}
	case "gold-enable-spend", "gold-disable-spend":
		if _, err = g.SetGoldSpending(ctx, world, revision, action == "gold-enable-spend"); err != nil {
			return err
		}
	case "gold-backfill":
		for {
			page, err := g.BackfillGoldPage(ctx, world, revision, size)
			if err != nil {
				return err
			}
			if err = out.Encode(page); err != nil {
				return err
			}
			if page.Done {
				break
			}
		}
	default:
		return services.ErrInvalid
	}
	final, err := g.PreviewGold(ctx, world)
	if err != nil {
		return err
	}
	return out.Encode(final)
}
