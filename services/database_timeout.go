package services

import (
	"context"
	"time"
)

func (s *GameService) databaseContext(ctx context.Context) (context.Context, context.CancelFunc) {
	timeout := s.DatabaseTimeout
	if timeout == 0 {
		timeout = 15 * time.Second
	}
	return context.WithTimeout(ctx, timeout)
}
