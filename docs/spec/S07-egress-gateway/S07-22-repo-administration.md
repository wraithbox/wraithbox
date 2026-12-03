# S07-22 - Repository Administration

**Purpose:** The calls that administer a repository on a forge, which
`wb-proxyd` refuses for a repository of the project set too.

**Requirements:** SEC06-repo-writes, SEC05-default-deny

## Design

### The denied calls

These calls outlast the session or reach past SEC05-default-deny, so
no policy allows them (SEC06-repo-writes). They are a built-in deny of
the git hosting profile (S07-11-http-policy, "git hosting"), logged
with the rule `git-admin-denied` (S07-19-request-decisions).

`{repo}` is the API path of a repository: `/repos/{owner}/{repo}` on
`api.github.com`, `/api/v4/projects/{id}` on `gitlab.com`, and
`/api/v1/repos/{owner}/{repo}` on Gitea and Forgejo. The deny matches
`{repo}` itself, and each name below as `{repo}/{name}` with every
path under it.

| What | GitHub | GitLab | Gitea and Forgejo |
|---|---|---|---|
| repository delete and visibility change | `{repo}` itself | `{repo}` itself | `{repo}` itself |
| deploy keys and tokens | `keys` | `deploy_keys`, `deploy_tokens`, `access_tokens` | `keys` |
| hooks and push mirrors | `hooks` | `hooks`, `integrations`, `services`, `remote_mirrors` | `hooks`, `push_mirrors` |
| collaborators and members | `collaborators`, `invitations` | `members`, `invitations`, `access_requests`, `share` | `collaborators`, `teams` |
| transfer | `transfer` | `transfer` | `transfer` |
| CI variables and secrets | `actions/secrets`, `actions/variables`, `dependabot/secrets`, `codespaces/secrets`, `environments/*/secrets`, `environments/*/variables` | `variables` | `actions/secrets`, `actions/variables` |

### Methods and forms

- The deny refuses the writes `POST`, `PUT`, `PATCH` and `DELETE`,
  and allows reads, except on the CI variables and secrets: there it
  refuses every method, because a read of a variable returns its
  value.
- The deny matches as every built-in deny does: in lowercase, on the
  stem, and with an encoded `/` inside its segment
  (S07-19-request-decisions). It holds in every mode and whatever parts
  are on. It comes before the check of the project set, so a GitLab
  project named by its numeric id meets it too.

## Decisions

### A built-in deny

The administration API of a forge is a built-in deny that holds in
every mode, for a repository of the project set too.

- **Why:** a deploy key or a collaborator keeps write access after the
  session ends, and a hook or a push mirror sends what the forge holds
  to any host.
- **Rejected:** an accepted risk in T00-index, with the risk check of
  M5.2 flagging these paths.
- **Decided:** I564 (2026-11-10).

**Status:** Draft
