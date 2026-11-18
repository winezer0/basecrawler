package crawler

import (
	"fmt"
	"testing"
)

func TestChunkQueueDoesNotStarvePages(t *testing.T) {
	var in []task
	for i := 0; i < 100; i++ {
		in = append(in, priorityTask(fmt.Sprintf("/_app/%03d.js", i), "script", false))
	}
	in = append(in, priorityTask("/playground", "a", false))
	for _, stable := range []bool{false, true} {
		var got []task
		if stable {
			got = orderTasksStable(in)
		} else {
			got = orderTasks(in)
		}
		if got[0].url.Path != "/_app/000.js" || got[4].url.Path != "/playground" {
			t.Fatalf("page starved: stable=%v first=%v", stable, taskOrder(got[:6]))
		}
	}
	if !shouldDeferPage("next-data:route", "", false) {
		t.Fatal("derived data must not starve observed navigation")
	}
}

func TestNavigationBranchesShareBudget(t *testing.T) {
	var in []task
	for i := 0; i < 40; i++ {
		in = append(in, priorityTask(fmt.Sprintf("/_app/%03d.js", i), "script", false))
	}
	for i := 0; i < 100; i++ {
		in = append(in, priorityTask(fmt.Sprintf("/docs/%03d", i), "a", false))
	}
	in = append(in, priorityTask("/playground", "a", false))
	got := orderTasksStable(in)
	if got[9].url.Path != "/playground" {
		t.Fatalf("dense branch starved navigation: %v", taskOrder(got[:10]))
	}
}
