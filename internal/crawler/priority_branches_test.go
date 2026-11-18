package crawler

import (
	"fmt"
	"testing"
)

func TestNestedBranchesShareBudgetWithoutDroppingTasks(t *testing.T) {
	for _, prefix := range []string{"/docs/", "/different-root/"} {
		var tasks []task
		for i := 0; i < 60; i++ {
			tasks = append(tasks, priorityTask(fmt.Sprintf("%sdense/%03d", prefix, i), "a", false))
		}
		tasks = append(tasks, priorityTask(prefix+"rare/detail", "a", false))
		got := interleavePathBranches(tasks, 0)
		if len(got) != len(tasks) || got[1].url.Path != prefix+"rare/detail" {
			t.Fatalf("branch starved: %v", taskOrder(got[:3]))
		}
		seen := map[string]bool{}
		for _, r := range got {
			if seen[r.url.String()] {
				t.Fatal("duplicate")
			}
			seen[r.url.String()] = true
		}
	}
}
