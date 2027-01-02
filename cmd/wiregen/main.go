// Command wiregen writes the API's OpenAPI document and its reference pages from
// the table that serves the calls. Run it from the module root.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/cplieger/access/account"
	"github.com/cplieger/forge-scout/internal/accounts"
	"github.com/cplieger/forge-scout/internal/act"
	"github.com/cplieger/forge-scout/internal/backups"
	"github.com/cplieger/forge-scout/internal/connections"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forge-scout/internal/settings"
	"github.com/cplieger/forge-scout/internal/status"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/forge-scout/internal/view"
	"github.com/cplieger/forge-scout/internal/wirespec"
	"github.com/cplieger/forgeapi/forgewire"
	"github.com/cplieger/go/chartdata/v2"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/measure/v3"
	"github.com/cplieger/go/storewire/backupapi"
	"github.com/cplieger/go/storewire/needsapi"
	"github.com/cplieger/go/storewire/settingsapi"
	"github.com/cplieger/go/wiregen/v3"
)

func main() {
	if err := generate(context.Background(), "."); err != nil {
		fmt.Fprintln(os.Stderr, "wiregen:", err)
		os.Exit(1)
	}
}

// generate writes every file below root.
func generate(ctx context.Context, root string) error {
	conns, err := connections.New(&connections.Config{Store: keep.New(nil), Keys: &sealed.Sealer{}, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		return err
	}
	rounds := poll.NewRounds(&poll.Config{})
	calls, err := conns.Calls(rounds.Standing, rounds.Judge)
	if err != nil {
		return err
	}
	chosen, err := settings.New()
	if err != nil {
		return err
	}
	here, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	files, err := store.Closed(&store.Config{Data: here, Version: "0.0.0", Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		return err
	}
	nobody := func(context.Context) string { return "" }
	kept, err := backups.Calls(&backups.Config{Files: files, Section: chosen.Backups(), Who: nobody, Restart: func() {}})
	if err != nil {
		return err
	}
	signIn, _, err := accounts.SignIn(&accounts.WayIn{})
	if err != nil {
		return err
	}
	choices, err := signIn.Adapter(&account.Service{}, chosen.Set(nobody, func(context.Context, string) bool { return false }, kept, kept.Apply, conns.Table()))
	if err != nil {
		return err
	}
	waits, err := view.NewNeeds(files.Set, func(context.Context) ([]health.Condition, []string, error) { return nil, nil, nil }, func(context.Context) (int64, string) { return 0, "" })
	if err != nil {
		return err
	}
	calls = append(calls, rounds.Calls(), (&view.View{}).Calls(), waits.Adapter(), (&act.Service{}).Calls(), choices, kept.Adapter())
	// access's calls are served, and stand in the document once its types can.
	table, err := httpwire.Derive(wirespec.Table(nil, calls...), func(httpwire.Access) []errcode.Code { return nil })
	if err != nil {
		return err
	}
	r := wiregen.Registry{
		Table: table,
		OpenAPI: wiregen.OpenAPIInfo{
			Title:       "forge-scout",
			Description: "What waits for you across your forges: pull requests, issues, failing workflows and security findings, and what you can do about each.",
		},
		TSNames: map[wiregen.Type]string{
			wiregen.TypeRef[settings.Level](): "LogLevel", wiregen.TypeRef[settings.Form](): "LogForm", wiregen.TypeRef[needsapi.Level](): "NeedLevel", wiregen.TypeRef[httpwire.Condition[status.ConditionCode]](): "Condition",
			// These have names that others of forge-scout's own calls have too.
			wiregen.TypeRef[backupapi.Change](): "BackupChange", wiregen.TypeRef[backupapi.Run](): "BackupRun", wiregen.TypeRef[backupapi.Condition](): "BackupCondition",
			wiregen.TypeRef[backupapi.Outcome](): "BackupOutcome", wiregen.TypeRef[backupapi.State](): "BackupState", wiregen.TypeRef[backupapi.Settings](): "BackupSettings",
		},
		Enums: []wiregen.EnumRef{
			wiregen.StringEnum[connections.Credential](), wiregen.StringEnum[connections.State](), wiregen.StringEnum[connections.RoundStep](), wiregen.StringEnum[connections.Whose](),
			wiregen.StringEnum[view.Reason](), wiregen.StringEnum[view.NeedCode](), wiregen.StringEnum[needsapi.Level](), wiregen.StringEnum[view.Subject](), wiregen.StringEnum[view.Severity](),
			wiregen.StringEnum[view.Known](), wiregen.StringEnum[view.Result](), wiregen.StringEnum[view.Sort](), wiregen.StringEnum[view.Trigger](), wiregen.StringEnum[view.Switch](), wiregen.StringEnum[view.FindingKind](),
			wiregen.StringEnum[act.Outcome](), wiregen.StringEnum[status.ConditionCode](), wiregen.StringEnum[health.Level](), wiregen.StringEnum[health.FactKind](), wiregen.StringEnum[view.SplitBy](), wiregen.StringEnum[view.OpenOf](), wiregen.StringEnum[chartdata.FrameType](), wiregen.StringEnum[chartdata.FrameAxis](), wiregen.StringEnum[measure.ReadState](), wiregen.StringEnum[act.JobKind](), wiregen.StringEnum[act.JobState](), wiregen.StringEnum[act.StepResult](), wiregen.StringEnum[act.Verb](), wiregen.StringEnum[act.MergeVerb](), wiregen.StringEnum[act.TargetKind](), wiregen.StringEnum[view.Method](), wiregen.StringEnum[view.Feature](), wiregen.StringEnum[view.Offered](), wiregen.StringEnum[view.Missing](), wiregen.StringEnum[view.QueueState](), wiregen.StringEnum[act.MergePath](), wiregen.StringEnum[act.ItemState](), wiregen.StringEnum[settings.RuleKind](), wiregen.StringEnum[settings.RuleDraft](), wiregen.StringEnum[settings.Level](), wiregen.StringEnum[settings.Form](), wiregen.StringEnum[settingsapi.SecretState](), wiregen.StringEnum[settingsapi.Effect](),
			wiregen.StringEnum[backupapi.Trouble](), wiregen.StringEnum[backupapi.Outcome](), wiregen.StringEnum[backupapi.Replacer](), wiregen.StringEnum[backupapi.Refused](), wiregen.StringEnum[backupapi.Why](), wiregen.StringEnum[backupapi.Condition](),
			wiregen.StringEnum[forgewire.Support](), wiregen.StringEnum[forgewire.TokenKind](), wiregen.StringEnum[forgewire.EvidenceSource](), wiregen.StringEnum[forgewire.OwnerKind](),
			wiregen.StringEnum[forgewire.Family](), wiregen.StringEnum[forgewire.Product](), wiregen.StringEnum[forgewire.DeviceStatus](),
		},
	}
	at := func(p string) string { return filepath.Join(root, filepath.FromSlash(p)) }
	return r.Generate(ctx, wiregen.WithOpenAPIFiles(at("docs/openapi.json")),
		wiregen.WithReferenceFiles(at("docs/api-reference.html"), at("docs/api-reference.md")), wiregen.WithRequireJSONTags(true))
}
