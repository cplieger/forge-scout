// Package findings reads the open security findings of a repository, at GitHub
// and at GitLab, as one kind of fact.
package findings

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
	github "github.com/cplieger/forgeapi/v3/github/security"
	gitlab "github.com/cplieger/forgeapi/v3/gitlab/security"
)

// Source reads findings for a round.
type Source struct{}

// Kinds are those c's site can have.
func (Source) Kinds(c *forgeapi.Client) []forge.FindingKind {
	switch c.Caps().Family {
	case forgeapi.FamilyGitLab:
		return []forge.FindingKind{forge.FindingCode, forge.FindingDependency, forge.FindingSecret}
	case forgeapi.FamilyGitHub:
		var kinds []forge.FindingKind
		for _, k := range []struct {
			kind    forge.FindingKind
			feature github.Feature
		}{{forge.FindingCode, github.FeatureCodeScanning}, {forge.FindingDependency, github.FeatureDependabot}, {forge.FindingSecret, github.FeatureSecretScanning}} {
			if s, _ := github.Offered(c, k.feature); s != forgeapi.SupportNo {
				kinds = append(kinds, k.kind)
			}
		}
		return kinds
	}
	return nil
}

var (
	atGitHub = map[forge.FindingKind]github.Class{forge.FindingCode: github.ClassCode, forge.FindingDependency: github.ClassDependency, forge.FindingSecret: github.ClassSecret}
	atGitLab = map[forge.FindingKind]gitlab.Class{forge.FindingCode: gitlab.ClassCode, forge.FindingDependency: gitlab.ClassDependency, forge.FindingSecret: gitlab.ClassSecret}
)

// List reads the open findings of each ask. Of is the repository's address.
func (Source) List(ctx context.Context, r *sites.Reader, asks []sites.FindingsAsk) []sites.List[forge.Finding] {
	return sites.Each(ctx, asks, func(a sites.FindingsAsk) sites.List[forge.Finding] {
		ref, err := r.Ref(&a.Repo)
		if err != nil {
			return sites.Refused[forge.Finding](a.Repo.Ref, err)
		}
		if ref.Family == forgeapi.FamilyGitHub {
			return fromGitHub(ctx, r.Client(), ref, &a)
		}
		l := sites.List[forge.Finding]{Of: a.Repo.Ref, Asked: time.Now()}
		all, err := gitlab.ListFindings(ctx, r.Client(), gitlab.ProjectScope(ref), atGitLab[a.Kind], nil)
		if err != nil {
			return sites.Refused[forge.Finding](a.Repo.Ref, err)
		}
		for i := range all.Items {
			l.Rows = append(l.Rows, ofGitLab(&all.Items[i], a.Kind, a.Repo.ForgeID))
		}
		if all.Coverage != gitlab.CoverageComplete {
			l.Cut = sites.NotProven
		}
		return l
	})
}

// generic are the secrets that GitHub lists only where they are asked for by
// name (https://docs.github.com/en/code-security/secret-scanning/introduction/supported-secret-scanning-patterns,
// read on 28 December 2026).
var generic = []string{
	"ec_private_key", "generic_private_key", "http_basic_authentication_header", "http_bearer_authentication_header", "mongodb_connection_string",
	"mysql_connection_url", "openssh_private_key", "pgp_private_key", "postgres_connection_string", "rsa_private_key", "password",
}

func fromGitHub(ctx context.Context, c *forgeapi.Client, ref forgeapi.RepoRef, a *sites.FindingsAsk) sites.List[forge.Finding] {
	walk := func(filter *github.Filter) sites.List[forge.Finding] {
		return sites.Walk(ctx, a.Repo.Ref, func(f *github.Finding) forge.Finding { return ofGitHub(f, a.Kind, a.Repo.ForgeID) },
			func(ctx context.Context, opts ...forgeapi.ListOption) (forgeapi.Page[github.Finding], error) {
				return github.ListFindings(ctx, c, ref, atGitHub[a.Kind], filter, opts...)
			})
	}
	l := walk(nil)
	if a.Kind == forge.FindingSecret && l.Whole() {
		more := walk(&github.Filter{Secret: github.SecretFilter{Types: generic}})
		l.Cut = more.Cut
		for i := range more.Rows {
			if !slices.ContainsFunc(l.Rows, func(f forge.Finding) bool { return f.ID == more.Rows[i].ID }) {
				l.Rows = append(l.Rows, more.Rows[i])
			}
		}
	}
	return l
}

// Ended asks for one finding that a list of this round lacks, and reports that it is
// closed or gone. An answer that proves neither is no end.
func (Source) Ended(ctx context.Context, r *sites.Reader, a sites.FindingsAsk, id string) (bool, error) {
	ref, err := r.Ref(&a.Repo)
	if err != nil {
		return false, err
	}
	if ref.Family == forgeapi.FamilyGitHub {
		p, failed := github.ConfirmFinding(ctx, r.Client(), ref, atGitHub[a.Kind], id)
		if fe, ok := errors.AsType[*forgeapi.Error](failed); ok && a.Kind == forge.FindingSecret && fe.Code == forgeapi.CodeAnswerAmbiguous {
			// The repository showed its list just now, so what is not there is gone.
			return true, nil
		}
		return p == github.PresenceClosed || p == github.PresenceGone, failed
	}
	p, err := gitlab.ConfirmFinding(ctx, r.Client(), id)
	return p == gitlab.PresenceClosed || p == gitlab.PresenceGone, err
}

// secretScanners are tools that find nothing but secrets and hand them in as
// code scanning alerts, most without a severity.
var secretScanners = []string{"gitleaks", "trufflehog", "detect-secrets", "ggshield", "gitguardian", "nosey parker", "kingfisher", "secretlint"}

func ofGitHub(f *github.Finding, kind forge.FindingKind, repo int64) forge.Finding {
	out := forge.Finding{
		Created: f.CreatedAt, Updated: f.UpdatedAt, Kind: kind, ID: f.ID, Tool: f.Tool.Name, Rule: f.Rule.ID, Title: f.Rule.Summary, Place: place(f.Location.Path, f.Location.StartLine),
		URL: f.WebURL, Severity: severity(f.Severity, githubSeverities), Rated: f.SecurityRated, RepoID: repo,
		Leaked: kind == forge.FindingSecret || slices.Contains(f.Rule.Tags, "secret") || slices.Contains(secretScanners, strings.ToLower(f.Tool.Name)),
	}
	if out.Leaked {
		// Nobody knows what a tool writes into its words about a secret.
		out.Title = ""
	}
	switch kind {
	case forge.FindingDependency:
		out.Package, out.Place = f.Package.Name, f.Package.Manifest
	case forge.FindingSecret:
		out.Tool, out.Rule = f.Secret.Provider, f.Secret.Kind
		out.Works = map[github.Validity]forge.Known{github.ValidityActive: forge.Yes, github.ValidityInactive: forge.No}[f.Secret.Validity]
	}
	return out
}

func ofGitLab(f *gitlab.Finding, kind forge.FindingKind, repo int64) forge.Finding {
	out := forge.Finding{
		Created: f.DetectedAt, Updated: f.UpdatedAt, Kind: kind, ID: f.ID, Tool: f.Scanner, Rule: f.Identifier, Title: f.Title, Place: place(f.File, f.StartLine),
		URL: f.WebURL, Severity: severity(f.Severity, gitlabSeverities), Rated: true, RepoID: repo,
		Leaked: kind == forge.FindingSecret,
	}
	switch kind {
	case forge.FindingDependency:
		out.Package, out.Place = f.Package, f.Manifest
	case forge.FindingSecret:
		out.Rule, out.Title = f.SecretKind, ""
		out.Works = map[gitlab.Validity]forge.Known{gitlab.ValidityActive: forge.Yes, gitlab.ValidityInactive: forge.No}[f.Validity]
	}
	return out
}

func place(file string, line int) string {
	if file == "" || line < 1 {
		return file
	}
	return fmt.Sprintf("%s:%d", file, line)
}

var (
	githubSeverities = map[github.Severity]forge.Severity{
		github.SeverityCritical: forge.SeverityCritical, github.SeverityHigh: forge.SeverityHigh, github.SeverityMedium: forge.SeverityMedium,
		github.SeverityLow: forge.SeverityLow, github.SeverityInfo: forge.SeverityInfo,
	}
	gitlabSeverities = map[gitlab.Severity]forge.Severity{
		gitlab.SeverityCritical: forge.SeverityCritical, gitlab.SeverityHigh: forge.SeverityHigh, gitlab.SeverityMedium: forge.SeverityMedium,
		gitlab.SeverityLow: forge.SeverityLow, gitlab.SeverityInfo: forge.SeverityInfo,
	}
)

func severity[S comparable](s S, of map[S]forge.Severity) forge.Severity {
	if v, ok := of[s]; ok {
		return v
	}
	return forge.SeverityUnknown
}
