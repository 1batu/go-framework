package workflow

import (
	"encoding/json/jsontext"
	"maps"
	"strings"
	"time"
)

// RunInfo is a run's status, steps, and output or error, as [Find] reads
// it. It encodes as JSON, so a handler may return it for a progress page.
type RunInfo struct {
	ID       RunID  `json:"id"`
	Workflow string `json:"workflow"`
	Status   Status `json:"status"`
	// Output is what the workflow returned, as JSON, or nil when the run
	// hasn't completed or its data was deleted.
	Output jsontext.Value `json:"output"`
	// Error is the error the run failed with, or the reason it was
	// cancelled.
	Error string `json:"error,omitempty"`
	// WakeAt is when the run next has something to do, or the zero time
	// when it has ended or waits only for a resume.
	WakeAt     time.Time `json:"wake_at,omitzero"`
	CreatedAt  time.Time `json:"created_at"`
	FinishedAt time.Time `json:"finished_at,omitzero"`
	// Attributes are the run's labels, from its start and
	// [Run.SetAttribute].
	Attributes map[string]string `json:"attributes"`
	// Purged reports that the run's data was deleted when it finished,
	// since it started with [PendingStart.PurgeWhenFinished].
	Purged bool `json:"purged"`
	// Steps are the run's steps, sleeps, waits, and inbox reads, in the
	// order the run first reached them.
	Steps []StepInfo `json:"steps"`
}

// StepInfo is one step, sleep, wait, or inbox read of a [RunInfo].
type StepInfo struct {
	Kind Kind `json:"kind"`
	// Name is the step's or sleep's name, the wait's token, or the inbox's
	// token and the read's number, as in expenses.7.votes #2.
	Name   string `json:"name"`
	Status Status `json:"status"`
	// Tries is how many times the step has been tried. A step whose output
	// a test replaced has 0.
	Tries int `json:"tries"`
	// Error is the error from the step's last failed try.
	Error string `json:"error,omitempty"`
	// WakeAt is when the sleep ends, the wait times out, or the step is
	// tried again, or the zero time.
	WakeAt     time.Time `json:"wake_at,omitzero"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at,omitzero"`
	// TimedOut reports a wait or inbox read that timed out before a resume
	// gave it a value.
	TimedOut bool `json:"timed_out"`
}

// NewRunInfo returns the info of a run that a store keeps, with its
// entries.
func NewRunInfo(run RunRecord, entries []Entry) RunInfo {
	info := RunInfo{
		ID:         run.ID,
		Workflow:   run.Workflow,
		Status:     run.Status,
		Error:      run.Error,
		CreatedAt:  run.CreatedAt,
		FinishedAt: run.FinishedAt,
		Attributes: maps.Clone(run.Attributes),
		Purged:     run.Purge && run.Status.Ended(),
		Steps:      make([]StepInfo, len(entries)),
	}
	if info.Attributes == nil {
		info.Attributes = map[string]string{}
	}
	if !run.Status.Ended() {
		info.WakeAt = run.WakeAt
	}
	if run.Output != "" {
		info.Output = jsontext.Value(run.Output)
	}
	for i, entry := range entries {
		waits := entry.Kind == KindWait || entry.Kind == KindInbox
		info.Steps[i] = StepInfo{
			Kind:       entry.Kind,
			Name:       entry.Name,
			Status:     entry.Status,
			Tries:      entry.Tries,
			Error:      entry.Error,
			WakeAt:     entry.WakeAt,
			StartedAt:  entry.StartedAt,
			FinishedAt: entry.FinishedAt,
			TimedOut:   waits && entry.Status == Completed && entry.Output == "",
		}
	}

	return info
}

// WaitingFor returns the tokens the run waits for, with a wait or an inbox.
func (r RunInfo) WaitingFor() []string {
	var tokens []string
	for _, step := range r.Steps {
		if step.Status != Pending {
			continue
		}
		switch step.Kind {
		case KindWait:
			tokens = append(tokens, step.Name)
		case KindInbox:
			if i := strings.LastIndex(step.Name, " #"); i >= 0 {
				tokens = append(tokens, step.Name[:i])
			}
		}
	}

	return tokens
}

// Step returns the run's step, sleep, wait, or inbox read of the kind with
// the name, and false when the run hasn't reached it.
func (r RunInfo) Step(kind Kind, name string) (StepInfo, bool) {
	for _, step := range r.Steps {
		if step.Kind == kind && step.Name == name {
			return step, true
		}
	}

	return StepInfo{}, false
}
