package gateway

// bytesPerTenTokens is the ratio a command call's tokens are estimated
// with: about 4.5 bytes per token, the ratio `creep estimate` assumes
// (internal/cli bytesPerTenTokens), so a scan's estimated spend reads on
// the same scale as the forecast before it.
const bytesPerTenTokens = 45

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
	return &Usage{InputTokens: estimateTokens(len(call.Payload)), OutputTokens: estimateTokens(len(body))}, true
}

// estimateTokens rounds n bytes up to tokens. It divides before it
// multiplies, so no byte count a 32-bit int holds can overflow.
func estimateTokens(n int) int {
	if n <= 0 {
		return 0
	}
	return n/bytesPerTenTokens*10 + ((n%bytesPerTenTokens)*10+bytesPerTenTokens-1)/bytesPerTenTokens
}
