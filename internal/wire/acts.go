package wire

import "github.com/cplieger/go/errcode"

// MergePath is the form a confirmed merge takes where its target merges
// through one: queue, GitHub's merge queue; train, GitLab's merge train.
type MergePath string

// Values lists the merge paths.
func (MergePath) Values() []string { return []string{"queue", "train"} }

// MergeRequest is pulls.merge's body: the head and base the person
// confirmed. Method is absent on a queued target, whose queue picks it.
type MergeRequest struct {
	Method  *MergeMethod `json:"method,omitempty"`
	Path    *MergePath   `json:"path,omitempty"`
	HeadSHA SHA          `json:"head_sha"`
	BaseRef Ref          `json:"base_ref"`
}

// ArmRequest is pulls.arm's body. LatestHead is true only from a confirm
// that said the merge takes the latest commit once checks pass.
type ArmRequest struct {
	MergeRequest
	LatestHead bool `json:"latest_head,omitempty"`
}

// PinRequest is pulls.cancel_auto_merge's body: the head and base of the
// row showing the pull request armed.
type PinRequest struct {
	HeadSHA SHA `json:"head_sha"`
	BaseRef Ref `json:"base_ref"`
}

// HeadRequest is pulls.rerun_failed's body: the head whose failed checks
// run again.
type HeadRequest struct {
	HeadSHA SHA `json:"head_sha"`
}

// RunRequest is runs.rerun_failed's body: the run whose failed jobs run
// again, the newest judged run of its workflow.
type RunRequest struct {
	RunID ForgeID `json:"run_id"`
}

// AcceptRequest is connections.accept_account's body: the forge's id of
// the account the connection's account_changed facts show.
type AcceptRequest struct {
	Account ForgeID `json:"account"`
}

// AddLabels are the names one label write adds.
type AddLabels []LabelName

// Count bounds one label write.
func (AddLabels) Count() (lo, hi int) { return 0, 20 }

// Set marks the names' order and repeats as meaningless.
func (AddLabels) Set() bool { return true }

// LabelsRequest is a label change: exactly one of Add, 1 to 20 names, and
// Remove, one name.
type LabelsRequest struct {
	Remove *LabelName `json:"remove,omitempty"`
	Add    AddLabels  `json:"add,omitempty"`
}

// Check refuses a change naming both add and remove, or neither, which its
// types cannot state: add is required alone, and remove beside add is a
// member the change does not take.
func (r LabelsRequest) Check() errcode.FieldErrors {
	switch {
	case len(r.Add) == 0 && r.Remove == nil:
		return errcode.FieldErrors{{Path: "add", Code: errcode.FieldRequired}}
	case len(r.Add) > 0 && r.Remove != nil:
		return errcode.FieldErrors{{Path: "remove", Code: errcode.FieldUnknown}}
	}
	return nil
}

// FrameDays is a frame's window in days: 7, 30 or 90.
type FrameDays string

// Bytes bounds a FrameDays in a query.
func (FrameDays) Bytes() (lo, hi int) { return 1, 64 }

// Values lists the windows.
func (FrameDays) Values() []string { return []string{"7", "30", "90"} }

// FrameQuery is a day frame's query; absent days is 30.
type FrameQuery struct {
	Days *FrameDays `json:"days,omitempty"`
}
