package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/half"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/modules/findings"
	"github.com/cplieger/forge-scout/internal/modules/workflows"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forge-scout/internal/store"
)

// rounds reads n rounds into a store in data, and prints a line for each.
func rounds(ctx context.Context, r *sites.Reader, web string, owners []string, n int, data string, rep *report, gate *half.Gate, out io.Writer) error {
	files, err := store.Open(ctx, data, "trial", slog.Default())
	if err != nil {
		return err
	}
	defer func() { _ = files.Close(context.WithoutCancel(ctx)) }()
	s := keep.New(files.Own)
	usage, err := s.Usage(ctx)
	if err != nil {
		return err
	}
	gate.Restore(usage)
	c := poll.Connection{Reader: r, Store: s, Owners: owners}
	if workflows.Offered(r.Client()) {
		c.Workflows = workflows.Source{}
	}
	if os.Getenv("FORGE_FINDINGS") != "" {
		c.Findings = findings.Source{}
	}
	at := &keep.Connection{Key: "trial", Kind: "github", Web: web}
	if err := s.SaveConnection(ctx, at, 0); err != nil {
		return err
	}
	c.ID, c.Site = at.ID, at.Site
	enc := json.NewEncoder(out)
	for i := range n {
		if i > 0 {
			// A site's second limit counts what comes in one minute.
			time.Sleep(90 * time.Second)
		}
		// The first and the last round read the whole lists: what the last one
		// writes is what the looks between them did not see.
		line, err := measured(ctx, &c, rep, gate, i == 0, i > 0 && i < n-1)
		if err != nil {
			return err
		}
		line["round"] = i + 1
		if err := enc.Encode(line); err != nil {
			return err
		}
	}
	return nil
}

// measured is one round with what it changed and what the last hour took.
func measured(ctx context.Context, c *poll.Connection, rep *report, gate *half.Gate, repositories, look bool) (map[string]any, error) {
	before, err := c.Store.Known(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	line, err := round(ctx, c, rep, repositories, look)
	if err != nil {
		return nil, err
	}
	after, err := c.Store.Known(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	usage, used := gate.Usage(), map[string]int{}
	for i := range usage {
		used[usage[i].Pool.Name] += usage[i].Calls
	}
	line["used"], line["changed"] = used, fields(before, after)
	return line, c.Store.SaveUsage(ctx, usage)
}

// fields counts what is new in after.
func fields(before, after map[forge.Address]*forge.Held) map[string]int {
	out := map[string]int{}
	for k, now := range after {
		was := before[k]
		if was == nil {
			out["new"]++
			continue
		}
		for name, differs := range map[string]bool{
			"updated": !now.Item.Updated.Equal(was.Item.Updated), "head": now.Item.Head != was.Item.Head, "checks": now.Item.Checks != was.Item.Checks,
			"mergeable": now.Item.Mergeable != was.Item.Mergeable, "why": now.Item.Why != was.Item.Why,
			"last_word": (now.Item.LastWord == nil) != (was.Item.LastWord == nil), "title": now.Item.Title != was.Item.Title,
		} {
			if differs {
				out[name]++
			}
		}
	}
	return out
}

// round reads one round, the repositories too where repositories is set, and
// answers what it changed and what it cost.
func round(ctx context.Context, c *poll.Connection, rep *report, repositories, look bool) (map[string]any, error) {
	began, calls, free := time.Now(), rep.Calls, rep.Free
	var told poll.Told
	if repositories {
		if err := c.Repositories(ctx, &told); err != nil {
			return nil, err
		}
	}
	runs := os.Getenv("FORGE_RUNS")
	read := c.Items
	if look {
		read = c.Changes
	}
	steps := []struct {
		read func() error
		on   bool
	}{
		{on: runs != "only", read: func() error { return read(ctx, &told) }},
		{on: runs != "", read: func() error { return c.Runs(ctx, time.Now(), false, &told) }},
		{on: runs != "" && repositories, read: func() error { return c.ReadWorkflows(ctx, time.Now(), true, &told) }},
		{on: !look, read: func() error { return c.ReadFindings(ctx, &told) }},
	}
	for _, s := range steps {
		if !s.on {
			continue
		}
		if err := s.read(); err != nil {
			return nil, err
		}
	}
	site := poll.Site{Store: c.Store, ID: c.Site, Persons: []string{c.Reader.Login()}}
	judging := time.Now()
	waits, changed, err := site.Judge(ctx, judging)
	if err != nil {
		return nil, err
	}
	judged := time.Since(judging)
	known, err := c.Store.Known(ctx, c.ID)
	return map[string]any{
		"look": look, "seconds": time.Since(began).Seconds(), "calls": rep.Calls - calls, "unchanged": rep.Free - free, "open": len(known),
		"wrote": told.Wrote, "left": told.Left, "asked": told.Asked, "cut": told.Cut, "runs": told.Runs, "runs_asked": told.RunsAsked, "findings": told.Findings, "resolved": told.Resolved, "waits": waits, "waits_changed": changed, "judged_ms": judged.Milliseconds(),
	}, err
}
