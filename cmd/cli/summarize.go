package main

import (
	"fmt"
	"io"
	"regexp"
	"strings"
)

// maxRelevantLines caps how much of a failed deployment's log is repeated in the summary.
const maxRelevantLines = 15

// separator is the line BuildKit prints around the output of a failing build step.
const separator = "------"

// errorMarkers are the fragments that mark a log line as explaining a failure.
var errorMarkers = []string{
	"ERROR", "error", "Error", "npm ERR", "ERR!", "ModuleNotFoundError", "SyntaxError",
	"fatal:", "failed", "Failed",
}

// stepPrefix strips BuildKit's "#10 12.34 " or plain progress's "12.34 " prefix so the
// same output can be recognised when BuildKit repeats it after a separator.
var stepPrefix = regexp.MustCompile(`^(?:#\d+ )?(?:\d+(?:\.\d+)? )?`)

// Hints are the plain-language sentences printed after the lines of a failed deployment.
// They only describe what the log shows; none of them guesses at a cause.
const (
	hintBuild       = "The build step failed. The lines above come from your app's build command (usually `npm run build`); fix the error it reports and deploy again."
	hintPython      = "A Python dependency could not be installed. The lines above come from pip, Python's package installer; check the package names in requirements.txt and deploy again."
	hintPort        = "The app built but did not start listening on the expected port. Check that the app listens on the port shown in the log."
	hintUnsupported = "Slipway could not recognise this project. It looks for a Dockerfile, a package.json, an index.html, or a Python, Go, PHP or Rust app; add one of these (a Dockerfile works for any app) and deploy again."
	hintDefault     = "The deployment did not succeed. The most relevant lines from the log are shown above; the full log is available with `slipway logs %d`."
)

// relevantLines picks the lines of a deployment log that best explain what went wrong:
//   - lines containing an error marker, taken as whole contiguous blocks from the end of
//     the log so the final failure wins over anything earlier;
//   - then, while there is room, the output of the failing build step (the last block
//     between two separators) and, once an error line was found, the line naming the
//     detected framework and port.
//
// Separators, timestamp-only lines and lines already chosen are left out.
func relevantLines(log []string) []string {
	s := newLineSelector(log)
	runs := markerRuns(log)
	for r := len(runs) - 1; r >= 0 && s.count < maxRelevantLines; r-- {
		run := runs[r]
		if s.count+len(run) <= maxRelevantLines {
			for _, i := range run {
				s.take(i)
			}
			continue
		}
		// A block longer than the budget is shown by its end, which holds the cause.
		for i := len(run) - 1; i >= 0 && s.count < maxRelevantLines; i-- {
			s.take(run[i])
		}
	}
	if seps := separatorIndices(log); len(seps) >= 2 {
		for i := seps[len(seps)-1] - 1; i > seps[len(seps)-2] && s.count < maxRelevantLines; i-- {
			s.take(i)
		}
	}
	if s.count == 0 {
		return nil
	}
	for i := len(log) - 1; i >= 0 && s.count < maxRelevantLines; i-- {
		if strings.HasPrefix(log[i], "detected ") {
			s.take(i)
		}
	}
	return s.lines()
}

// lineSelector remembers which log lines were chosen, in log order and without repeats.
type lineSelector struct {
	log      []string
	chosen   map[int]bool
	seenText map[string]bool
	count    int
}

func newLineSelector(log []string) *lineSelector {
	return &lineSelector{log: log, chosen: map[int]bool{}, seenText: map[string]bool{}}
}

// take adds the line at i unless it is a separator, a timestamp-only line, already
// chosen, or a repeat of a chosen line with a different step prefix.
func (s *lineSelector) take(i int) {
	if s.chosen[i] || isSeparator(s.log[i]) {
		return
	}
	key := strings.TrimSpace(stepPrefix.ReplaceAllString(s.log[i], ""))
	if key == "" || s.seenText[key] {
		return
	}
	s.chosen[i] = true
	s.seenText[key] = true
	s.count++
}

func (s *lineSelector) lines() []string {
	var out []string
	for i, line := range s.log {
		if s.chosen[i] {
			out = append(out, line)
		}
	}
	return out
}

// markerRuns groups the marker lines of a log into blocks of consecutive line numbers.
func markerRuns(log []string) [][]int {
	var runs [][]int
	var run []int
	for i, line := range log {
		if !isSeparator(line) && !containsAny(line, errorMarkers) {
			continue
		}
		if len(run) > 0 && i != run[len(run)-1]+1 {
			runs = append(runs, run)
			run = nil
		}
		run = append(run, i)
	}
	if len(run) > 0 {
		runs = append(runs, run)
	}
	return runs
}

func separatorIndices(log []string) []int {
	var idx []int
	for i, line := range log {
		if isSeparator(line) {
			idx = append(idx, i)
		}
	}
	return idx
}

func isSeparator(line string) bool { return strings.HasPrefix(line, separator) }

func containsAny(s string, subs []string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// hintRules match a log line to the hint that explains it. The first rule hit on the
// last matching line of the log wins, because that is where the failure is reported.
var hintRules = []struct {
	marks []string
	hint  string
}{
	{[]string{"unsupported project"}, hintUnsupported},
	{[]string{"timed out waiting for endpoints"}, hintPort},
	{[]string{"ModuleNotFoundError", "pip install", "No matching distribution"}, hintPython},
	{[]string{"npm ERR", "npm run build"}, hintBuild},
}

// hintFor returns the hint for the cause the lines describe, or "" when they match no
// known cause. Lines are checked from the end, where the failure is reported.
func hintFor(lines []string) string {
	for i := len(lines) - 1; i >= 0; i-- {
		for _, rule := range hintRules {
			if containsAny(lines[i], rule.marks) {
				return rule.hint
			}
		}
	}
	return ""
}

// printFailureSummary explains a failed deployment after its log has been streamed: the
// deployment id and status, the lines that show why it failed, and what to do next.
func printFailureSummary(w io.Writer, d deployment, log []string) {
	lines := relevantLines(log)
	if len(lines) == 0 && d.Error != "" {
		lines = []string{"failed: " + d.Error}
	}
	fmt.Fprintf(w, "\nDeployment %d %s.\n", d.ID, outcome(d.Status))
	for _, line := range lines {
		fmt.Fprintf(w, "  %s\n", line)
	}
	if hint := hintFor(lines); hint != "" {
		fmt.Fprintf(w, "\n%s\n", hint)
		fmt.Fprintf(w, "The full log is available with `slipway logs %d`.\n", d.ID)
		return
	}
	fmt.Fprintf(w, "\n"+hintDefault+"\n", d.ID)
}

// outcome describes a deployment's final status in a sentence.
func outcome(status string) string {
	if status == "failed" {
		return "failed"
	}
	return "stopped while " + status
}
