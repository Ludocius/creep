package cli

import (
	"fmt"
	"io"
	"strings"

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

// reject counts one rejected reply.
func (st *runStats) reject(why models.Rejection) {
	if why >= models.Rejections {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	st.rejected[why]++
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
	return fmt.Sprintf("replies rejected: %d (%s)", total, strings.Join(parts, "; "))
}

// noticeRefusals says once, at the run's end, how many replies were or may
// have been refusals: the provider may not allow this use, which only the
// operator can check or change. creep never rephrases a request to get
// past one.
func (st *runStats) noticeRefusals(w io.Writer, cmd string) {
	st.mu.Lock()
	n := st.rejected[models.RejectedRefusal] + st.rejected[models.RejectedProse]
	st.mu.Unlock()
	if n == 0 {
		return
	}
	fmt.Fprintf(w, "%s: model replies that were a refusal, or prose that may be one: %d; check that the provider allows security review with this model and account, or choose another model\n", cmd, n)
}
