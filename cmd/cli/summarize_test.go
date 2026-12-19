package main

import (
	"bytes"
	"strings"
	"testing"
)

// npmBuildLog is a failed `npm run build` as the server records it: BuildKit's step
// output, the step error, then the same output again between separators.
var npmBuildLog = []string{
	"detected next on port 3000",
	"generated a Dockerfile for next",
	"building registry.local/slipway/prj-3:d12",
	"#1 [internal] load build definition from Dockerfile",
	"#1 transferring dockerfile: 1.2kB done",
	"#1 DONE 0.1s",
	"#7 [3/5] RUN npm ci",
	"#7 45.1 added 312 packages in 41s",
	"#7 DONE 45.2s",
	"#10 [4/5] RUN npm run build",
	"#10 1.2 ",
	"#10 1.2 > app@0.1.0 build",
	"#10 1.2 > vite build",
	"#10 1.2 ",
	"#10 2.5 error TS2307: Cannot find module './components/Foo'.",
	"#10 2.5 ",
	"#10 3.6 npm ERR! code ELIFECYCLE",
	"#10 3.6 npm ERR! errno 1",
	"#10 3.6 npm ERR! app@0.1.0 build: `vite build`",
	"#10 3.6 npm ERR! Exit status 1",
	"#10 3.6 npm ERR! Failed at the app@0.1.0 build script.",
	"#10 3.6 npm ERR! This is probably not a problem with npm. There is likely additional logging output above.",
	"#10 3.6 ",
	"#10 ERROR: process \"/bin/sh -c npm run build\" did not complete successfully: exit code: 1",
	"------",
	" > [4/5] RUN npm run build:",
	"2.5 ",
	"2.5 error TS2307: Cannot find module './components/Foo'.",
	"2.5 ",
	"3.6 npm ERR! code ELIFECYCLE",
	"3.6 npm ERR! errno 1",
	"3.6 npm ERR! app@0.1.0 build: `vite build`",
	"3.6 npm ERR! Exit status 1",
	"3.6 npm ERR! Failed at the app@0.1.0 build script.",
	"3.6 npm ERR! This is probably not a problem with npm. There is likely additional logging output above.",
	"3.6 ",
	"------",
	"failed: build: failed to solve: process \"/bin/sh -c npm run build\" did not complete successfully: exit code: 1",
}

// goBuildLog fails with output that has no error marker of its own; only the step
// error and the separator block reveal the cause.
var goBuildLog = []string{
	"detected go on port 8080",
	"generated a Dockerfile for go",
	"building registry.local/slipway/prj-4:d7",
	"#7 [4/5] RUN go build ./...",
	"#7 12.3 # github.com/acme/widget",
	"#7 12.3 ./main.go:8:2: undefined: greet",
	"#7 ERROR: process \"/bin/sh -c go build ./...\" did not complete successfully: exit code: 2",
	"------",
	" > [4/5] RUN go build ./...:",
	"12.3 # github.com/acme/widget",
	"12.3 ./main.go:8:2: undefined: greet",
	"------",
	"failed: build: failed to solve: process \"/bin/sh -c go build ./...\" did not complete successfully: exit code: 2",
}

var endpointTimeoutLog = []string{
	"detected next on port 3000",
	"building registry.local/slipway/prj-3:d13",
	"#1 DONE 0.1s",
	"pushed registry.local/slipway/prj-3:d13",
	"rolling out in namespace prj-3",
	"application status: running",
	"failed: timed out waiting for endpoints of service prj-3/main: no endpointslices for service prj-3/main yet",
}

func TestRelevantLinesPrefersLastBlockOfNpmFailure(t *testing.T) {
	got := relevantLines(npmBuildLog)
	joined := strings.Join(got, "\n")
	for _, want := range []string{
		"#10 ERROR: process \"/bin/sh -c npm run build\" did not complete successfully: exit code: 1",
		" > [4/5] RUN npm run build:",
		"2.5 error TS2307: Cannot find module './components/Foo'.",
		"3.6 npm ERR! code ELIFECYCLE",
		"failed: build: failed to solve: process \"/bin/sh -c npm run build\" did not complete successfully: exit code: 1",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in:\n%s", want, joined)
		}
	}
	for _, unwanted := range []string{"#10 3.6 npm ERR!", "#10 2.5 error", "------", "#7 [3/5]", "#1 [internal]", "generated a Dockerfile"} {
		if strings.Contains(joined, unwanted) {
			t.Errorf("did not expect %q in:\n%s", unwanted, joined)
		}
	}
	if len(got) > maxRelevantLines {
		t.Errorf("got %d lines, want at most %d:\n%s", len(got), maxRelevantLines, joined)
	}
	if got[0] != "detected next on port 3000" {
		t.Errorf("first line = %q, want the detected-framework line", got[0])
	}
}

func TestRelevantLinesShowsOutputOfFailingStep(t *testing.T) {
	got := strings.Join(relevantLines(goBuildLog), "\n")
	for _, want := range []string{"./main.go:8:2: undefined: greet", " > [4/5] RUN go build ./...:", "#7 ERROR: process", "failed: build: failed to solve"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "#7 12.3 ./main.go") {
		t.Errorf("expected the separator block's copy, not the prefixed one:\n%s", got)
	}
}

func TestRelevantLinesForServerSideFailure(t *testing.T) {
	got := relevantLines(endpointTimeoutLog)
	want := []string{
		"detected next on port 3000",
		"failed: timed out waiting for endpoints of service prj-3/main: no endpointslices for service prj-3/main yet",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestRelevantLinesKeepsToBudget(t *testing.T) {
	var log []string
	for i := 0; i < 40; i++ {
		log = append(log, "ERROR: problem "+string(rune('A'+i)))
	}
	log = append(log, "failed: something else")
	got := relevantLines(log)
	if len(got) != maxRelevantLines {
		t.Fatalf("got %d lines, want %d", len(got), maxRelevantLines)
	}
	if got[len(got)-1] != "failed: something else" {
		t.Errorf("last line = %q, want the failure line", got[len(got)-1])
	}
	if got[0] != log[len(log)-maxRelevantLines] {
		t.Errorf("first line = %q, want the newest lines that fit: %q", got[0], log[len(log)-maxRelevantLines])
	}
}

func TestRelevantLinesEmpty(t *testing.T) {
	if got := relevantLines(nil); len(got) != 0 {
		t.Errorf("got %v, want nothing", got)
	}
	if got := relevantLines([]string{"detected next on port 3000", "building image"}); len(got) != 0 {
		t.Errorf("got %v, want nothing from a log without markers", got)
	}
}

func TestHintFor(t *testing.T) {
	cases := []struct {
		name  string
		lines []string
		want  string
	}{
		{"npm failure", relevantLines(npmBuildLog), hintBuild},
		{"build command only", []string{`#10 ERROR: process "/bin/sh -c npm run build" did not complete successfully`}, hintBuild},
		{"missing python module", []string{`  File "app.py", line 1, in <module>`, `ModuleNotFoundError: No module named 'flask'`}, hintPython},
		{"pip failure", []string{"12.3 ERROR: No matching distribution found for requests2"}, hintPython},
		{"port not listening", relevantLines(endpointTimeoutLog), hintPort},
		{"unrecognised project", []string{"failed: detect: unsupported project (no Dockerfile, package.json, index.html, Python, Go, PHP or Rust app found)"}, hintUnsupported},
		{"unknown cause", []string{"failed: application is unhealthy: crash loop"}, ""},
		{"nothing", nil, ""},
		{"last failure wins over an earlier one", []string{"npm ERR! code ELIFECYCLE", "failed: timed out waiting for endpoints of service prj-3/main"}, hintPort},
		{"last failure wins over pip", []string{`#10 ERROR: process "/bin/sh -c pip install -r requirements.txt"`, "npm ERR! Failed at the app@0.1.0 build script."}, hintBuild},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := hintFor(tc.lines); got != tc.want {
				t.Errorf("hintFor = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPrintFailureSummaryWithHint(t *testing.T) {
	var out bytes.Buffer
	printFailureSummary(&out, deployment{ID: 12, Status: "failed", Error: "build: failed to solve"}, npmBuildLog)
	got := out.String()
	for _, want := range []string{
		"\nDeployment 12 failed.\n",
		"  #10 ERROR: process \"/bin/sh -c npm run build\"",
		"\n" + hintBuild + "\n",
		"The full log is available with `slipway logs 12`.\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestPrintFailureSummaryFallsBackToServerError(t *testing.T) {
	var out bytes.Buffer
	d := deployment{ID: 12, Status: "failed", Error: "timed out waiting for endpoints of service prj-3/main"}
	printFailureSummary(&out, d, nil)
	got := out.String()
	for _, want := range []string{"  failed: timed out waiting for endpoints of service prj-3/main\n", hintPort} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestPrintFailureSummaryDefaultHint(t *testing.T) {
	var out bytes.Buffer
	printFailureSummary(&out, deployment{ID: 12, Status: "failed"}, nil)
	want := "\nDeployment 12 failed.\n\nThe deployment did not succeed. The most relevant lines from the log are shown above; the full log is available with `slipway logs 12`.\n"
	if got := out.String(); got != want {
		t.Errorf("got:\n%q\nwant:\n%q", got, want)
	}
}

func TestOutcome(t *testing.T) {
	for status, want := range map[string]string{"failed": "failed", "building": "stopped while building", "deploying": "stopped while deploying"} {
		if got := outcome(status); got != want {
			t.Errorf("outcome(%q) = %q, want %q", status, got, want)
		}
	}
}
