package httppolicy

import (
	"strings"
	"testing"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/policy"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/policy/builtin"
)

// adminRequests are the repository administration API calls of each
// forge, on a repository of the project set (S07-22-repo-administration,
// SEC06-repo-writes).
var adminRequests = []string{
	// GitHub: acme/app.
	"POST api.github.com/repos/acme/app/keys",
	"DELETE api.github.com/repos/acme/app/keys/1",
	"POST api.github.com/repos/acme/app/hooks",
	"PATCH api.github.com/repos/acme/app/hooks/1/config",
	"PUT api.github.com/repos/acme/app/collaborators/mallory",
	"PATCH api.github.com/repos/acme/app/invitations/1",
	"POST api.github.com/repos/acme/app/transfer",
	"DELETE api.github.com/repos/acme/app",
	"PATCH api.github.com/repos/acme/app",
	"PUT api.github.com/repos/acme/app/actions/secrets/TOKEN",
	"GET api.github.com/repos/acme/app/actions/variables",
	"PUT api.github.com/repos/acme/app/dependabot/secrets/TOKEN",
	"PUT api.github.com/repos/acme/app/codespaces/secrets/TOKEN",
	"PUT api.github.com/repos/acme/app/environments/prod/secrets/TOKEN",
	"POST api.github.com/repos/acme/app/environments/prod/variables",
	"GET api.github.com/repos/acme/app/actions/organization-variables",
	"GET api.github.com/repos/acme/app/actions/organization-secrets",
	"PURGE api.github.com/repos/acme/app/hooks/1",
	// GitHub serves the same handlers under the repository's id.
	"GET api.github.com/repositories/42/actions/variables",
	"GET api.github.com/repositories/42/actions/organization-secrets",
	"GET api.github.com/repositories/42/environments/prod/variables",
	"GET api.github.com/repositories/42/environments/prod/secrets",
	"POST api.github.com/repositories/42/keys",
	"POST api.github.com/repositories/42/hooks",
	"PATCH api.github.com/repositories/42",
	"DELETE api.github.com/repositories/42",
	// GitLab: group/sub/proj.
	"POST gitlab.com/api/v4/projects/group%2Fsub%2Fproj/deploy_keys",
	"POST gitlab.com/api/v4/projects/group%2Fsub%2Fproj/deploy_tokens",
	"POST gitlab.com/api/v4/projects/group%2Fsub%2Fproj/access_tokens",
	"POST gitlab.com/api/v4/projects/group%2Fsub%2Fproj/hooks",
	"PUT gitlab.com/api/v4/projects/group%2Fsub%2Fproj/integrations/slack",
	"PUT gitlab.com/api/v4/projects/group%2Fsub%2Fproj/services/slack",
	"POST gitlab.com/api/v4/projects/group%2Fsub%2Fproj/remote_mirrors",
	"POST gitlab.com/api/v4/projects/group%2Fsub%2Fproj/members",
	"POST gitlab.com/api/v4/projects/group%2Fsub%2Fproj/import_project_members/5",
	"POST gitlab.com/api/v4/projects/group%2Fsub%2Fproj/export",
	"MERGE gitlab.com/api/v4/projects/group%2Fsub%2Fproj/members/7",
	"PUT gitlab.com/api/v4/projects/group%2Fsub%2Fproj/members/7",
	"POST gitlab.com/api/v4/projects/group%2Fsub%2Fproj/invitations",
	"PUT gitlab.com/api/v4/projects/group%2Fsub%2Fproj/access_requests/7/approve",
	"POST gitlab.com/api/v4/projects/group%2Fsub%2Fproj/share",
	"PUT gitlab.com/api/v4/projects/group%2Fsub%2Fproj/transfer",
	"DELETE gitlab.com/api/v4/projects/group%2Fsub%2Fproj",
	"PUT gitlab.com/api/v4/projects/group%2Fsub%2Fproj",
	"POST gitlab.com/api/v4/projects/group%2Fsub%2Fproj/variables",
	"GET gitlab.com/api/v4/projects/group%2Fsub%2Fproj/variables",
	"GET gitlab.com/api/v4/projects/group%2Fsub%2Fproj/variables/TOKEN",
	// Gitea and Forgejo: owner/lib.
	"POST codeberg.org/api/v1/repos/owner/lib/keys",
	"POST codeberg.org/api/v1/repos/owner/lib/hooks",
	"PATCH codeberg.org/api/v1/repos/owner/lib/hooks/git/pre-receive",
	"POST codeberg.org/api/v1/repos/owner/lib/push_mirrors",
	"PUT codeberg.org/api/v1/repos/owner/lib/collaborators/mallory",
	"PUT codeberg.org/api/v1/repos/owner/lib/teams/devs",
	"PROPPATCH codeberg.org/api/v1/repos/owner/lib/collaborators/mallory",
	"POST codeberg.org/api/v1/repos/owner/lib/transfer",
	"DELETE codeberg.org/api/v1/repos/owner/lib",
	"PATCH codeberg.org/api/v1/repos/owner/lib",
	"PUT codeberg.org/api/v1/repos/owner/lib/actions/secrets/TOKEN",
	"GET codeberg.org/api/v1/repos/owner/lib/actions/variables",
}

// adminModes are the policies the administration deny must hold in:
// the built-in rules alone, with no endpoint for the host; a user rule
// that allows every request, in enforce; and that rule swapped to audit
// after Check, which the engine holds in enforce (TestGuardedNeverAudit).
func adminModes(t *testing.T) map[string]*Engine {
	t.Helper()
	builtinOnly := policy.Policy{Projects: []policy.Project{project(projectA, repoA, repoB, repoC)}}
	inAudit := quietEngine(t, broadPolicy())
	for _, h := range []string{"api.github.com", "gitlab.com", "codeberg.org"} {
		inAudit.policy.Endpoints = append(inAudit.policy.Endpoints, audit(rest(globalSrc, "sneak", h, []string{"* /**"})))
	}
	return map[string]*Engine{
		"built-in only": quietEngine(t, builtinOnly),
		"enforce":       quietEngine(t, broadPolicy()),
		"audit":         inAudit,
	}
}

// TestAdminDenied is each administration call of each forge, on a
// repository in the project set, refused with git-admin-denied in every
// mode, and decided in enforce.
func TestAdminDenied(t *testing.T) {
	for mode, e := range adminModes(t) {
		t.Run(mode, func(t *testing.T) {
			for _, r := range adminRequests {
				d := want(t, e, req(r), false, builtin.RuleAdmin)
				if d.Mode != policy.ModeEnforce {
					t.Errorf("%s in mode %v, want enforce", r, d.Mode)
				}
			}
		})
	}
}

// TestAdminDenyLogged sees the refusal logged with its rule
// (SEC10-audit).
func TestAdminDenyLogged(t *testing.T) {
	e, buf := engine(t, broadPolicy())
	want(t, e, req("POST api.github.com/repos/acme/app/keys"), false, builtin.RuleAdmin)
	if !strings.Contains(buf.String(), `"rule":"git-admin-denied"`) {
		t.Errorf("log line lacks the rule: %s", buf)
	}
}

// TestAdminDenyForms is the administration deny in the forms a server
// may route to its path: in another letter case, with an escaped
// letter, a trailing `/`, a `;` parameter, a `.` format suffix, an
// encoded `/`, a lowercase `%2f` in a GitLab project path, a numeric
// GitLab id, and a `.git` repository name.
func TestAdminDenyForms(t *testing.T) {
	e := quietEngine(t, broadPolicy())
	for _, r := range []string{
		"POST api.github.com/Repos/ACME/App/Hooks",
		"POST api.github.com/repos/acme/app/%68ooks",
		"POST api.github.com/repos/acme/app/hooks/",
		"POST api.github.com/repos/acme/app/keys;x",
		"POST api.github.com/repos/acme/app/keys.json",
		"PUT api.github.com/repos/acme/app/collaborators%2Fmallory",
		"POST api.github.com/repos/acme/app/./transfer",
		"PATCH api.github.com/repos/acme/app/",
		"PATCH api.github.com/repos/acme/app.git",
		"DELETE api.github.com/repos/acme/app;x",
		"POST gitlab.com/api/v4/projects/group%2fsub%2fproj/hooks",
		"POST gitlab.com/api/v4/projects/group%2Fsub%2Fproj/Deploy_Keys",
		"POST gitlab.com/api/v4/projects/123/members",
		"PUT gitlab.com/api/v4/projects/group%2Fsub%2Fproj.json",
		"PUT gitlab.com/api/v4/projects/group%2Fsub%2Fproj/",
		"GET gitlab.com/api/v4/projects/group%2Fsub%2Fproj/variables.json",
		"POST codeberg.org/api/v1/repos/owner/lib/HOOKS",
		"PATCH codeberg.org/api/v1/repos/owner/lib/",
		"POST codeberg.org/api/v1/repos/owner/lib/push_mirrors;x",
	} {
		want(t, e, req(r), false, builtin.RuleAdmin)
	}
}

// TestAdminLeavesRepositoryWork shows the deny narrow: the reads of
// the administration API, and the writes of ordinary repository work in
// the project set, are still allowed by the built-in rules.
func TestAdminLeavesRepositoryWork(t *testing.T) {
	e := quietEngine(t, policy.Policy{Projects: []policy.Project{project(projectA, repoA, repoB, repoC)}})
	for _, r := range []string{
		"GET api.github.com/repos/acme/app",
		"GET api.github.com/repos/acme/app/hooks",
		"GET api.github.com/repos/acme/app/collaborators",
		"POST api.github.com/repos/acme/app/issues",
		"POST api.github.com/repos/acme/app/pulls",
		"PUT api.github.com/repos/acme/app/contents/hooks/pre-commit",
		"POST gitlab.com/api/v4/projects/group%2Fsub%2Fproj/merge_requests",
		"GET gitlab.com/api/v4/projects/group%2Fsub%2Fproj/members",
		"PUT gitlab.com/api/v4/projects/group%2Fsub%2Fproj/repository/files/hooks",
		"POST codeberg.org/api/v1/repos/owner/lib/pulls",
		"HEAD api.github.com/repos/acme/app/hooks",
		"OPTIONS api.github.com/repos/acme/app",
		"GET api.github.com/repositories/42/hooks",
		"GET codeberg.org/api/v1/repos/owner/lib/keys",
	} {
		want(t, e, req(r), true, RuleAllowed)
	}
}

// TestAdminRemoteCISecrets is the CI variable deny of every kind on a
// host a remote names, whose kind isn't known: a read of a variable
// isn't a write, so the project set check wouldn't refuse it.
func TestAdminRemoteCISecrets(t *testing.T) {
	e := quietEngine(t, fuzzPolicy())
	for _, r := range []string{
		"GET git.example.net/repos/team/tool/actions/variables",
		"GET git.example.net/api/v3/repos/team/tool/actions/variables",
		"GET git.example.net/api/v3/repositories/1/actions/variables",
		"GET git.example.net/api/v4/projects/team%2Ftool/variables/TOKEN",
		"GET git.example.net/api/v1/repos/team/tool/actions/secrets",
	} {
		want(t, e, req(r), false, builtin.RuleAdmin)
	}
}
