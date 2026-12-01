package riskpath

import (
	"path"
	"strings"
)

// Rule names why a path is flagged (NFR06-explained-refusals). The
// names are stable: the summary groups by them.
type Rule string

// The rules of S08-09-risky-changes, "What is flagged".
const (
	RuleHooks           Rule = "hooks"
	RuleShellEnv        Rule = "shell-env"
	RuleBuildEntry      Rule = "build-entry"
	RuleToolchain       Rule = "toolchain"
	RulePackageScripts  Rule = "package-scripts"
	RuleAgentConfig     Rule = "agent-config"
	RuleWraithBox       Rule = "wraithbox-config"
	RuleCI              Rule = "ci"
	RuleGitBehavior     Rule = "git-behavior"
	RuleLockfile        Rule = "lockfile"
	RuleExecutable      Rule = "executable"
	RuleSubmodule       Rule = "submodule"
	RuleLinkTarget      Rule = "link-target"
	RuleCollision       Rule = "collision"
	RuleMode            Rule = "mode"
	RuleUnparseablePath Rule = "unparseable-path"
)

// Rules is every rule, in the order Check groups them.
var Rules = []Rule{
	RuleHooks, RuleShellEnv, RuleBuildEntry, RuleToolchain,
	RulePackageScripts, RuleAgentConfig, RuleWraithBox, RuleCI,
	RuleGitBehavior, RuleLockfile, RuleExecutable, RuleSubmodule,
	RuleLinkTarget, RuleCollision, RuleMode, RuleUnparseablePath,
}

// nameRule is a rule that a path matches by its name. All names are in
// key form (lower case). A name with a slash matches the last
// components of a path, so `.cargo/config.toml` matches at any depth.
// A dir matches a path that is the directory or below it, at any depth,
// so a symbolic link at the directory's name matches too. A glob
// matches the last component (path.Match).
type nameRule struct {
	rule  Rule
	names []string
	dirs  []string
	globs []string
}

// nameRules is the list of named files of S08-09-risky-changes, "What
// is flagged". Keep the two in step.
var nameRules = []nameRule{
	{
		rule: RuleHooks,
		dirs: []string{".husky", ".githooks", ".git-hooks", ".hooks", ".lefthook"},
		names: []string{
			"lefthook.yml", "lefthook.yaml", ".lefthook.yml", ".lefthook.yaml",
			"lefthook-local.yml", ".pre-commit-config.yaml", ".pre-commit-hooks.yaml",
			".overcommit.yml",
		},
	},
	{
		rule: RuleShellEnv,
		names: []string{
			".envrc", ".env", ".profile", ".bashrc", ".bash_profile", ".zshrc",
			".zshenv", ".zprofile", "flake.nix", "shell.nix",
		},
		globs: []string{".env.*"},
	},
	{
		rule: RuleBuildEntry,
		names: []string{
			"makefile", "gnumakefile", "justfile", ".justfile", "taskfile.yml",
			"taskfile.yaml", "rakefile", "gemfile", "build.gradle", "build.gradle.kts",
			"settings.gradle", "settings.gradle.kts", "cmakelists.txt", "meson.build",
			"setup.py", "setup.cfg", "pyproject.toml", "noxfile.py", "tox.ini",
			"conftest.py", "build.rs", "package.swift", "cargo.toml", "build",
			"build.bazel", "workspace", "module.bazel", ".bazelrc", "dockerfile",
			"docker-compose.yml", "compose.yaml", "vagrantfile", "brewfile",
			"go.work", ".npmrc", ".yarnrc", ".yarnrc.yml", ".pnpmfile.cjs",
			"bunfig.toml", ".cargo/config", ".cargo/config.toml",
		},
		globs: []string{"*.mk"},
	},
	{
		rule: RuleToolchain,
		dirs: []string{".mise", ".config/mise"},
		names: []string{
			".tool-versions", "mise.toml", ".mise.toml", "mise.local.toml",
			".mise.local.toml", ".config/mise.toml", ".nvmrc", ".node-version",
			".python-version", ".ruby-version", ".go-version", "rust-toolchain",
			"rust-toolchain.toml", ".sdkmanrc", ".bun-version",
		},
		globs: []string{"mise.*.toml", ".mise.*.toml"},
	},
	{
		rule: RuleAgentConfig,
		dirs: []string{
			".vscode", ".idea", ".claude", ".cursor", ".devcontainer", ".zed",
			".gemini", ".codex",
		},
		names: []string{
			"agents.md", "claude.md", "claude.local.md", "gemini.md", ".mcp.json",
			".cursorrules", "copilot-instructions.md", ".devcontainer.json",
			".dir-locals.el", ".nvim.lua", ".exrc",
		},
	},
	{
		rule: RuleWraithBox,
		dirs: []string{".wraithbox"},
	},
	{
		rule: RuleCI,
		dirs: []string{
			".github/workflows", ".github/actions", ".circleci", ".buildkite",
			".gitlab", ".azure-pipelines", ".woodpecker", ".forgejo", ".gitea",
		},
		names: []string{
			".gitlab-ci.yml", "jenkinsfile", "azure-pipelines.yml", ".travis.yml",
			"codefresh.yml", "bitbucket-pipelines.yml", "cloudbuild.yaml",
			"action.yml", "action.yaml", ".github/dependabot.yml", ".github/codeowners",
		},
	},
	{
		rule:  RuleGitBehavior,
		dirs:  []string{".git", "git~1"},
		names: []string{".gitattributes", ".gitmodules", ".lfsconfig"},
	},
	{
		rule: RuleLockfile,
		names: []string{
			"package-lock.json", "npm-shrinkwrap.json", "yarn.lock", "pnpm-lock.yaml",
			"bun.lock", "bun.lockb", "go.sum", "go.work.sum", "cargo.lock",
			"gemfile.lock", "poetry.lock", "uv.lock", "pipfile.lock",
			"package.resolved", "composer.lock", "mise.lock", "flake.lock",
			"pubspec.lock", "mix.lock",
		},
	},
}

// matchKey returns the name rules a path in key form matches, in the
// order of nameRules.
func matchKey(k string) []Rule {
	comps := strings.Split(k, "/")
	var out []Rule
	for _, r := range nameRules {
		if r.matches(comps) {
			out = append(out, r.rule)
		}
	}
	return out
}

func (r nameRule) matches(comps []string) bool {
	for _, d := range r.dirs {
		if containsSeq(comps, strings.Split(d, "/")) {
			return true
		}
	}
	for _, n := range r.names {
		if hasSuffixSeq(comps, strings.Split(n, "/")) {
			return true
		}
	}
	last := comps[len(comps)-1]
	for _, g := range r.globs {
		if ok, _ := path.Match(g, last); ok { // the globs are constants and valid
			return true
		}
	}
	return false
}

// containsSeq reports whether seq occurs in comps as consecutive
// components.
func containsSeq(comps, seq []string) bool {
	for i := 0; i+len(seq) <= len(comps); i++ {
		if equalSeq(comps[i:i+len(seq)], seq) {
			return true
		}
	}
	return false
}

func hasSuffixSeq(comps, seq []string) bool {
	return len(seq) <= len(comps) && equalSeq(comps[len(comps)-len(seq):], seq)
}

func equalSeq(a, b []string) bool {
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
