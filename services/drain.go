package services

import (
	"context"
	"time"
)

type intakeKey struct{}
type workKey struct{}

func DrainContext(parent context.Context, timeout time.Duration) (context.Context, func()) {
	work, cancel := context.WithCancel(context.WithValue(context.WithoutCancel(parent), intakeKey{}, parent))
	stop := context.AfterFunc(parent, func() { time.AfterFunc(timeout, cancel) })
	return context.WithValue(parent, workKey{}, work), func() { stop(); cancel() }
}
func WorkContext(ctx context.Context) context.Context {
	if work, ok := ctx.Value(workKey{}).(context.Context); ok {
		return work
	}
	return ctx
}
func IntakeStopped(ctx context.Context) bool {
	if parent, ok := ctx.Value(intakeKey{}).(context.Context); ok {
		return parent.Err() != nil
	}
	return ctx.Err() != nil
}
