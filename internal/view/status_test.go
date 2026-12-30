package view

import (
	"slices"
	"testing"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
)

func TestTheOwnersAreCountedBySite(t *testing.T) {
	repo := func(web, owner string, pulls int, leftOut bool) keep.ListedRepository {
		return keep.ListedRepository{Web: web, Repo: forge.Repo{Owner: owner, LeftOut: leftOut}, Pulls: pulls, Issues: 1, Findings: 2}
	}
	got := owners([]keep.ListedRepository{repo("https://b", "team", 1, false), repo("https://a", "Me", 2, false), repo("https://a", "me", 3, false), repo("https://a", "team", 4, false), repo("https://a", "quiet", 5, true)})
	want := []Owner{
		{Site: "https://a", Owner: "Me", Repositories: 2, Pulls: 5, Issues: 2, Findings: 4},
		{Site: "https://a", Owner: "team", Repositories: 1, Pulls: 4, Issues: 1, Findings: 2},
		{Site: "https://b", Owner: "team", Repositories: 1, Pulls: 1, Issues: 1, Findings: 2},
	}
	if !slices.Equal(got, want) {
		t.Errorf("owners = %+v\nwant %+v", got, want)
	}
}
