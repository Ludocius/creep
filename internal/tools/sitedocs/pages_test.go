package sitedocs

import (
	"os"
	"strings"
	"testing"
)

// Protection (#460, threat model S11): the site deploys only from main,
// only the deploy job can write to Pages or mint an OIDC token, and every
// action is pinned. The live workflow passes; each broken copy fails.
func TestPagesWorkflowDeploysOnlyFromMain(t *testing.T) {
	data, err := os.ReadFile("../../../" + PagesWorkflow)
	if err != nil {
		t.Fatal(err)
	}
	live := string(data)
	if problems := PagesProblems(data); len(problems) > 0 {
		t.Fatalf("%s:\n%s", PagesWorkflow, strings.Join(problems, "\n"))
	}
	deployIf := "    if: " + mainOnly + "\n    runs-on"
	cases := []struct{ name, old, new, want string }{
		{"top-level token", "\npermissions: {}\n", "\npermissions:\n  contents: read\n", "top-level permissions"},
		{"no top-level permissions", "\npermissions: {}\n", "\n", "top-level permissions"},
		{"pull_request_target", "  workflow_dispatch:\n", "  workflow_dispatch:\n  pull_request_target:\n", "trigger pull_request_target"},
		{"workflow_run", "  workflow_dispatch:\n", "  workflow_dispatch:\n  workflow_run:\n    workflows: [CI]\n", "trigger workflow_run"},
		{"push on any branch", "    branches: [main]\n", "    branches: [\"**\"]\n", "main only"},
		{"deploy from a pull request", deployIf, "    if: github.ref == 'refs/heads/main'\n    runs-on", "deploys without"},
		{"deploy from any branch", deployIf, "    runs-on", "deploys without"},
		{"pages write on build", "    permissions:\n      contents: read\n", "    permissions:\n      contents: read\n      pages: write\n", "exactly pages"},
		{"write token on build", "    permissions:\n      contents: read\n", "    permissions:\n      contents: write\n", "contents: read"},
		{"extra grant on deploy", "      id-token: write\n", "      id-token: write\n      contents: write\n", "exactly pages"},
		{"checkout keeps credentials", "          persist-credentials: false\n", "          persist-credentials: true\n", "persist-credentials"},
		{"action on a tag", "actions/deploy-pages@368f82528645a54fb793d4d04e342629a3f51346", "actions/deploy-pages@v5", "not pinned"},
		{"other step on deploy", "      - id: deployment\n", "      - run: echo extra\n      - id: deployment\n", "runs only actions/deploy-pages"},
		{"a secret", "          path: website/build\n", "          path: website/build\n          token: ${{ secrets.PAT }}\n", "names a secret"},
		{"cancels a deploy on main", "  cancel-in-progress: ${{ github.event_name == 'pull_request' }}\n", "  cancel-in-progress: true\n", "cancel a deploy"},
		{"deploy outside github-pages", "      name: github-pages\n", "      name: production\n", "outside the github-pages"},
		{"deploy without environment", "    environment:\n      name: github-pages\n      url: ${{ steps.deployment.outputs.page_url }}\n", "", "outside the github-pages"},
		{"not YAML", "jobs:\n", "jobs: [\n", "pages.yml"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(live, tc.old) {
				t.Fatalf("the live workflow no longer holds %q; update this case", tc.old)
			}
			broken := strings.Replace(live, tc.old, tc.new, 1)
			problems := PagesProblems([]byte(broken))
			if !strings.Contains(strings.Join(problems, "\n"), tc.want) {
				t.Fatalf("problems = %q, want one containing %q", problems, tc.want)
			}
		})
	}
}
