package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/models"
)

// rejectionWords names each reason a reply was rejected, in creep's own
// words: nothing of the reply is kept (#827).
var rejectionWords = [models.Rejections]string{
	models.RejectedNotJSON: "not valid JSON",
	models.RejectedCutOff:  "cut off",
	models.RejectedRefusal: "marked a refusal",
	models.RejectedProse:   "answered in prose, possibly a refusal",
	models.RejectedSchema:  "outside the schema",
}

// callFailed reports a call to count as failed: an error, a status other
// than 200, or a sent call whose CLI reported an error though it exited 0,
// which spent its tokens all the same (#834).
func (st *runStats) callFailed(r *gateway.Reply, err error, sent bool) bool {
	if !succeeded(r, err) {
		return true
	}
	return sent && st.commandReported != nil && st.commandReported(r.Body)
}

func (st *runStats) addFailed() {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.failed++
}

// reject counts one rejected reply, and apart one the cache served: the
// model did not give that answer now (#832 review T2).
func (st *runStats) reject(why models.Rejection, cached bool) {
	if why >= models.Rejections {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	st.rejected[why]++
	if !cached {
		return
	}
	st.staleRejected++
	if why == models.RejectedRefusal || why == models.RejectedProse {
		st.staleRefusals++
	}
}

// rejectedLocked is the --stats line of the rejected replies, "" for none.
func (st *runStats) rejectedLocked() string {
	total := 0
	var parts []string
	for why, n := range st.rejected {
		if n > 0 {
			total += n
			parts = append(parts, fmt.Sprintf("%d %s", n, rejectionWords[why]))
		}
	}
	if total == 0 {
		return ""
	}
	from := ""
	if st.staleRejected > 0 {
		from = fmt.Sprintf(", %d of them from .creep/cache", st.staleRejected)
	}
	return fmt.Sprintf("replies rejected: %d%s (%s)", total, from, strings.Join(parts, "; "))
}

// noticeRefusals says once, at the run's end, how many replies were or may
// have been refusals: the provider may not allow this use, which only the
// operator can check or change. creep never rephrases a request to get
// past one.
func (st *runStats) noticeRefusals(w io.Writer, cmd string) {
	st.mu.Lock()
	n := st.rejected[models.RejectedRefusal] + st.rejected[models.RejectedProse]
	stale := st.staleRefusals
	st.mu.Unlock()
	if n == 0 {
		return
	}
	again := ""
	if stale > 0 {
		again = fmt.Sprintf(". Served from .creep/cache and not asked again: %d; creep scan --record sends every call again", stale)
	}
	fmt.Fprintf(w, "%s: model replies that were a refusal, or prose that may be one: %d; check that the provider allows security review with this model and account, or choose another model%s\n", cmd, n, again)
}
