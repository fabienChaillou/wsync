package workflows

import "testing"

func TestCatalogIsConsistent(t *testing.T) {
	for _, d := range All() {
		if d.Name == "" || d.TaskQueue == "" {
			t.Fatalf("incomplete definition: %+v", d)
		}
		got, ok := Lookup(d.Name)
		if !ok || got != d {
			t.Fatalf("lookup mismatch for %s", d.Name)
		}
	}
}

func TestByTaskQueue(t *testing.T) {
	q := ByTaskQueue()
	if len(q[TaskQueueActions]) != 1 || q[TaskQueueActions][0].Name != RunAction {
		t.Fatalf("unexpected actions queue: %+v", q[TaskQueueActions])
	}
	if len(q) < 2 {
		t.Fatalf("expected several task queues, got %d", len(q))
	}
}

func TestActionWorkflowID(t *testing.T) {
	if got := ActionWorkflowID("abc"); got != "action-abc" {
		t.Fatalf("got %q", got)
	}
}
