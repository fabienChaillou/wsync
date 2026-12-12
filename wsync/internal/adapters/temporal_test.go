package adapters

import (
	"testing"

	enumspb "go.temporal.io/api/enums/v1"

	"example.com/wsync/internal/wsync"
)

func TestMapStatus(t *testing.T) {
	cases := map[enumspb.WorkflowExecutionStatus]string{
		enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING:    wsync.ExecRunning,
		enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED:  wsync.ExecCompleted,
		enumspb.WORKFLOW_EXECUTION_STATUS_FAILED:     wsync.ExecFailed,
		enumspb.WORKFLOW_EXECUTION_STATUS_CANCELED:   wsync.ExecCanceled,
		enumspb.WORKFLOW_EXECUTION_STATUS_TERMINATED: wsync.ExecTerminated,
		enumspb.WORKFLOW_EXECUTION_STATUS_TIMED_OUT:  wsync.ExecTimedOut,
	}
	for in, want := range cases {
		if got := mapStatus(in); got != want {
			t.Errorf("%v: got %s, want %s", in, got, want)
		}
	}
}
