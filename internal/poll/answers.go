package poll

import (
	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/sites"
)

// Settled is what the site's answers about single items mean.
type Settled struct {
	// Write are the items that stay, changed or marked as lost.
	Write []forge.Held
	// Leave are those that ended, or that nothing keeps any longer.
	Leave []forge.Address
	// Overlooked counts the open ones that a list read whole did not hold, so
	// that the list is no whole one.
	Overlooked int
}

// Settle reads answers about items that known holds. Only what the site says
// has ended leaves: an answer that did not come takes nothing away.
func Settle(known map[forge.Address]*forge.Held, answers []sites.Answer) Settled {
	var out Settled
	for i := range answers {
		a := &answers[i]
		k := forge.Address{Repo: a.Ask.Repo.Ref, Kind: a.Ask.Kind, Number: a.Ask.Number}
		was := known[k]
		if was == nil || a.Asked.Before(was.Asked) {
			continue
		}
		switch a.Fate {
		case sites.FateClosed, sites.FateGone:
			out.Leave = append(out.Leave, k)
		case sites.FateOpen:
			out.open(k, was, a)
		case sites.FateHidden, sites.FateUnread:
			out.lost(was, a)
		}
	}
	return out
}

func (s *Settled) open(k forge.Address, was *forge.Held, a *sites.Answer) {
	now := forge.Held{Item: a.Item, Asked: a.Asked}
	Fill(&now.Item, &was.Item)
	// The item tells the person's own part in it. What it cannot tell is whose
	// list its repository stands in.
	now.Item.Why = a.Item.Why.Or(forge.Why{Owner: was.Item.Why.Owner})
	if now.Item.Why.None() {
		s.Leave = append(s.Leave, k)
		return
	}
	s.Overlooked++
	if !was.Lost.IsZero() || !same(&now.Item, &was.Item) {
		s.Write = append(s.Write, now)
	}
}

func (s *Settled) lost(was *forge.Held, a *sites.Answer) {
	now := *was
	now.Hidden = a.Fate == sites.FateHidden
	if was.Lost.IsZero() {
		now.Lost = a.Asked
	} else if was.Hidden == now.Hidden {
		return
	}
	s.Write = append(s.Write, now)
}
