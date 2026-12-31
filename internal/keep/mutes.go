package keep

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/storewire/needsapi"
)

// Waits is one stored reason. Up is when it came up here, zero for what was
// there before the app looked.
type Waits struct {
	Up time.Time
	needs.Waiting
	Site int64
}

// PersonOf is what the mutes and the live lists call a person, and empty for nobody.
func PersonOf(person int64) string {
	if person == 0 {
		return ""
	}
	return strconv.FormatInt(person, 10)
}

// Thing names what waits, and stays the same for as long as that is the same: the site and
// the repository by their numbers, so that another address or name makes nothing new of it.
func (w *Waits) Thing() string {
	repository := w.Item.Repo // a site that does not number the repository of every item
	if w.RepoID != 0 {
		repository = strconv.FormatInt(w.RepoID, 10)
	}
	in := func(kind, which string) string {
		return kind + "/" + strconv.FormatInt(w.Site, 10) + "." + repository + "." + short(which, 900)
	}
	switch {
	case w.Item.Number != 0:
		return in(string(w.Item.Kind), strconv.Itoa(w.Item.Number))
	case w.Finding != "":
		return in("finding", strings.Replace(w.Finding, " ", ".", 1))
	case w.Commit != "":
		return in("workflow", w.Workflow+":"+w.Branch+":"+w.Commit)
	}
	return in("workflow", w.Workflow+":"+w.Branch)
}

// maxMark is how long a mark may be there.
const maxMark = 255

// short is s, or its sum where the mutes do not take so much.
func short(s string, most int) string {
	if len(s) <= most {
		return s
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(s)))
}

// Entry is the reason as the mutes have it.
func (w *Waits) Entry() needsapi.Entry { return w.entry(PersonOf(w.Person)) }

// Twin is the same where it would be person's alone and not everybody's, or the other way
// round. A reason moves from one to the other when somebody names an owner or gives an
// account to everybody, and whoever had muted it has it muted still.
func (w *Waits) Twin(person int64) needsapi.Entry {
	if w.Person != 0 {
		return w.entry("")
	}
	return w.entry(PersonOf(person))
}

func (w *Waits) entry(person string) needsapi.Entry {
	e := needsapi.Entry{Since: w.Since, Up: w.Up, Code: string(w.Reason), ID: w.Thing(), Mark: short(w.Mark, maxMark), Person: person, Level: w.Reason.Level()}
	if person != "" {
		e.ID += "@" + person
	}
	return e
}

// thingOf is what a mute is of, whoever's it is.
func thingOf(muted *needsapi.Entry) string {
	if muted.Person == "" {
		return muted.ID
	}
	return strings.TrimSuffix(muted.ID, "@"+muted.Person)
}

// Entries are what waits at every site for whomever. After those come the mutes that hold
// although nothing waits under their own name: of what moved, and of what the settings leave
// out, for as long as they do.
func Entries(ctx context.Context, tx *sqlitestore.Tx) ([]needsapi.Entry, error) {
	type reason struct{ code, thing, mark string }
	waits := map[reason]bool{}
	all, err := sqlitestore.All(ctx, tx, func(r *sql.Rows) (needsapi.Entry, error) {
		w := Waits{}
		err := r.Scan(append(w.thing(), &w.Site, &w.Reason, &w.Mark, &w.Person)...)
		e := w.Entry()
		waits[reason{e.Code, w.Thing(), e.Mark}] = true
		return e, err
	}, `select `+thingColumns+`, w.site, w.reason, w.mark, ifnull(w.person, 0) from waiting w left join items i on i.id = w.item`)
	if err != nil {
		return nil, err
	}
	muted, err := needsapi.MutedEntries(ctx, tx)
	if err != nil {
		return nil, err
	}
	out, err := leftOut(ctx, tx)
	for i := range muted {
		m := &muted[i]
		thing := thingOf(m)
		_, at, _ := strings.Cut(thing, "/")
		if waits[reason{m.Code, thing, m.Mark}] || slices.ContainsFunc(out, func(of string) bool { return strings.HasPrefix(at, of) || strings.HasPrefix(thing, of) }) {
			all = append(all, *m)
		}
	}
	return all, err
}

// leftOut is how the names of the things begin that the settings leave out: all of a
// repository without their kind, and one kind of its findings.
func leftOut(ctx context.Context, tx *sqlitestore.Tx) ([]string, error) {
	kinds, err := json.Marshal(forge.FindingKinds)
	if err != nil {
		return nil, err
	}
	return sqlitestore.All(ctx, tx, func(r *sql.Rows) (of string, err error) {
		err = r.Scan(&of)
		return of, err
	}, `select site || '.' || number || '.' from repositories where left_out
		union select 'finding/' || r.site || '.' || r.number || '.' || k.value || '.' from json_each(?) k join repositories r join connections c on c.site = r.site
			join reads l on l.connection = c.id and l.list = 'findings ' || k.value || ' ' || r.ref where l.cut = ?`, kinds, LeftOut)
}

// thingColumns are what names a thing, with waiting as w and its item as i, and thing is
// where they go.
const thingColumns = `coalesce(i.repo_number, w.repository), coalesce(i.repo_ref, ''), coalesce(i.kind, ''), coalesce(i.number, 0), w.workflow, w.branch, w.head, w.finding`

func (w *Waits) thing() []any {
	return []any{&w.RepoID, &w.Item.Repo, &w.Item.Kind, &w.Item.Number, &w.Workflow, &w.Branch, &w.Commit, &w.Finding}
}

// oneTime are the reasons whose mute ends with them while their item stays: a
// site names nothing that tells their second time from the first.
var oneTime = []needs.Reason{needs.ChecksFailing, needs.ReviewRequested, needs.ChangesRequested, needs.Assigned}

// over is what has ended for certain or was raised anew, by its reason and its thing, or by
// the whole name of what was one person's alone. With each stands the mark whose mutes hold
// still, or ended.
type over map[[2]string]string

// ended is a mark that no mute has.
const ended = "\x00"

func (o over) add(thing string, all ...needs.Reason) {
	for _, reason := range all {
		o[[2]string{string(reason), thing}] = ended
	}
}

// raise says that a reason has this mark by now. Without that a mute of an earlier one would
// hold again if its mark came back, as when a branch is set back.
func (o over) raise(w *Waits) {
	o[[2]string{string(w.Reason), w.Thing()}] = short(w.Mark, maxMark)
}

// forget ends the mutes of these.
func (o over) forget(ctx context.Context, tx *sqlitestore.Tx) error {
	if len(o) == 0 {
		return nil
	}
	muted, err := needsapi.MutedEntries(ctx, tx)
	for i := range muted {
		m := &muted[i]
		mark, is := o[[2]string{m.Code, m.ID}]
		if !is {
			mark, is = o[[2]string{m.Code, thingOf(m)}]
		}
		if err == nil && is && mark != m.Mark {
			err = needsapi.Forget(ctx, tx, m.Code, m.ID)
		}
	}
	return err
}
