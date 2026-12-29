// Command releasetrain decides the maintainer's next step of a release for
// .github/workflows/release-train.yml, and refuses when a precondition is
// not met (#775, #795, ADR 0048).
//
// It only reads, through gh and the run's read-only token, and so does the
// whole workflow: the maintainer opens the release-prep pull request and
// creates the tags, with the commands the workflow prints. It keeps no
// state of its own. Each dispatch works the step out again from GitHub: the
// milestone, the review issues, what changed after the commit each of them
// covered, the release-prep pull request, the ci.yml and release.yml runs,
// the tags and the published candidate.
//
// The tag always goes to the merge commit of the release-prep pull request,
// which an admin merged, never to wherever main is by then.
//
// The steps, written to $GITHUB_OUTPUT: wait (someone or something has to
// finish first), prep, rc and final. Anything else is a refusal, exit 1,
// with nothing written.
package main
