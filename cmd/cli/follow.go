package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// errReported marks errors that were already explained on screen, so main exits with a
// failure status without printing them again.
var errReported = errors.New("error already shown to the user")

// errInterrupted marks a deploy that is no longer being followed because of Ctrl-C.
var errInterrupted = errors.New("stopped waiting for the deployment")

// readSSE passes the text of every "data:" line of a Server-Sent Events stream to fn
// and returns once the stream ends with "event: end" or the body closes.
func readSSE(body io.Reader, fn func(line string) error) error {
	br := bufio.NewReader(body)
	for {
		raw, err := br.ReadString('\n')
		s := strings.TrimRight(raw, "\r\n")
		switch {
		case s == "event: end":
			return nil
		case strings.HasPrefix(s, "data: "):
			if err := fn(strings.TrimPrefix(s, "data: ")); err != nil {
				return err
			}
		}
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

// streamLogs replays a deployment log and follows it until it ends, passing every
// line to fn. The request stops when ctx is cancelled.
func streamLogs(ctx context.Context, c *client, path string, fn func(line string) error) error {
	resp, err := c.doWithContext(ctx, http.MethodGet, path, "", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return readSSE(resp.Body, fn)
}

// deployDisplay prints a deployment log as one line per phase, with the log's own
// lines indented under the phase they belong to. It keeps every line so a failure can
// be summarised from the complete log.
type deployDisplay struct {
	w       io.Writer
	id      int64
	idShown bool
	phase   string
	lines   []string
}

func newDeployDisplay(w io.Writer, id int64) *deployDisplay {
	return &deployDisplay{w: w, id: id}
}

// announce prints the header of a phase that has started, such as uploading.
func (d *deployDisplay) announce(header string) {
	d.phase = header
	fmt.Fprintln(d.w, header)
}

// header switches to a new phase, naming the deployment in the first header it prints.
func (d *deployDisplay) header(name string) {
	if d.phase == name {
		return
	}
	if !d.idShown && d.id != 0 {
		name += fmt.Sprintf(" (deployment %d)", d.id)
		d.idShown = true
	}
	d.announce(name)
}

// line shows one log line. The lines that mark a new phase become phase headers, the
// final "live at" line is held back until the status is known, and everything else is
// indented under the current phase.
func (d *deployDisplay) line(s string) error {
	d.lines = append(d.lines, s)
	switch {
	case strings.HasPrefix(s, "building "):
		d.header("Building…")
	case strings.HasPrefix(s, "rolling out "):
		d.header("Deploying…")
	case strings.HasPrefix(s, "live at "):
	default:
		if d.phase == "" {
			fmt.Fprintln(d.w, s)
		} else {
			fmt.Fprintf(d.w, "  %s\n", s)
		}
	}
	return nil
}

// followDeployment streams a deployment's log to disp until it ends and reports the
// outcome: the address when the app is live, a summary when it failed, or how to check
// later when the user stops waiting or the connection is lost.
func followDeployment(ctx context.Context, c *client, p *project, d deployment, disp *deployDisplay) error {
	if err := streamLogs(ctx, c, d.LogsURL, disp.line); err != nil {
		if ctx.Err() != nil {
			printStoppedWaiting(disp.w, d.ID)
			return errInterrupted
		}
		fmt.Fprintf(disp.w, "\nLost the connection to the server; deployment %d keeps running there.\nCheck on it with `slipway status`, or read its log with `slipway logs %d`.\n", d.ID, d.ID)
		return fmt.Errorf("%w: %v", errReported, err)
	}
	if err := c.jsonWithContext(ctx, http.MethodGet, fmt.Sprintf("/deployments/%d", d.ID), nil, &d); err != nil {
		if ctx.Err() != nil {
			printStoppedWaiting(disp.w, d.ID)
			return errInterrupted
		}
		return err
	}
	if d.Status != "running" {
		printFailureSummary(disp.w, d, disp.lines)
		return errReported
	}
	fmt.Fprintf(disp.w, "\nlive at %s\n", p.URL)
	return nil
}

// printStoppedWaiting reassures someone who pressed Ctrl-C that nothing was cancelled.
func printStoppedWaiting(w io.Writer, id int64) {
	fmt.Fprintf(w, "\nStopped waiting, but deployment %d continues on the server.\nCheck on it with `slipway status`, or read its log with `slipway logs %d`.\n", id, id)
}
