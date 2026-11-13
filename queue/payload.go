package queue

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"time"
)

// payload is a job as the queue stores it.
type payload struct {
	Version      int            `json:"version"`
	ID           JobID          `json:"id"`
	Job          string         `json:"job"`
	Data         jsontext.Value `json:"data"`
	DispatchedAt int64          `json:"dispatched_at"`
	DebounceID   string         `json:"debounce_id,omitempty"`
	Chain        chain          `json:"chain,omitzero"`
	Batch        BatchID        `json:"batch,omitempty"`
	// Group and DeduplicationID are for SQS: the job's message group, and
	// the ID a FIFO queue drops repeats of.
	Group           string `json:"group,omitempty"`
	DeduplicationID string `json:"deduplication_id,omitempty"`
	// Trace is the trace context of the span that dispatched the job,
	// which each attempt continues.
	Trace map[string]string `json:"trace,omitempty"`
}

// encoded is a job ready to store: its name and its JSON.
type encoded struct {
	ID         JobID          `json:"id"`
	Job        string         `json:"job"`
	Data       jsontext.Value `json:"data"`
	DebounceID string         `json:"debounce_id,omitempty"`

	// value is the job that was encoded, for the fake.
	value any
}

// A link is one step of a chain: a job or a batch.
type link struct {
	Job   *encoded   `json:"job,omitempty"`
	Batch *batchSpec `json:"batch,omitempty"`
}

// memberID is the ID the link has as a member of a batch.
func (l link) memberID() string {
	if l.Job != nil {
		return string(l.Job.ID)
	}

	return string(l.Batch.ID)
}

// chain is the rest of a chain, which runs after the job that holds it.
type chain struct {
	Jobs       []link    `json:"jobs,omitempty"`
	Connection string    `json:"connection,omitempty"`
	Queue      string    `json:"queue,omitempty"`
	Catch      []encoded `json:"catch,omitempty"`
}

func (c chain) memberIDs() []string {
	ids := make([]string, len(c.Jobs))
	for i, l := range c.Jobs {
		ids[i] = l.memberID()
	}

	return ids
}

func newPayload(job encoded) *payload {
	return &payload{
		Version:      payloadVersion,
		ID:           job.ID,
		Job:          job.Job,
		Data:         job.Data,
		DebounceID:   job.DebounceID,
		DispatchedAt: time.Now().Unix(),
	}
}

func (p *payload) encode() ([]byte, error) {
	data, err := json.Marshal(p)
	if err != nil {
		return nil, fmt.Errorf("queue: the job %s couldn't be encoded: %w", p.Job, err)
	}

	return data, nil
}

func decodePayload(data []byte) (*payload, error) {
	var p payload
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("queue: a queued job couldn't be read: %w", err)
	}
	if p.Version != payloadVersion {
		return nil, fmt.Errorf("queue: the job %s was queued in payload format %d, which this application can't read", p.Job, p.Version)
	}

	return &p, nil
}
