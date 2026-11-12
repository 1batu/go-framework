package sqsqueue

import "context"

// CreateQueue creates the queue named name, for tests against an emulator.
func (d *Driver) CreateQueue(ctx context.Context, name string) error {
	return d.call(ctx, "CreateQueue", map[string]any{"QueueName": name}, nil)
}
