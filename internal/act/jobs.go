package act

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/forge-scout/internal/accounts"
	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forge-scout/internal/view"
	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
)

const (
	codeJobRunning        errcode.Code = "job_running"
	codeJobUnknown        errcode.Code = "job_unknown"
	codeJobNotOwned       errcode.Code = "job_not_owned"
	codeJobNotCancellable errcode.Code = "job_not_cancellable"
	codeStepMismatch      errcode.Code = "step_mismatch"

	// maxSteps is how many things one start takes.
	maxSteps = 50
)

// JobKind is which start a job had.
type JobKind string

const (
	jobAct   JobKind = "act"
	jobMerge JobKind = "merge"
)

// Values lists the kinds.
func (JobKind) Values() []string { return []string{string(jobAct), string(jobMerge)} }

// Bytes bounds a JobKind.
func (JobKind) Bytes() (lo, hi int) { return 1, 40 }

// JobKinds are several.
type JobKinds []JobKind

// Count bounds the list.
func (JobKinds) Count() (lo, hi int) { return 0, 20 }

// Verb is what is done to each thing.
type Verb string

// The verbs, as the calls for one thing have them.
const (
	verbClose  Verb = "close"
	verbReopen Verb = "reopen"
	verbLabels Verb = "labels"
	verbRerun  Verb = "rerun_failed"
	verbEnable Verb = "enable"
)

// Values lists the verbs.
func (Verb) Values() []string {
	return []string{string(verbClose), string(verbReopen), string(verbLabels), string(verbRerun), string(verbEnable)}
}

// MergeVerb is what is done to each pull request.
type MergeVerb string

const (
	verbMerge  MergeVerb = "merge"
	verbArm    MergeVerb = "arm"
	verbCancel MergeVerb = "cancel_auto_merge"
)

// Values lists the verbs.
func (MergeVerb) Values() []string {
	return []string{string(verbMerge), string(verbArm), string(verbCancel)}
}

// TargetKind is what a thing is.
type TargetKind string

const (
	aPull     = TargetKind(forge.KindPullRequest)
	anIssue   = TargetKind(forge.KindIssue)
	aRun      = TargetKind(keep.TargetRun)
	aWorkflow = TargetKind(keep.TargetWorkflow)
)

// Values lists the kinds.
func (TargetKind) Values() []string {
	return []string{string(aPull), string(anIssue), string(aRun), string(aWorkflow)}
}

// areas are the kinds as the calls for one thing name them.
var areas = map[TargetKind]string{aPull: "pulls", anIssue: "issues", aRun: "runs", aWorkflow: "workflows"}

// Step is one thing of a batch.
type Step struct {
	// Head is the commit whose checks the person saw, for rerun_failed of a pull
	// request alone.
	Head *Commit    `json:"head,omitempty"`
	Kind TargetKind `json:"kind"`
	ID   view.ID    `json:"id"`
}

// Steps are the things of a batch.
type Steps []Step

// Count bounds the list.
func (Steps) Count() (lo, hi int) { return 1, maxSteps }

// ManyRequest does one thing to several.
type ManyRequest struct {
	Verb  Verb  `json:"verb"`
	Steps Steps `json:"steps"`
	// Add and Remove are the labels, for the verb labels alone.
	Add    Labels `json:"add,omitempty"`
	Remove Labels `json:"remove,omitempty"`
}

// MergeStep is one pull request of a batch, as the person saw it.
type MergeStep struct {
	Method *view.Method `json:"method,omitempty"`
	// Path is direct where it is left out.
	Path   *MergePath `json:"path,omitempty"`
	ID     view.ID    `json:"id"`
	Head   Commit     `json:"head"`
	Target Branch     `json:"target"`
}

// MergeSteps are the pull requests of a batch.
type MergeSteps []MergeStep

// Count bounds the list.
func (MergeSteps) Count() (lo, hi int) { return 1, maxSteps }

// MergeManyRequest merges several, now or later, or takes that back.
type MergeManyRequest struct {
	Verb  MergeVerb  `json:"verb"`
	Steps MergeSteps `json:"steps"`
	// LaterCommits is for the verb arm alone, as pulls.arm has it.
	LaterCommits bool `json:"later_commits,omitempty"`
}

// JobState is how a job stands.
type JobState string

// Values lists the states.
func (JobState) Values() []string {
	return []string{string(keep.BatchRunning), string(keep.BatchDone), string(keep.BatchCancelled), string(keep.BatchInterrupted)}
}

// JobStarted is the receipt of a start.
type JobStarted struct {
	ID    view.ID   `json:"id"`
	Kind  JobKind   `json:"kind"`
	Verb  view.Text `json:"verb"`
	State JobState  `json:"state"`
}

// Counts is how many steps ended how.
type Counts struct {
	Done view.Number `json:"done"`
	// Pending is a merge that its site finishes later.
	Pending view.Number `json:"pending"`
	Refused view.Number `json:"refused"`
	Unknown view.Number `json:"unknown"`
	NotSent view.Number `json:"not_sent"`
}

// Job is one press for several things.
type Job struct {
	StartedAt time.Time  `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at"`
	ID        view.ID    `json:"id"`
	Kind      JobKind    `json:"kind"`
	// Verb is what is done to each.
	Verb  view.Text `json:"verb"`
	Who   view.Text `json:"who"`
	State JobState  `json:"state"`
	// Reason is why it was cancelled, where no person did that.
	Reason view.Text `json:"reason,omitempty"`
	Counts Counts    `json:"counts"`
	// Cancellable says that jobs.cancel works for the caller now.
	Cancellable bool `json:"cancellable"`
}

// StepResult is how one of the things ended.
type StepResult string

// Values lists the results.
func (StepResult) Values() []string {
	return []string{string(keep.NotSent), string(keep.Pending), string(keep.Done), string(keep.Refused), string(keep.Unknown)}
}

// JobStep is one thing of a job. What names it is empty while nothing was sent.
type JobStep struct {
	Kind   TargetKind `json:"kind"`
	Target view.ID    `json:"target"`
	Result StepResult `json:"result"`
	Reason view.Text  `json:"reason,omitempty"`
	// Action is its entry in actions.list.
	Action     view.ID   `json:"action,omitempty"`
	Repository view.Text `json:"repository,omitempty"`
	Title      view.Text `json:"title,omitempty"`
	URL        view.Text `json:"url,omitempty"`
}

// JobSteps are the things of a job.
type JobSteps []JobStep

// Count bounds the list.
func (JobSteps) Count() (lo, hi int) { return 0, maxSteps }

// JobDetail is a job with each of its things, in the order they are done.
type JobDetail struct {
	Job
	Steps JobSteps `json:"steps"`
}

// JobQuery asks for some of the jobs.
type JobQuery struct {
	httpwire.Page
	Kind JobKinds `json:"kind,omitempty"`
}

func count(b *keep.Batch) (c Counts) {
	for i := range b.Steps {
		switch b.Steps[i].Result {
		case keep.Done:
			c.Done++
		case keep.Pending:
			c.Pending++
		case keep.Refused:
			c.Refused++
		case keep.Unknown:
			c.Unknown++
		default:
			c.NotSent++
		}
	}
	return c
}

// jobDoc is b for a caller who may stop the jobs of others or not.
func (s *Service) jobDoc(ctx context.Context, b *keep.Batch, manages bool) Job {
	d := Job{
		StartedAt: b.Began.UTC(), ID: view.ID(strconv.FormatInt(b.Number, 10)), Kind: JobKind(b.Kind), Verb: view.Text(b.Verb), Who: view.Text(b.Who),
		State: JobState(b.State), Reason: view.Text(b.Reason), Counts: count(b),
	}
	if !b.Ended.IsZero() {
		d.EndedAt = new(b.Ended.UTC())
	}
	d.Cancellable = b.State == keep.BatchRunning && (manages || owns(ctx, b))
	return d
}

func owns(ctx context.Context, b *keep.Batch) bool {
	return b.Owner == httpwire.PrincipalOf(ctx).Credential()
}

// jobs are the calls for several things at once.
func (s *Service) jobs(a *httpwire.Adapter) {
	const name = "act"
	maps.Copy(a.Specs, map[errcode.Code]httpwire.Spec{
		codeJobRunning:        {Status: http.StatusConflict, Remediation: "Wait for the end of the one that runs, or stop it: jobs.list has it.", NoEffect: true},
		codeJobUnknown:        {Status: http.StatusNotFound, Remediation: "Read jobs.list again: no job has this id.", NoEffect: true},
		codeJobNotOwned:       {Status: http.StatusForbidden, Remediation: "Ask who started it, or somebody with the right to change the settings.", NoEffect: true},
		codeJobNotCancellable: {Status: http.StatusConflict, Remediation: "It has ended. jobs.get says how.", NoEffect: true},
		codeStepMismatch:      {Status: http.StatusBadRequest, Remediation: "Name only what the verb works on: the offers of a row say which calls that is.", NoEffect: true},
	})
	a.Areas = append(a.Areas,
		httpwire.Area{Name: "batches", Description: "One press for up to 50 things. They are done one after the other, with a second between two, and each is an entry of the action log. It ends early when somebody stops it, when the sign-in or the key that started it ends or loses the right, and when forge-scout stops. It never goes on by itself after that."},
		httpwire.Area{Name: "jobs", Description: "What was started for several things at once, and how far it is."},
	)
	a.Endpoints = append(a.Endpoints,
		httpwire.Endpoint{
			Name: "batches.act", Method: http.MethodPost, Path: "/batches/act", Access: wire.Right(accounts.RightTriage), Status: http.StatusAccepted, Adapter: name,
			Request: reflect.TypeFor[ManyRequest](), Response: reflect.TypeFor[JobStarted](), Codes: []errcode.Code{codeJobRunning, codeStepMismatch, codeNothingToDo}, Summary: "Do one thing to several",
			Description: "Closes, reopens or labels pull requests and issues, runs failed checks and runs again, or switches workflows on. Each one goes as its own call does it, such as pulls.close. The answer comes at once, and jobs.get says how each ended. One that is refused does not stop the others, but where a site does not answer, nothing more is tried there. While a job runs, no other one starts.",
		},
		httpwire.Endpoint{
			Name: "batches.merge", Method: http.MethodPost, Path: "/batches/merge", Access: wire.Right(accounts.RightMerge), Status: http.StatusAccepted, Adapter: name, MaxBody: 128 << 10,
			Request: reflect.TypeFor[MergeManyRequest](), Response: reflect.TypeFor[JobStarted](), Codes: []errcode.Code{codeJobRunning, codeStepMismatch}, Summary: "Merge several pull requests",
			Description: "Merges pull requests, has them merged once their checks pass, or takes that back. Each one goes as pulls.merge, pulls.arm or pulls.cancel_auto_merge does it, with the commit and the branch the person saw. jobs.get says how each ended, and has the result pending where its site finishes a merge later.",
		},
		httpwire.Endpoint{
			Name: "jobs.list", Method: http.MethodGet, Path: "/jobs", Access: wire.Right(access.RightView), List: true, Adapter: name, Changes: []string{keep.ChangedJobs, keep.ChangedActions},
			Query: reflect.TypeFor[JobQuery](), Response: reflect.TypeFor[httpwire.List[Job]](), Summary: "List the jobs", Description: "The one that runs and those that have ended, the newest first. The last 100 are kept, for as many days as the settings say of what was done here.",
		},
		httpwire.Endpoint{
			Name: "jobs.get", Method: http.MethodGet, Path: "/jobs/{id}", Access: wire.Right(access.RightView), Adapter: name, Changes: []string{keep.ChangedJobs, keep.ChangedActions},
			Params: reflect.TypeFor[TargetParams](), Response: reflect.TypeFor[JobDetail](), Codes: []errcode.Code{codeJobUnknown}, Summary: "Read a job", Description: "How each of its things went. not_sent is one that was not reached, yet or for good.",
		},
		httpwire.Endpoint{
			Name: "jobs.cancel", Method: http.MethodPost, Path: "/jobs/{id}/cancel", Access: wire.Right(access.RightView), Adapter: name,
			Params: reflect.TypeFor[TargetParams](), Response: reflect.TypeFor[Job](), Codes: []errcode.Code{codeJobUnknown, codeJobNotOwned, codeJobNotCancellable}, Summary: "Stop a job",
			Description: "It stops before its next thing, so the answer can still say running. What was sent stays done. The sign-in or the key that started it can do this, and whoever has the right to change the settings.",
		},
	)
	a.Bindings = append(a.Bindings,
		httpwire.Bind("batches.act", s.actMany), httpwire.Bind("batches.merge", s.mergeMany),
		httpwire.Bind("jobs.list", s.jobList), httpwire.Bind("jobs.get", s.jobGet), httpwire.Bind("jobs.cancel", s.jobCancel),
	)
}

func (s *Service) actMany(ctx context.Context, c httpwire.Call[none, none, ManyRequest, none]) (JobStarted, error) {
	labels := len(c.Body.Add)+len(c.Body.Remove) > 0
	switch {
	case c.Body.Verb == verbLabels && !labels:
		return JobStarted{}, &httpwire.Error{Code: codeNothingToDo, Message: "no label is named"}
	case c.Body.Verb != verbLabels && labels:
		return JobStarted{}, &httpwire.Error{Code: codeStepMismatch, Message: "only the verb labels takes labels"}
	}
	b := keep.Batch{Kind: string(jobAct), Verb: string(c.Body.Verb), Steps: make([]keep.Step, len(c.Body.Steps))}
	sends := make([]func(ctx context.Context) (keep.Action, error), len(c.Body.Steps))
	for i := range c.Body.Steps {
		at := &c.Body.Steps[i]
		b.Steps[i] = keep.Step{Kind: string(at.Kind), Target: string(at.ID)}
		if sends[i] = s.act(&c.Body, at); sends[i] == nil {
			return JobStarted{}, &httpwire.Error{Code: codeStepMismatch, Message: "the verb " + string(c.Body.Verb) + " does not work on one of the things, or misses the head of its commit"}
		}
	}
	return s.begin(ctx, &b, func(ctx context.Context, place int) (keep.Action, error) { return sends[place](ctx) })
}

// works says what each verb works on.
var works = map[Verb][]TargetKind{
	verbClose: {aPull, anIssue}, verbReopen: {aPull, anIssue}, verbLabels: {aPull, anIssue}, verbRerun: {aPull, aRun}, verbEnable: {aWorkflow},
}

// act is what r does to at, or nil where it cannot be done to that.
func (s *Service) act(r *ManyRequest, at *Step) func(ctx context.Context) (keep.Action, error) {
	what, kind, id := areas[at.Kind]+"."+string(r.Verb), forge.Kind(at.Kind), string(at.ID)
	checks := r.Verb == verbRerun && at.Kind == aPull
	if !slices.Contains(works[r.Verb], at.Kind) || checks != (at.Head != nil) {
		return nil
	}
	switch r.Verb {
	case verbClose:
		return func(ctx context.Context) (keep.Action, error) { return s.close(ctx, what, kind, id) }
	case verbReopen:
		return func(ctx context.Context) (keep.Action, error) { return s.reopen(ctx, what, kind, id) }
	case verbLabels:
		add, remove := texts(r.Add), texts(r.Remove)
		return func(ctx context.Context) (keep.Action, error) { return s.label(ctx, what, kind, id, add, remove) }
	case verbEnable:
		return func(ctx context.Context) (keep.Action, error) { return s.enable(ctx, what, id) }
	}
	if checks {
		return func(ctx context.Context) (keep.Action, error) { return s.rerunChecks(ctx, what, id, string(*at.Head)) }
	}
	return func(ctx context.Context) (keep.Action, error) { return s.rerunRun(ctx, what, id) }
}

func (s *Service) mergeMany(ctx context.Context, c httpwire.Call[none, none, MergeManyRequest, none]) (JobStarted, error) {
	if c.Body.LaterCommits && c.Body.Verb != verbArm {
		return JobStarted{}, &httpwire.Error{Code: codeStepMismatch, Message: "only the verb arm takes later_commits"}
	}
	b := keep.Batch{Kind: string(jobMerge), Verb: string(c.Body.Verb), Steps: make([]keep.Step, len(c.Body.Steps))}
	for i := range c.Body.Steps {
		b.Steps[i] = keep.Step{Kind: string(aPull), Target: string(c.Body.Steps[i].ID)}
	}
	what := areas[aPull] + "." + string(c.Body.Verb)
	return s.begin(ctx, &b, func(ctx context.Context, place int) (keep.Action, error) {
		at := &c.Body.Steps[place]
		if c.Body.Verb == verbCancel {
			return s.cancelMerge(ctx, what, string(at.ID), string(at.Head), string(at.Target))
		}
		return s.merge(ctx, what, string(at.ID), &sites.Merge{
			Head: string(at.Head), Target: string(at.Target), Method: method(at.Method), ByQueue: byQueue(at.Path), WhenGreen: c.Body.Verb == verbArm, LaterCommits: c.Body.LaterCommits,
		})
	})
}

func (s *Service) begin(ctx context.Context, b *keep.Batch, do steps) (JobStarted, error) {
	switch err := s.start(ctx, b, do); {
	case errors.Is(err, errBusy):
		return JobStarted{}, &httpwire.Error{Code: codeJobRunning, Message: "another job runs"}
	case err != nil:
		return JobStarted{}, err
	}
	return JobStarted{ID: view.ID(strconv.FormatInt(b.Number, 10)), Kind: JobKind(b.Kind), Verb: view.Text(b.Verb), State: JobState(keep.BatchRunning)}, nil
}

func (s *Service) jobList(ctx context.Context, c httpwire.Call[none, JobQuery, none, none]) (l httpwire.List[Job], _ error) {
	person, _ := s.Caller(ctx)
	all, err := s.Store.Batches(ctx, person)
	if err != nil {
		return l, err
	}
	manages, err := s.May(ctx, access.RightSettings)
	if err != nil {
		return l, err
	}
	docs := make([]Job, 0, len(all))
	for i := range all {
		if len(c.Query.Kind) == 0 || slices.Contains(c.Query.Kind, JobKind(all[i].Kind)) {
			docs = append(docs, s.jobDoc(ctx, &all[i], manages))
		}
	}
	return wire.Short(&c, docs, func(j *Job) string { return string(j.ID) })
}

// jobAt is a job by its id, and whether the caller may stop those of others.
func (s *Service) jobAt(ctx context.Context, id view.ID) (b keep.Batch, manages bool, _ error) {
	number, err := strconv.ParseInt(string(id), 10, 64)
	if err == nil {
		person, _ := s.Caller(ctx)
		b, err = s.Store.BatchAt(ctx, person, number)
	} else {
		err = keep.ErrNoTarget
	}
	if errors.Is(err, keep.ErrNoTarget) {
		return b, false, &httpwire.Error{Code: codeJobUnknown, Message: "no job has this id"}
	}
	if err != nil {
		return b, false, err
	}
	manages, err = s.May(ctx, access.RightSettings)
	return b, manages, err
}

func (s *Service) jobGet(ctx context.Context, c httpwire.Call[TargetParams, none, none, none]) (JobDetail, error) {
	b, manages, err := s.jobAt(ctx, c.Params.ID)
	if err != nil {
		return JobDetail{}, err
	}
	d := JobDetail{Job: s.jobDoc(ctx, &b, manages), Steps: make(JobSteps, len(b.Steps))}
	for i := range b.Steps {
		at := &b.Steps[i]
		d.Steps[i] = JobStep{
			Kind: TargetKind(at.Kind), Target: view.ID(at.Target), Result: StepResult(at.Result), Reason: view.Text(at.Reason),
			Repository: view.Text(at.Repository), Title: view.Cut(at.Title), URL: view.Cut(at.URL),
		}
		if at.Action != 0 {
			d.Steps[i].Action = view.ID(strconv.FormatInt(at.Action, 10))
		}
	}
	return d, nil
}

func (s *Service) jobCancel(ctx context.Context, c httpwire.Call[TargetParams, none, none, none]) (Job, error) {
	b, manages, err := s.jobAt(ctx, c.Params.ID)
	if err != nil {
		return Job{}, err
	}
	if !manages && !owns(ctx, &b) {
		return Job{}, &httpwire.Error{Code: codeJobNotOwned, Message: "somebody else started it"}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runs.number != b.Number {
		return Job{}, &httpwire.Error{Code: codeJobNotCancellable, Message: "it has ended"}
	}
	s.runs.stop(errStopped)
	return s.jobDoc(ctx, &b, manages), nil
}
