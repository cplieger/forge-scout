package wirespec

import (
	"context"

	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/go/chartdata/v2"
	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/measure/v3"
)

type none = httpwire.None

// Fakes binds every row of Table to the answer forge-scout gives with no
// connection and nothing stored: empty lists, unread counts and frames,
// and the unknown-id refusal on each row naming an id. A stage that builds
// a row's slice binds its own handler in that row's place.
func Fakes() []httpwire.Binding {
	return []httpwire.Binding{
		httpwire.DocumentBinding("api.document.get"),
		httpwire.ReferenceBinding("api.reference.get"),
		httpwire.APICatalogBinding("api.catalog.get"),
		httpwire.Bind("status.get", fakeStatus),
		httpwire.Bind("status.codes.get", func(context.Context, httpwire.Call[none, none, none, none]) (wire.ConditionCodes, error) {
			return wire.ConditionCodes{}, nil
		}),
		httpwire.Bind("needs.list", fakeNeeds),
		httpwire.Bind("pulls.list", emptyList[wire.PullQuery, wire.PullList](func(m wire.ListMeta) wire.PullList { return wire.PullList{ListMeta: m} })),
		httpwire.Bind("pulls.get", unknown[wire.PullDetail](wire.CodeItemUnknown)),
		httpwire.Bind("issues.list", emptyList[wire.IssueQuery, wire.IssueList](func(m wire.ListMeta) wire.IssueList { return wire.IssueList{ListMeta: m} })),
		httpwire.Bind("issues.get", unknown[wire.IssueDetail](wire.CodeItemUnknown)),
		httpwire.Bind("workflows.list", emptyList[wire.WorkflowQuery, wire.WorkflowList](func(m wire.ListMeta) wire.WorkflowList { return wire.WorkflowList{ListMeta: m} })),
		httpwire.Bind("workflows.get", unknown[wire.WorkflowDetail](wire.CodeItemUnknown)),
		httpwire.Bind("alerts.list", emptyList[wire.AlertQuery, wire.AlertList](func(m wire.ListMeta) wire.AlertList { return wire.AlertList{ListMeta: m} })),
		httpwire.Bind("repositories.list", emptyList[wire.RepositoryQuery, wire.RepositoryList](func(m wire.ListMeta) wire.RepositoryList {
			return wire.RepositoryList{ListMeta: m}
		})),
		httpwire.Bind("labels.list", func(context.Context, httpwire.Call[wire.IDParams, wire.LabelQuery, none, none]) (wire.LabelList, error) {
			return wire.LabelList{}, &httpwire.Error{Code: wire.CodeRepositoryUnknown, Message: "no repository has this id"}
		}),
		httpwire.Bind("owners.list", func(context.Context, httpwire.Call[none, wire.OwnerQuery, none, none]) (wire.OwnerList, error) {
			return wire.OwnerList{}, nil
		}),
		httpwire.Bind("mutes.list", func(context.Context, httpwire.Call[none, wire.MuteQuery, none, none]) (wire.MuteList, error) {
			return wire.MuteList{}, nil
		}),
		httpwire.Bind("actions.list", emptyList[wire.ActionQuery, wire.ActionList](func(m wire.ListMeta) wire.ActionList { return wire.ActionList{ListMeta: m} })),
		httpwire.Bind("frames.runs_per_day.get", fakeFrame(func(d measure.Declared, r chartdata.Option) (chartdata.BinsFrame, error) {
			return chartdata.NewBinsFrame(d, chartdata.AxisTime, nil, nil, r)
		}, "forge_scout_runs_finished_total")),
		httpwire.Bind("frames.failing_repositories.get", fakeFrame(categories, "forge_scout_failed_runs")),
		httpwire.Bind("frames.open_items.get", fakeFrame(func(d measure.Declared, r chartdata.Option) (chartdata.SeriesFrame, error) {
			return chartdata.NewSeriesFrame(d, nil, nil, r)
		}, "forge_scout_open_items")),
		httpwire.Bind("frames.code_scanning_severity.get", func(context.Context, httpwire.Call[none, none, none, none]) (chartdata.CategoriesFrame, error) {
			return categories(gauge("forge_scout_code_scanning_findings"), chartdata.WithRead(measure.Read{}))
		}),
		httpwire.Bind("connections.list", func(context.Context, httpwire.Call[none, wire.ConnectionQuery, none, none]) (wire.ConnectionList, error) {
			return wire.ConnectionList{}, nil
		}),
		httpwire.Bind("connections.get", func(context.Context, httpwire.Call[wire.ConnectionParams, none, none, none]) (wire.Connection, error) {
			return wire.Connection{}, connectionUnknown()
		}),
		httpwire.Bind("connections.check", fakeCheck),
		httpwire.Bind("connections.accept_account", func(context.Context, httpwire.Call[wire.ConnectionParams, none, wire.AcceptRequest, none]) (wire.Connection, error) {
			return wire.Connection{}, connectionUnknown()
		}),
		httpwire.Bind("pulls.merge", fakeAct[wire.MergeRequest]),
		httpwire.Bind("pulls.arm", fakeAct[wire.ArmRequest]),
		httpwire.Bind("pulls.cancel_auto_merge", fakeAct[wire.PinRequest]),
		httpwire.Bind("pulls.close", fakeAct[none]),
		httpwire.Bind("pulls.reopen", fakeAct[none]),
		httpwire.Bind("pulls.rerun_failed", fakeAct[wire.HeadRequest]),
		httpwire.Bind("pulls.labels", labels),
		httpwire.Bind("issues.close", fakeAct[none]),
		httpwire.Bind("issues.reopen", fakeAct[none]),
		httpwire.Bind("issues.labels", labels),
		httpwire.Bind("runs.rerun_failed", fakeAct[wire.RunRequest]),
	}
}

// unread are a count and a read no read has reached.
func unread() (chartdata.Count, chartdata.Read, error) {
	c, err := chartdata.CountOf(nil, measure.Read{})
	if err != nil {
		return chartdata.Count{}, chartdata.Read{}, err
	}
	r, err := chartdata.ReadOf(measure.Read{})
	return c, r, err
}

func unreadMeta() (wire.ListMeta, error) {
	_, r, err := unread()
	return wire.ListMeta{Facets: wire.Facets{}, CountState: r}, err
}

func emptyList[Q, R any](answer func(wire.ListMeta) R) httpwire.Handler[none, Q, none, none, R] {
	return func(context.Context, httpwire.Call[none, Q, none, none]) (R, error) {
		m, err := unreadMeta()
		return answer(m), err
	}
}

func unknown[R any](code errcode.Code) httpwire.Handler[wire.IDParams, none, none, none, R] {
	return func(context.Context, httpwire.Call[wire.IDParams, none, none, none]) (R, error) {
		var zero R
		return zero, &httpwire.Error{Code: code, Message: "nothing is stored under this id"}
	}
}

func fakeStatus(context.Context, httpwire.Call[none, none, none, none]) (wire.StatusAnswer, error) {
	c, _, err := unread()
	return wire.StatusAnswer{
		Connections: wire.ConnectionStatuses{},
		Conditions:  wire.Conditions{},
		Counts:      wire.BandCounts{Broken: c, Decide: c, Stale: c},
		Excluded:    c,
		Offers:      wire.Offers{{Action: wire.OfferRefresh, Blocked: wire.CodeRefreshUnavailable}},
	}, err
}

func fakeNeeds(context.Context, httpwire.Call[none, wire.NeedsQuery, none, none]) (wire.NeedsList, error) {
	c, r, err := unread()
	n := wire.NeedsList{Counts: wire.BandCounts{Broken: c, Decide: c, Stale: c}}
	n.Facets, n.CountState = wire.Facets{}, r
	return n, err
}

// gauge is a frame's declaration until the metrics it draws are declared.
func gauge(name string) measure.Declared {
	return measure.NewGaugeDesc(name, "A fake frame's declaration.", measure.UnitNone, nil)
}

func categories(d measure.Declared, r chartdata.Option) (chartdata.CategoriesFrame, error) {
	return chartdata.NewCategoriesFrame(d, nil, nil, r)
}

func fakeFrame[F any](build func(measure.Declared, chartdata.Option) (F, error), name string) httpwire.Handler[none, wire.FrameQuery, none, none, F] {
	return func(context.Context, httpwire.Call[none, wire.FrameQuery, none, none]) (F, error) {
		return build(gauge(name), chartdata.WithRead(measure.Read{}))
	}
}

func connectionUnknown() error {
	return &httpwire.Error{Code: wire.CodeConnectionUnknown, Message: "no connection has this id"}
}

func fakeCheck(_ context.Context, c httpwire.Call[none, none, wire.CheckRequest, none]) (wire.CheckAnswer, error) {
	if c.Body.ID != nil {
		return wire.CheckAnswer{}, connectionUnknown()
	}
	return wire.CheckAnswer{}, &httpwire.Error{Code: wire.CodeForgeUnavailable, Message: "forge-scout holds no forge client yet"}
}

func fakeAct[B any](context.Context, httpwire.Call[wire.IDParams, none, B, none]) (wire.Action, error) {
	return wire.Action{}, &httpwire.Error{Code: wire.CodeItemUnknown, Message: "nothing is stored under this id"}
}

func labels(ctx context.Context, c httpwire.Call[wire.IDParams, none, wire.LabelsRequest, none]) (wire.Action, error) {
	if fe := c.Body.Check(); fe != nil {
		return wire.Action{}, &httpwire.Error{Code: httpwire.CodeInvalidBody, Message: "name add or remove", Fields: fe}
	}
	return fakeAct(ctx, c)
}
