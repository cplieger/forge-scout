package main

import (
	"net/http"
	"testing"

	"github.com/cplieger/forge-scout/internal/app"
	"github.com/cplieger/go/process/job"
)

// TestNumbers holds that the readings and the count of the hour come together
// in one list, and that it can be asked for a part.
func TestNumbers(t *testing.T) {
	w := newWorld(t)
	w.repo(ann, 1, "app")
	w.repo(ann, 2, "tool")
	w.pull("ann/app", 1, "good")
	w.pull("ann/tool", 2, "good too")
	w.issue("ann/app", 3, "asked", "bob")
	w.workflow("ann/app", "active")
	w.run("ann/app", 1, 100, 3*day, "success")
	w.run("ann/app", 1, 101, 3*day, "failure")
	w.connect(t, ann, 11, true)
	w.mustRead(t, 1)
	j, _, err := w.scout.runner.Start(t.Context(), "count_day", "", "ann", nil)
	if err == nil {
		j, err = w.scout.runner.Wait(t.Context(), j.ID)
	}
	if err != nil || j.State != job.Done {
		t.Fatalf("the count = %+v, %v", j, err)
	}
	items := get[app.NumbersList](t, w, "/api/numbers").Items
	if len(items) != 31 {
		t.Fatalf("%d days, want today and the 30 before", len(items))
	}
	today, then := items[30], items[27]
	if today.PullRequests != 2 || today.Issues != 1 || today.Repositories != 2 || today.Waiting["ready"] != 2 || today.Waiting["from_others"] != 1 || len(today.Missing) != 0 {
		t.Errorf("today = %+v", today)
	}
	if then.Runs != (app.NumbersRuns{Passed: 1, Failed: 1}) || then.Repositories != 0 || len(then.Missing) != 2 {
		t.Errorf("three days ago = %+v", then)
	}
	one := get[app.NumbersList](t, w, "/api/numbers?repository=ann/tool&site=1&from="+today.Day+"&to="+today.Day).Items
	if len(one) != 1 || one[0].PullRequests != 1 || one[0].Issues != 0 || one[0].Repositories != 1 {
		t.Errorf("one repository today = %+v", one)
	}
	for path, status := range map[string]int{"?from=yesterday": http.StatusBadRequest, "?site=9": http.StatusNotFound} {
		if a := w.call(t, "GET", "/api/numbers"+path, nil); a.status != status {
			t.Errorf("%s = %d %s", path, a.status, a.body)
		}
	}
}
