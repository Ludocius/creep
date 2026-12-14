package gateway

// MaxCommandUsageTokens caps the tokens one command call may report: about
// four times the largest context window a preset's model has (1,048,576),
// far past what a tool-less CLI spends answering one prompt. A count past
// it is not a bill but a fault or a forgery, and the call is charged the
// #488 bound instead (#561).
const MaxCommandUsageTokens = 1 << 22

// plausibleCommandUsage reports whether a count a CLI printed for a call
// that sent sent bytes can be charged instead of the #488 bound (#561).
// The count comes from the CLI's stdout, which the gateway does not
// trust: it is charged only when neither side is negative, the sum is at
// most MaxCommandUsageTokens, and the input covers at least the bytes the
// gateway itself sent at BytesPerTenTokens, which every recorded bill did
// with 5,397 tokens to spare (the CLI's own prompt is billed on top).
// Anything else falls back to the bound, never to zero, so no stdout can
// make a call cost less than an HTTP call of the same bytes. The adapter's
// parser (models) adds the output side: at least the reply text at the
// same ratio.
func plausibleCommandUsage(u Usage, sent int) bool {
	switch {
	case u.InputTokens < 0 || u.OutputTokens < 0:
		return false
	case u.InputTokens > MaxCommandUsageTokens || u.OutputTokens > MaxCommandUsageTokens-u.InputTokens:
		return false
	}
	return u.InputTokens >= EstimateTokens(sent)
}
