package forge

import "time"

// PlaceState is how far a pull request is in its queue, "" where it stands in none.
type PlaceState string

// The states, in the words of the library. PlaceMergeable is the next to merge, and
// PlaceUnmergeable one that the site is about to put out.
const (
	PlaceWaiting     PlaceState = "waiting"
	PlaceChecking    PlaceState = "checking"
	PlaceMergeable   PlaceState = "mergeable"
	PlaceUnmergeable PlaceState = "unmergeable"
	PlaceLocked      PlaceState = "locked"
	PlaceMerging     PlaceState = "merging"
	PlaceUnknown     PlaceState = "unknown"
)

// PlaceStates are all of them.
var PlaceStates = []PlaceState{PlaceWaiting, PlaceChecking, PlaceMergeable, PlaceUnmergeable, PlaceLocked, PlaceMerging, PlaceUnknown}

// Place is where a pull request stands in the merge queue or the train of its branch.
type Place struct {
	// Entered is when it joined, and By who let it.
	Entered time.Time
	Branch  string
	By      string
	State   PlaceState
	// MergesIn is how long until it merges as its site guesses, 0 where it does not.
	MergesIn time.Duration
	Number   int
	// Position is 1 for the next to merge, 0 where nobody knows.
	Position int
	// Merged says of one that stands in none that it is merged.
	Merged bool
}

// InQueue are pull requests of a repository that a queue merges.
type InQueue struct {
	Repo    Repo
	Numbers []int
	// Stood are those of them that stood in one at the last look.
	Stood []int
}
