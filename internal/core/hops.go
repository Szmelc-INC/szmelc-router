package core

import (
	"context"
	"slices"
	"strings"
)

// HopHeader lists the Szmelc routing layers (szmelc-router, WrAPI) a
// request already went through, comma-separated. Every layer adds its own
// name when it hands a request on to another layer and refuses a request
// that already carries it, so no request goes round between them.
const HopHeader = "X-Szmelc-Hop"

type hopsKey struct{}

// WithHops records the layers the incoming request already went through.
func WithHops(ctx context.Context, hops []string) context.Context {
	return context.WithValue(ctx, hopsKey{}, hops)
}

// HopsFrom returns the layers recorded by WithHops.
func HopsFrom(ctx context.Context) []string {
	if ctx == nil {
		return nil
	}
	h, _ := ctx.Value(hopsKey{}).([]string)
	return h
}

// ParseHops splits HopHeader values into names.
func ParseHops(values []string) []string {
	var out []string
	for _, v := range values {
		for _, h := range strings.Split(v, ",") {
			if h = strings.TrimSpace(h); h != "" {
				out = append(out, h)
			}
		}
	}
	return out
}

// JoinHops is the HopHeader value for a request handed on: the hops of
// ctx, then those of own (a provider's configured value), each name once.
func JoinHops(ctx context.Context, own string) string {
	var out []string
	for _, h := range append(slices.Clone(HopsFrom(ctx)), ParseHops([]string{own})...) {
		if !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, h) }) {
			out = append(out, h)
		}
	}
	return strings.Join(out, ",")
}
