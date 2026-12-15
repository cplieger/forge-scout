package wire

import "reflect"

// Enums are every enum of the wire, each a string type listing its
// members in Values, which the client generator registers.
func Enums() []reflect.Type {
	return []reflect.Type{
		reflect.TypeFor[MergePath](),
		reflect.TypeFor[FrameDays](),
		reflect.TypeFor[OwnerKind](),
		reflect.TypeFor[OfferAction](),
		reflect.TypeFor[MergeMethod](),
		reflect.TypeFor[ActedRow](),
		reflect.TypeFor[WaitingFor](),
		reflect.TypeFor[ItemKind](),
		reflect.TypeFor[ReasonCode](),
		reflect.TypeFor[Band](),
		reflect.TypeFor[TokenState](),
		reflect.TypeFor[Capability](),
		reflect.TypeFor[Checks](),
		reflect.TypeFor[Merge](),
		reflect.TypeFor[From](),
		reflect.TypeFor[QueueState](),
		reflect.TypeFor[Stacked](),
		reflect.TypeFor[PullSort](),
		reflect.TypeFor[IssueSort](),
		reflect.TypeFor[RunState](),
		reflect.TypeFor[Trigger](),
		reflect.TypeFor[WorkflowState](),
		reflect.TypeFor[WorkflowFilter](),
		reflect.TypeFor[WorkflowSort](),
		reflect.TypeFor[SecuritySeverity](),
		reflect.TypeFor[ProblemSeverity](),
		reflect.TypeFor[AlertSort](),
		reflect.TypeFor[Family](),
		reflect.TypeFor[Product](),
		reflect.TypeFor[Outcome](),
		reflect.TypeFor[ActionRow](),
		reflect.TypeFor[WatchEndReason](),
		reflect.TypeFor[Credential](),
	}
}
