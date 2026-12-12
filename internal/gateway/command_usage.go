package gateway

// BytesPerTenTokens is the one ratio creep estimates tokens from bytes
// with: about 4.5 bytes per token. The gateway charges a command call by
// it (#483), and `creep estimate` forecasts with it, so a scan's estimated
// spend reads on the same scale as the forecast before it.
const BytesPerTenTokens = 45

// commandUsage is the token count a finished command call charges: the
// CLI's own when call.Usage reads one from stdout, else an estimate from
// the bytes sent and received (estimated true). A failed run returns nil,
// which keeps the reservation spent: a CLI that timed out or used a tool
// may have spent more than its stdout shows.
func commandUsage(call Call, body []byte, runErr error) (used *Usage, estimated bool) {
	if runErr != nil {
		return nil, false
	}
	if u := reportedUsage(call, body, nil); u != nil {
		return u, false
	}
	return &Usage{InputTokens: EstimateTokens(len(call.Payload)), OutputTokens: EstimateTokens(len(body))}, true
}

// EstimateTokens rounds n bytes up to tokens at BytesPerTenTokens; zero or
// less is 0. It divides before it multiplies, so no byte count a 32-bit
// int holds can overflow.
func EstimateTokens(n int) int {
	if n <= 0 {
		return 0
	}
	return n/BytesPerTenTokens*10 + ((n%BytesPerTenTokens)*10+BytesPerTenTokens-1)/BytesPerTenTokens
}
