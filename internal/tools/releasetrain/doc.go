// Command releasetrain decides the next step of a release for
// .github/workflows/release-train.yml, and refuses when a precondition is
// not met (#775, ADR 0048).
//
// It only reads, through gh and the run's read-only token, and holds no
// credential that writes: the workflow's later jobs, each in the
// release-tag environment, open the pull request or create the tag it names.
// It keeps no state of its own. Each run works the step out again from
// GitHub: the milestone, the review issues, what changed after the commit
// each of them covered, the App's release-prep pull
// request, the ci.yml and release.yml runs, the tags and the published
// candidate. So a run that failed, or was never started, is finished by
// dispatching the version again.
//
// Two ways in, one set of checks. A maintainer dispatches a version (-version
// and -actor), which may open the release-prep pull request; a finished CI or
// Release run on main names only its commit (-sha), which does nothing unless
// that commit is the merge of a release-prep pull request the App opened and
// an admin merged. The tag always goes to that merge commit, never to
// wherever main is by then.
//
// The steps, written to $GITHUB_OUTPUT: none (not a release), wait (someone
// or something has to finish first), prep, rc and final. Anything else is a
// refusal, exit 1, with nothing written.
package main
