package httpclient

import (
	"bufio"
	"encoding/json/v2"
	"io"
	"iter"
	"strings"
)

// An Event is one server-sent event.
type Event struct {
	// Name is the event's name, from its event field, or "".
	Name string
	// Data is the event's data, from its data fields, joined by line
	// breaks.
	Data string
	// ID is the last event ID the server sent, from an id field, or "".
	ID string
}

// JSON decodes the event's data as JSON into dst.
func (e Event) JSON(dst any) error {
	return json.Unmarshal([]byte(e.Data), dst)
}

// Events returns the server-sent events in body, each once it's complete,
// such as from a streamed response:
//
//	res, err := httpclient.Token(key).JSON(payload).EnsureSuccessful().Stream(ctx, http.MethodPost, "https://api.openai.com/v1/chat/completions")
//	if err != nil {
//		return web.Fail(err)
//	}
//	defer res.Body.Close()
//
//	for event, err := range httpclient.Events(res.Body) {
//		if err != nil {
//			return web.Fail(err)
//		}
//		if event.Data == "[DONE]" {
//			break
//		}
//		// ...
//	}
//
// It skips comments, and an event the body ends before finishing. It
// yields an error once, when the body fails.
func Events(body io.Reader) iter.Seq2[Event, error] {
	return func(yield func(Event, error) bool) {
		lines := bufio.NewScanner(body)
		lines.Buffer(nil, 1<<20)
		lines.Split(scanLines)

		var event Event
		var data strings.Builder
		for lines.Scan() {
			line := lines.Text()
			if line == "" {
				if data.Len() > 0 {
					event.Data = strings.TrimSuffix(data.String(), "\n")
					if !yield(event, nil) {
						return
					}
				}
				event, data = Event{ID: event.ID}, strings.Builder{}
				continue
			}

			field, value, found := strings.Cut(line, ":")
			if found && field == "" {
				continue
			}
			value = strings.TrimPrefix(value, " ")
			switch field {
			case "event":
				event.Name = value
			case "data":
				data.WriteString(value + "\n")
			case "id":
				if !strings.ContainsRune(value, 0) {
					event.ID = value
				}
			}
		}
		if err := lines.Err(); err != nil {
			yield(Event{}, err)
		}
	}
}

// scanLines splits lines that end with \r\n, \n, or \r, as event streams
// may.
func scanLines(data []byte, atEOF bool) (int, []byte, error) {
	for i, b := range data {
		switch b {
		case '\n':
			return i + 1, data[:i], nil
		case '\r':
			// A \r at the end of what's arrived may be the start of \r\n...
			if i+1 == len(data) && !atEOF {
				return 0, nil, nil
			}
			if i+1 < len(data) && data[i+1] == '\n' {
				return i + 2, data[:i], nil
			}
			return i + 1, data[:i], nil
		}
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}

	return 0, nil, nil
}
