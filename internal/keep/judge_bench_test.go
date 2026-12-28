package keep_test

import (
	"fmt"
	"testing"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/needs"
)

// BenchmarkJudge judges a site of 500 repositories with 400 runs each, half of
// them on the default branch and a tenth not ended.
func BenchmarkJudge(b *testing.B) {
	s, err := keep.Open(b.Context(), b.TempDir(), "4.0.0", nil)
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = s.Close(b.Context()) }()
	site, err := s.Site(b.Context(), "github", "https://github.com")
	if err != nil {
		b.Fatal(err)
	}
	conn, err := s.Connection(b.Context(), site)
	if err != nil {
		b.Fatal(err)
	}
	var repos []forge.Repo
	var runs []forge.Run
	for r := range int64(500) {
		repos = append(repos, forge.Repo{ForgeID: r + 1, Ref: fmt.Sprint("v1.", r), Path: fmt.Sprint("me/", r), Owner: "me", DefaultBranch: "main"})
		for n := range int64(400) {
			run := ran(n+1, "main", forge.VerdictPassing, forge.TriggerOther)
			run.RepoID, run.Workflow, run.Created, run.Started = r+1, fmt.Sprintf("w%d.yaml", n%5), at(int(n)), at(int(n))
			if n%2 == 1 {
				run.Branch, run.Trigger = fmt.Sprint("b", n%40), forge.TriggerPullRequest
			}
			if n%10 == 1 {
				run.Verdict = forge.VerdictPending
			}
			runs = append(runs, run)
		}
	}
	if err := s.SaveRepositories(b.Context(), site, conn, "me", at(0), repos); err != nil {
		b.Fatal(err)
	}
	if _, err := s.SaveRuns(b.Context(), site, at(0), runs); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, _, err := s.Judge(b.Context(), site, at(500), func(all *keep.Stand) []needs.Waiting {
			branches := map[int64][]string{}
			for i := range all.Repositories {
				branches[all.Repositories[i].ForgeID] = []string{"main"}
			}
			return needs.Runs(needs.Judge(all.Runs, branches, nil, at(500)), needs.HeldRuns(all.Runs, nil))
		}); err != nil {
			b.Fatal(err)
		}
	}
}
