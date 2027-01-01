// Package status derives what is wrong with forge-scout now, from its connections,
// its files and its ports. It keeps nothing but when each condition began.
package status

import (
	"slices"

	"github.com/cplieger/forge-scout/internal/settings"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/backup"
)

// ConditionCode is the kind of a condition.
type ConditionCode string

// Values are the names of [Codes].
func (ConditionCode) Values() []string { return Codes.Names() }

// Open says that a later version can have more of them.
func (ConditionCode) Open() bool { return true }

// Bytes bounds a ConditionCode.
func (ConditionCode) Bytes() (lo, hi int) { return 1, 64 }

// The conditions.
const (
	connectionRefused   ConditionCode = "connection_refused"
	connectionTokenLost ConditionCode = "connection_token_lost"
	connectionUnread    ConditionCode = "connection_unread"
	connectionPartial   ConditionCode = "connection_partial"
	connectionStalled   ConditionCode = "connection_stalled"
	connectionPlain     ConditionCode = "connection_without_encryption"
	allowanceUsed       ConditionCode = "connection_allowance_used"
	connectionUnowned   ConditionCode = "connection_without_person"
	storeUnavailable    ConditionCode = "store_unavailable"
)

// What can be wrong with the key file at the start.
const (
	KeyFileMissing  ConditionCode = "key_file_missing"
	KeyFileForeign  ConditionCode = "key_file_foreign"
	KeyFileOlder    ConditionCode = "key_file_older"
	KeyFileUnusable ConditionCode = "key_file_unusable"
)

// What an id names.
const (
	subjectConnection = "connection"
	subjectFile       = "store_file" // as sqlitestore has it
)

// The facts.
const (
	factReason = "reason"
	factPath   = "path"
	factRead   = "read_at"
	factNext   = "next_at"
	factLater  = "later_key_at"
)

func code(name ConditionCode, subject string, level health.Level, meaning string, facts ...health.FactSpec) health.Code {
	return health.Code{Name: string(name), Subject: subject, Level: level, Meaning: meaning, Facts: facts}
}

// urgent is c for every screen: nothing works until somebody acts.
func urgent(c health.Code) health.Code {
	c.Urgent = true
	return c
}

func reading(name, meaning string) health.FactSpec {
	return health.FactSpec{Name: name, Kind: health.FactNumber, Reading: true, Meaning: meaning}
}

var (
	reason = health.FactSpec{Name: factReason, Kind: health.FactText, Meaning: "Why, a code as connections.list has it."}
	readAt = health.FactSpec{Name: factRead, Kind: health.FactInstant, Optional: true, Meaning: "When something was read there last. Absent where nothing ever was."}
	nextAt = health.FactSpec{Name: factNext, Kind: health.FactInstant, Optional: true, Reading: true, Meaning: "When it is tried again."}
)

// Codes is the closed list of what can be wrong.
var Codes = slices.Concat(health.Codes{
	urgent(code(connectionRefused, subjectConnection, health.LevelProblem, "A site does not take the token of a connection any more, so nothing is read or done there until somebody connects it again.", reason, readAt)),
	urgent(code(connectionTokenLost, subjectConnection, health.LevelProblem, "The stored token of a connection does not open, since the key file is another one. Put the old key file back, or connect the site again.")),
	code(connectionUnread, subjectConnection, health.LevelProblem, "Nothing can be read at a site, so what is shown of it is old. It is tried again by itself.", reason, readAt, nextAt),
	urgent(code(connectionStalled, subjectConnection, health.LevelProblem, "A reading through a connection has not ended although its time is over, so what is shown of it is old. forge-scout hangs, and a restart begins anew.")),
	code(allowanceUsed, subjectConnection, health.LevelWarning, "forge-scout has used half of what a site allows the account in an hour, and reads on when that hour is over. What a person presses still goes through.", nextAt),
	code(connectionPartial, subjectConnection, health.LevelWarning, "A site did not give some lists whole, so something can be missing. capabilities.list says what it does not offer."),
	code(connectionPlain, subjectConnection, health.LevelWarning, "The token of a connection goes over the network without encryption, since an address of it begins with http://."),
	code(connectionUnowned, subjectConnection, health.LevelWarning, "An account at a site belonged to a person who is not here any more. It goes on reading for everybody and acts for nobody, until somebody takes it, gives it to everybody or removes it."),
	urgent(code(storeUnavailable, subjectFile, health.LevelProblem, "A file of the store does not open or cannot be read, so what is in it is not served. The log says why. Of the accounts only the metric has this, since nobody can sign in then.")),
	urgent(health.KeyFileMissing()), urgent(health.KeyFileForeign()), urgent(health.KeyFileOlder()), urgent(health.KeyFileUnusable()),
}, files(), backup.ConditionCodes(), settings.Codes(), httpserver.ConditionCodes())

// files are what can be wrong with a file of the store. With one that lost track of a save
// forge-scout ends, and starts again.
func files() health.Codes {
	return slices.DeleteFunc(sqlitestore.ConditionCodes(), func(c health.Code) bool { return c.Name == sqlitestore.CondUnknown })
}
