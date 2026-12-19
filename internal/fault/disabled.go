//go:build !d6fault

// Package fault is inert in ordinary builds. Controls require an explicit test tag.
package fault

import (
	"context"
	"errors"
	"my-clan-wars/internal/health"
	"my-clan-wars/services"
	"os"
)

func Attach(_ context.Context, _ *services.GameService, _ *health.State) error {
	if os.Getenv("SLG_D6_FAULT_ENABLE") != "" || os.Getenv("SLG_D6_FAULT_ADDR") != "" {
		return errors.New("D6 fault controls require a d6fault test build")
	}
	return nil
}
func SkipScan() bool     { return false }
func TraceEnabled() bool { return false }

func TraceDelivery(string, string, string, int64, uint32) {}
