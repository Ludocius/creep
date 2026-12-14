package gateway

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/csv"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// denseBytes is n deterministic bytes with no structure a tokenizer could
// merge: chained SHA-256 blocks.
func denseBytes(n int) []byte {
	var out []byte
	block := sha256.Sum256([]byte("creep #488"))
	for len(out) < n {
		out = append(out, block[:]...)
		block = sha256.Sum256(block[:])
	}
	return out[:n]
}

// Acceptance (#488): the input a command call is charged is never below
// one token per byte sent plus CommandOverheadTokens, the bound that holds
// for any byte-level BPE or byte-fallback tokenizer whatever the text. The
// 4.5 bytes per token ratio is not such a bound: dense text (CJK at one
// token per character, base64, random bytes) bills more than it counts.
func TestCommandTokensBoundDenseText(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString(denseBytes(3000))
	cjk := strings.Repeat("漏洞扫描器读取源代码并检查输入。", 40)
	emoji := strings.Repeat("🔒🐛🧪", 40)
	tests := []struct {
		name string
		text string
		// floor is a low count of what a real tokenizer bills for text:
		// a token per CJK or emoji character, per 3 base64 characters, per
		// byte with no valid UTF-8 (byte fallback); 0 claims nothing.
		floor int
		// ratioBelow: the 4.5 bytes per token ratio counts under floor.
		ratioBelow bool
	}{
		{"empty", "", 0, false},
		{"English prose", strings.Repeat("The reader decides whether input reaches the sink. ", 40), 0, false},
		{"Go code", strings.Repeat("if err != nil { return fmt.Errorf(\"x %s: %w\", p, err) }\n", 40), 0, false},
		{"CJK", cjk, utf8.RuneCountInString(cjk), true},
		{"emoji", emoji, utf8.RuneCountInString(emoji), true},
		{"base64 of random bytes", b64, len(b64) / 3, true},
		{"random bytes, invalid UTF-8", string(denseBytes(4000)), 4000, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := len(tt.text)
			got := commandTokens(n)
			if bound := n + CommandOverheadTokens; got < bound || got < tt.floor {
				t.Fatalf("commandTokens(%d) = %d, below the one-token-per-byte bound %d or the floor %d", n, got, bound, tt.floor)
			}
			if below := EstimateTokens(n) < tt.floor; below != tt.ratioBelow {
				t.Errorf("EstimateTokens(%d) = %d against floor %d: below = %v, want %v", n, EstimateTokens(n), tt.floor, below, tt.ratioBelow)
			}
		})
	}
}

// commandTokens stays within a 32-bit int and never charges less than the
// overhead, whatever byte count it is given.
func TestCommandTokensEdges(t *testing.T) {
	tests := []struct {
		n, want int
	}{
		{-1, CommandOverheadTokens},
		{0, CommandOverheadTokens},
		{1, 1 + CommandOverheadTokens},
		{math.MaxInt32 - CommandOverheadTokens, math.MaxInt32},
		{math.MaxInt32, math.MaxInt32},
		{math.MaxInt, math.MaxInt32},
	}
	for _, tt := range tests {
		if got := commandTokens(tt.n); got != tt.want {
			t.Errorf("commandTokens(%d) = %d, want %d", tt.n, got, tt.want)
		}
	}
}

// Acceptance (#488, #561): the cost the planner and estimate count a call
// at is the gateway's own rule, so they cannot drift: a bound-priced
// command call's CallTokens is exactly what commandUsage charges and fits
// in what ReservedTokens reserves when the reply stays within its cap; a
// reported-usage command call reserves the same bound but is counted at
// the ratio plus the CLI's overhead; an HTTP call keeps the ratio and its
// byte reservation.
func TestCallTokensMatchTheCharge(t *testing.T) {
	const o = CommandOverheadTokens
	tests := []struct {
		name         string
		pricing      Pricing
		sent, reply  int
		want         int
		wantReserved int // for ReserveTokens = sent + reply
		wantSend     int // SendTokens(sent)
	}{
		{"command", PriceCommandBound, 900, 1024, 900 + 1024 + o, 900 + 1024 + o, 900},
		{"command, nothing sent", PriceCommandBound, 0, 0, o, o, 0},
		{"command, huge", PriceCommandBound, math.MaxInt32, math.MaxInt32, math.MaxInt32, math.MaxInt32, math.MaxInt32},
		{"reported", PriceCommandReported, 900, 1024, 200 + 1024 + o, 900 + 1024 + o, 200},
		{"reported, nothing sent", PriceCommandReported, 0, 0, o, o, 0},
		{"reported, huge", PriceCommandReported, math.MaxInt32, math.MaxInt32, math.MaxInt32, math.MaxInt32, 477_218_589},
		{"http", PriceHTTP, 900, 1024, 200 + 1024, 900 + 1024, 200},
		{"http, negative reply", PriceHTTP, 45, -5, 10, 40, 10},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CallTokens(tt.pricing, tt.sent, tt.reply); got != tt.want {
				t.Errorf("CallTokens = %d, want %d", got, tt.want)
			}
			reserved := ReservedTokens(tt.pricing, cappedSum(tt.sent, tt.reply))
			if reserved != tt.wantReserved {
				t.Errorf("ReservedTokens = %d, want %d", reserved, tt.wantReserved)
			}
			if got := SendTokens(tt.pricing, tt.sent); got != tt.wantSend {
				t.Errorf("SendTokens = %d, want %d", got, tt.wantSend)
			}
			if tt.want > reserved {
				t.Errorf("counted %d past the reservation %d: the plan would admit less than it counts", tt.want, reserved)
			}
			if tt.pricing != PriceCommandBound || tt.sent == math.MaxInt32 {
				return
			}
			u, _ := commandUsage(Call{Payload: make([]byte, tt.sent)}, make([]byte, tt.reply), nil)
			if charged := u.InputTokens + u.OutputTokens; charged != tt.want || charged > reserved {
				t.Errorf("Exec charges %d (reserved %d), want CallTokens %d", charged, reserved, tt.want)
			}
		})
	}
	if !IsCommandEndpoint("command://claude-0123") || IsCommandEndpoint("https://api.example") {
		t.Error("IsCommandEndpoint misreads an endpoint")
	}
}

// CallPricing reads the pricing from the call alone: the endpoint's scheme
// and whether the adapter reads usage from stdout.
func TestCallPricing(t *testing.T) {
	reads := func([]byte) (Usage, bool) { return Usage{}, false }
	tests := []struct {
		name string
		call Call
		want Pricing
	}{
		{"http", Call{Endpoint: "https://api.example/v1", Usage: reads}, PriceHTTP},
		{"http without usage", Call{Endpoint: "https://api.example/v1"}, PriceHTTP},
		{"command, text", Call{Endpoint: "command://claude-0123"}, PriceCommandBound},
		{"command, envelope", Call{Endpoint: "command://claude-0123", Usage: reads}, PriceCommandReported},
	}
	for _, tt := range tests {
		if got := CallPricing(tt.call); got != tt.want {
			t.Errorf("%s: CallPricing = %d, want %d", tt.name, got, tt.want)
		}
	}
	if PriceHTTP.Command() || !PriceCommandBound.Command() || !PriceCommandReported.Command() {
		t.Error("Pricing.Command misreads a pricing")
	}
}

// Acceptance (#488): on 1,582 recorded claude-code calls the charge (a
// token per byte each way plus CommandOverheadTokens) is at least what the
// provider billed, except one call the CLI answered in two internal turns,
// 19,325 tokens short: the gap threat-model M4 states. Each preset's sample
// is one row, its CSV written by make command-usage-<preset> (#560).
func TestCommandChargeCoversRecordedBills(t *testing.T) {
	tests := []struct {
		preset       string
		samples      int
		maxMisses    int
		maxShortfall int
		// maxExcess is the most a covered call was billed past its bytes;
		// the overhead must keep minSpare above it (CommandOverheadTokens).
		maxExcess, minSpare int
	}{
		{"claude-code", 1582, 1, 19_325, 10_337, 1951},
	}
	for _, tt := range tests {
		t.Run(tt.preset, func(t *testing.T) {
			rows := readBillSamples(t, filepath.Join("testdata", "command_usage", tt.preset+".csv"))
			if len(rows) != tt.samples {
				t.Fatalf("%d samples, want %d", len(rows), tt.samples)
			}
			misses, worst, excess := chargeGaps(rows)
			if misses > tt.maxMisses || worst > tt.maxShortfall {
				t.Fatalf("%d calls charged below the bill, worst by %d; want at most %d, by at most %d", misses, worst, tt.maxMisses, tt.maxShortfall)
			}
			if excess != tt.maxExcess || CommandOverheadTokens-excess < tt.minSpare {
				t.Fatalf("largest covered excess past the bytes = %d, want %d with %d tokens to spare", excess, tt.maxExcess, tt.minSpare)
			}
		})
	}
}

// chargeGaps compares each sample's charge with its bill: how many calls
// were charged below the bill, the worst shortfall, and the largest excess
// past the bytes among the covered calls.
func chargeGaps(rows [][4]int) (misses, worst, excess int) {
	for _, r := range rows {
		charged := commandTokens(r[0]) + r[1]
		billed := r[2] + r[3]
		if charged < billed {
			misses++
			worst = max(worst, billed-charged)
			continue
		}
		excess = max(excess, billed-r[0]-r[1])
	}
	return misses, worst, excess
}

// The comparison counts a miss, its shortfall and the covered excess
// exactly at the boundary, so a new preset's row is read right.
func TestChargeGaps(t *testing.T) {
	o := CommandOverheadTokens
	tests := []struct {
		name                      string
		rows                      [][4]int
		misses, worst, wantExcess int
	}{
		{"none", nil, 0, 0, 0},
		{"billed exactly the charge", [][4]int{{100, 10, 100 + o, 10}}, 0, 0, o},
		{"one token over the charge", [][4]int{{100, 10, 100 + o + 1, 10}}, 1, 1, 0},
		{"billed under the bytes", [][4]int{{100, 10, 5, 5}}, 0, 0, 0},
		{"worst of two misses", [][4]int{{0, 0, o + 7, 0}, {0, 0, o, 3}, {0, 0, 10, 0}}, 2, 7, 10},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, w, e := chargeGaps(tt.rows)
			if m != tt.misses || w != tt.worst || e != tt.wantExcess {
				t.Fatalf("chargeGaps = %d, %d, %d; want %d, %d, %d", m, w, e, tt.misses, tt.worst, tt.wantExcess)
			}
		})
	}
}

// readBillSamples reads stdin bytes, stdout bytes, billed input and billed
// output per call.
func readBillSamples(t *testing.T, path string) [][4]int {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cr := csv.NewReader(f)
	cr.Comment = '#'
	records, err := cr.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	var rows [][4]int
	for _, rec := range records[1:] { // header
		var row [4]int
		for i := range row {
			if row[i], err = strconv.Atoi(rec[i+1]); err != nil || row[i] < 0 {
				t.Fatalf("bad sample %v: %v", rec, err)
			}
		}
		rows = append(rows, row)
	}
	return rows
}
