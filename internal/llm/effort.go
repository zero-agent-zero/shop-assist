package llm

import "context"

type effortKey struct{}

// WithReasoningEffort asks calls made with ctx to send reasoning_effort
// ("low", "medium", "high") to models that think before answering.
func WithReasoningEffort(ctx context.Context, effort string) context.Context {
	return context.WithValue(ctx, effortKey{}, effort)
}

// ReasoningEffort returns the effort WithReasoningEffort set, or "".
func ReasoningEffort(ctx context.Context) string {
	effort, _ := ctx.Value(effortKey{}).(string)
	return effort
}
