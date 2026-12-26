//go:build !hc03

package services

import (
	"context"
	"time"
)

// Inline away the experiment in standard builds.
func noteDuplicate(context.Context, int64, event, string) {}
func (*GameService) yieldCompleted(context.Context, int64, int64, event, time.Time) (bool, error) {
	return false, nil
}
