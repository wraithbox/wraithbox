package credstrip

import (
	"maps"
	"slices"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/policy/builtin"
)

// alwaysRemoved are the request headers removed on every inspected
// host, whatever its profile (S07-08-requests-and-credentials,
// "Headers").
var alwaysRemoved = []string{"Authorization", "Proxy-Authorization", "Cookie"}

// places are the credential places one profile, or one kind of git
// host, names (S07-08-requests-and-credentials, "Named places";
// X22-no-guest-credentials).
type places struct {
	// headers are the header names, which are matched without case.
	headers []string
	// params are the parameter names. #895 scans for them. Until then a
	// request to a host whose places name any is refused.
	params []string
	// paramsCaseSensitive is the case rule params are compared with.
	paramsCaseSensitive bool
}

// gitKinds are the places of each kind of git host. GitHub itself
// refuses `?access_token=`, so its kind names no parameter.
var gitKinds = map[builtin.Kind]places{
	builtin.GitHub: {headers: []string{"Authorization"}},
	builtin.GitLab: {
		headers:             []string{"Private-Token", "Job-Token", "Deploy-Token"},
		params:              []string{"private_token", "access_token", "job_token", "bearer_token"},
		paramsCaseSensitive: true,
	},
	builtin.Gitea: {params: []string{"token", "access_token"}, paramsCaseSensitive: true},
}

// modelAPI are the places of the model API profile.
var modelAPI = places{headers: []string{"Authorization", "X-Api-Key"}}

// profilePlaces are the places of each profile other than git hosting.
// The package registries profile names none.
var profilePlaces = map[builtin.Profile]places{
	builtin.ModelAPI:          modelAPI,
	builtin.PackageRegistries: {},
}

// placesFor returns the places a host of profile p and kind k names,
// and false for a profile it doesn't know, which the caller refuses
// rather than strip less than the profile asks (SEC04-no-guest-secrets).
// A git host with no kind gets the union of every kind's places, so a
// self-hosted host fails closed (S07-08-requests-and-credentials,
// "Named places").
func placesFor(p builtin.Profile, k builtin.Kind) (places, bool) {
	if p == builtin.GitHosting {
		if pl, ok := gitKinds[k]; ok {
			return pl, true
		}
		return gitUnion(), true
	}
	pl, ok := profilePlaces[p]
	return pl, ok
}

// headerNames are the request header names the step removes:
// alwaysRemoved and each one a profile names.
func headerNames() []string {
	names := slices.Clone(alwaysRemoved)
	for _, p := range slices.Sorted(maps.Keys(profilePlaces)) {
		names = appendNew(names, profilePlaces[p].headers...)
	}
	return appendNew(names, gitUnion().headers...)
}

// gitUnion is the union of every git kind's places. Its parameters are
// compared case-sensitively only when every kind's are.
func gitUnion() places {
	u := places{paramsCaseSensitive: true}
	for _, k := range slices.Sorted(maps.Keys(gitKinds)) {
		pl := gitKinds[k]
		u.headers = appendNew(u.headers, pl.headers...)
		u.params = appendNew(u.params, pl.params...)
		if len(pl.params) > 0 && !pl.paramsCaseSensitive {
			u.paramsCaseSensitive = false
		}
	}
	return u
}

// appendNew appends each of add that list doesn't hold yet.
func appendNew(list []string, add ...string) []string {
	for _, a := range add {
		if !slices.Contains(list, a) {
			list = append(list, a)
		}
	}
	return list
}
