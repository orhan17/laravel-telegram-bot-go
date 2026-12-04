// Package testhook lets telegrambottest put a fake in front of the Bot API
// without a public setter on the package.
package testhook

import (
	"context"
	"net/http"
)

// Install puts rt in front of the Bot API for the application that ctx
// carries, and reports false when a fake is there already. The telegrambot
// package sets it.
var Install func(ctx context.Context, rt http.RoundTripper) bool

type botKey struct{}

// WithBot returns a copy of ctx that names the bot a request is for.
func WithBot(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, botKey{}, name)
}

// Bot returns the name of the bot a request is for.
func Bot(ctx context.Context) string {
	name, _ := ctx.Value(botKey{}).(string)

	return name
}
