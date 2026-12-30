package forge

// Feature is something that not every site offers, or not to every account.
type Feature string

// The features. FeatureOneCommit is a merge that waits for the checks of one commit
// and is dropped when another one is pushed.
const (
	FeatureRuns        Feature = "runs"
	FeatureRunDates    Feature = "run_dates"
	FeatureWaitingRuns Feature = "waiting_runs"
	FeatureRunAgain    Feature = "run_again"
	FeatureOneCommit   Feature = "merge_of_one_commit"
	FeatureQueue       Feature = "merge_queue"
	FeatureWorkflows   Feature = "workflows"
	FeatureCode        Feature = "code_findings"
	FeatureDependency  Feature = "dependency_findings"
	FeatureSecret      Feature = "secret_findings"
)

// Features are all of them, in the order they are listed.
var Features = []Feature{
	FeatureRuns, FeatureRunDates, FeatureWaitingRuns, FeatureRunAgain, FeatureOneCommit, FeatureQueue, FeatureWorkflows, FeatureCode, FeatureDependency, FeatureSecret,
}

// Offer is whether a site has a feature. Version is the first that has it, where an
// older one is why not, or empty.
type Offer struct {
	Version string
	Has     Known
	// Unproven is one that nobody has seen work at a real site yet.
	Unproven bool
}
