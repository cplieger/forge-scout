// Package status derives what is wrong with forge-scout now, from its connections,
// its files and its certificates. It keeps nothing but when each condition began.
package status

import (
	"slices"

	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/backup"
)

// ConditionCode is the kind of a condition.
type ConditionCode string

// Values are the names of [Codes].
func (ConditionCode) Values() []string { return Codes.Names() }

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
	keyFileMissing      ConditionCode = "key_file_missing"
	storeDamaged        ConditionCode = sqlitestore.CondDamaged
	storeFailing        ConditionCode = sqlitestore.CondFailing
	storeFull           ConditionCode = sqlitestore.CondFull
	storeNearFull       ConditionCode = sqlitestore.CondNearFull
	storeDiskLow        ConditionCode = sqlitestore.CondDiskLow
	storeLogLong        ConditionCode = sqlitestore.CondLogLong
	backupGone          ConditionCode = backup.CondFolderGone
	backupFailed        ConditionCode = backup.CondFailed
	backupLate          ConditionCode = backup.CondLate
	backupStays         ConditionCode = backup.CondOldStay
	rootExpiring        ConditionCode = "tls_root_expiring"
	reissueFailed       ConditionCode = "tls_reissue_failed"
	leafUnwritten       ConditionCode = "tls_leaf_file_unwritten"
	candidateInvalid    ConditionCode = "tls_candidate_root_invalid"
)

// What an id names.
const (
	subjectConnection = "connection"
	subjectFile       = "file"
)

// The facts.
const (
	factReason      = "reason"
	factPath        = "path"
	factRead        = "read_at"
	factNext        = "next_at"
	factNotAfter    = "not_after_at"
	factFingerprint = "root_fingerprint"
	factInUse       = "in_use_bytes"
	factMax         = "max_bytes"
	factFree        = "free_bytes"
	factLog         = "log_bytes"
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
	limit  = health.FactSpec{Name: factMax, Kind: health.FactNumber, Meaning: "The limit."}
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
	urgent(code(storeUnavailable, subjectFile, health.LevelProblem, "A file of the store does not open or cannot be read, so what is in it is not served. The log says why. Only the metric has this, since the API cannot answer then.")),
	urgent(code(keyFileMissing, "", health.LevelProblem, "The key file is missing although stored secrets need it, so nobody can sign in and nothing is read. Put it back and start forge-scout again. Only the metric and the log have this, since the API cannot answer then.",
		health.FactSpec{Name: factPath, Kind: health.FactText, Meaning: "Where it has to be."})),
	urgent(code(storeDamaged, subjectFile, health.LevelProblem, "The data in a file of the store is damaged: the nightly look has found it. Bring back a backup from before that night.")),
	urgent(code(storeFailing, subjectFile, health.LevelProblem, "The disk has refused every save of a file of the store for two minutes or longer, so nothing new is kept.")),
	urgent(code(storeFull, subjectFile, health.LevelProblem, "A file of the store has reached its limit, so new runs are no longer kept. The settings can give it more room.", reading(factInUse, "What the file holds."), limit)),
	code(storeNearFull, subjectFile, health.LevelWarning, "A file of the store holds more than four fifths of its limit.", reading(factInUse, "What the file holds."), limit),
	code(storeDiskLow, subjectFile, health.LevelWarning, "The disk has less room than a file of the store is large, so an update or a backup may not fit.", reading(factFree, "The room left on the disk.")),
	code(storeLogLong, subjectFile, health.LevelWarning, "The log of a file of the store does not get shorter: a read stays open, or the disk is slow.", reading(factLog, "How long the log is.")),
	code(backupGone, "", health.LevelProblem, "The folder for the backups was not there at the last try, such as a share that is not mounted, so no backup is made."),
	code(backupFailed, "", health.LevelProblem, "The last try to make a backup has failed. The next one is an hour later."),
	code(backupLate, "", health.LevelProblem, "The nightly backup is two hours late."),
	code(backupStays, "", health.LevelWarning, "A backup that is too old could not be removed, so the folder grows."),
}, certificates())

// certificates are those of httpserver's codes that are about the certificates.
func certificates() health.Codes {
	return slices.DeleteFunc(httpserver.ConditionCodes(), func(c health.Code) bool {
		return !slices.Contains([]ConditionCode{rootExpiring, reissueFailed, leafUnwritten, candidateInvalid}, ConditionCode(c.Name))
	})
}
