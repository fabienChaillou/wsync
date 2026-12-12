package model

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestRunRequest_Validate(t *testing.T) {
	tooMany := map[string]string{}
	for i := 0; i <= MaxVariables; i++ {
		tooMany[fmt.Sprintf("v%d", i)] = "x"
	}
	tests := []struct {
		name    string
		req     RunRequest
		wantErr bool
	}{
		{"empty", RunRequest{}, false},
		{"valid", RunRequest{Variables: map[string]string{"pet_prefix": "dev", "pet_length": "3"}}, false},
		{"invalid name", RunRequest{Variables: map[string]string{"pet prefix": "dev"}}, true},
		{"injection attempt", RunRequest{Variables: map[string]string{"x=y -destroy": "1"}}, true},
		{"value too long", RunRequest{Variables: map[string]string{"a": strings.Repeat("x", 1025)}}, true},
		{"too many", RunRequest{Variables: tooMany}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.req.Validate(); (err != nil) != tt.wantErr {
				t.Errorf("err = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestStatus_IsTerminal(t *testing.T) {
	terminal := []Status{StatusCompleted, StatusFailed, StatusCanceled, StatusTerminated, StatusTimedOut, StatusContinuedAsNew}
	for _, s := range terminal {
		if !s.IsTerminal() {
			t.Errorf("%s should be terminal", s)
		}
	}
	for _, s := range []Status{StatusRunning, StatusUnknown} {
		if s.IsTerminal() {
			t.Errorf("%s should not be terminal", s)
		}
	}
}

// Le JSON doit rester compatible avec workflows.Input / workflows.Result du worker.
func TestJSONContractWithWorker(t *testing.T) {
	b, err := json.Marshal(RunRequest{Variables: map[string]string{"pet_prefix": "dev"}, PlanOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `{"variables":{"pet_prefix":"dev"},"plan_only":true}`; got != want {
		t.Errorf("request json = %s, want %s", got, want)
	}

	workerResult := `{"workspace_dir":"/w/x","applied":true,
		"steps":[{"step":"init","stdout":"ok","duration_ms":12}],
		"outputs":{"pet_name":"dev-cat","port":8042}}`
	var res WorkflowResult
	if err := json.Unmarshal([]byte(workerResult), &res); err != nil {
		t.Fatal(err)
	}
	if !res.Applied || res.WorkspaceDir != "/w/x" || len(res.Steps) != 1 || res.Steps[0].DurationMs != 12 || res.Outputs["pet_name"] != "dev-cat" {
		t.Errorf("unexpected decode: %+v", res)
	}
}

func TestSplitMessage(t *testing.T) {
	msg := "terraform plan failed: terraform plan -input=false: exit status 1\n" +
		"Error: Value for undeclared variable\n\n" +
		"A variable named \"property1\" was assigned on the command line, but the root\r\n" +
		"module does not declare a variable of that name.   \n\n"

	gotMsg, gotDetails := SplitMessage(msg)

	if gotMsg != "terraform plan failed: terraform plan -input=false: exit status 1" {
		t.Errorf("message = %q", gotMsg)
	}
	want := []string{
		"Error: Value for undeclared variable",
		`A variable named "property1" was assigned on the command line, but the root`,
		"module does not declare a variable of that name.",
	}
	if strings.Join(gotDetails, "|") != strings.Join(want, "|") {
		t.Errorf("details = %#v, want %#v", gotDetails, want)
	}
}

func TestSplitMessage_Edges(t *testing.T) {
	if m, d := SplitMessage(""); m != "" || d != nil {
		t.Errorf("empty: %q %v", m, d)
	}
	if m, d := SplitMessage("\n\n  single line  \n"); m != "single line" || len(d) != 0 {
		t.Errorf("single: %q %v", m, d)
	}
}
