# Events

- [Introduction](#introduction)
- [Defining events](#defining-events)
- [Defining listeners](#defining-listeners)
    - [Registering listeners](#registering-listeners)
    - [Listening for several events](#listening-for-several-events)
    - [Listeners from packages](#listeners-from-packages)
- [Dispatching events](#dispatching-events)
    - [Failures](#failures)
    - [Dispatching outside a request](#dispatching-outside-a-request)
    - [Running listeners after the response](#running-listeners-after-the-response)
- [Database transactions](#database-transactions)
    - [Running listeners in the transaction](#running-listeners-in-the-transaction)
- [Queued listeners](#queued-listeners)
    - [Queue options](#queue-options)
    - [Skipping the queue](#skipping-the-queue)
- [Model events](#model-events)
- [Testing events](#testing-events)
    - [Faking selected events](#faking-selected-events)
    - [Testing a listener](#testing-a-listener)
    - [Testing queued listeners](#testing-queued-listeners)

<a name="introduction"></a>
## Introduction

One action in your application often sets off several others. When a customer places an order, they should get a receipt, the audit log should record the order, and the warehouse should hear about it. If the order code did each of those itself, it would grow with every step you add. Instead, it can dispatch one `OrderPlaced` event, and a listener for each step reacts to it. The order code doesn't know the listeners exist, so adding a step means adding a listener.

An event is a plain Go struct, and a listener is a function that takes one. Your application lists its listeners in `bootstrap.Options`, and handlers dispatch events with `r.Events()`. Your [models](models.md#events) dispatch events of their own when you create, update, or delete them.

<a name="defining-events"></a>
## Defining events

An event is a struct that holds what its listeners need to know. Keep your events in an `events` package:

```go
// events/order_placed.go
package events

type OrderPlaced struct {
	OrderID int64
	Email   string
	Total   int64
}
```

An event needs no methods and no tags. Copy the values listeners need into it rather than a `*web.Request`, so that the listeners also work when a command or a test dispatches the event.

An event with a `BroadcastOn` method also reaches the browser when you dispatch it, before its listeners run. [Broadcasting](broadcasting.md#dispatching-broadcast-events) describes it.

<a name="defining-listeners"></a>
## Defining listeners

A listener is a function that takes a context, the application, and an event, and returns an error. The skeleton keeps its listeners in the `listeners` package. This one emails a receipt, where `receipts.Send` stands for your own mail code:

```go
// listeners/send_receipt.go
package listeners

import (
	"context"

	laravel "github.com/laravel/go-framework"

	"app/events"
	"app/receipts"
)

func SendReceipt(ctx context.Context, app *laravel.App, e events.OrderPlaced) error {
	return receipts.Send(ctx, e.Email, e.OrderID)
}
```

The listener receives the application so that it can reach what the application holds, such as `app.DB()`, `app.Cache()`, and `app.Config()`. A listener that needs a dependency of your own, such as a payment provider's client, can be a method on a struct that holds it, as [handlers with dependencies](handlers.md#handlers-with-dependencies) are.

<a name="registering-listeners"></a>
### Registering listeners

The skeleton lists its listeners in `listeners.All`, which `bootstrap.Options` passes to the application as `Listeners`. `laravel.Listen` makes a listener of your function, and finds the event's type from the function's last argument:

```go
// listeners/listeners.go
package listeners

import laravel "github.com/laravel/go-framework"

var All = []laravel.Listener{
	laravel.Listen(SendReceipt),
	laravel.Listen(RecordAuditEntry),
}
```

An event may have any number of listeners. They run one after another, in the order you list them. Listing a function twice runs it twice.

<a name="listening-for-several-events"></a>
### Listening for several events

When the event type of a listener is an interface, the listener receives every event that implements it. Say each of your auditable events has an `AuditEntry` method. One listener can record all of them:

```go
// listeners/record_audit_entry.go
package listeners

import (
	"context"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/db"
)

type Auditable interface {
	AuditEntry() string
}

func RecordAuditEntry(ctx context.Context, app *laravel.App, e Auditable) error {
	return app.DB().Table("audit_entries").Insert(ctx, db.Values{"entry": e.AuditEntry()})
}
```

A listener of `any` receives every event the application dispatches.

<a name="listeners-from-packages"></a>
### Listeners from packages

A [package](packages.md) registers its listeners from its `Register` method:

```go
func (p *Inspire) Register(app *laravel.Registrar) error {
	app.Listeners(laravel.Listen(p.QuoteOnSignUp))

	return nil
}
```

A package's listeners run before the application's own listeners of the same event.

<a name="dispatching-events"></a>
## Dispatching events

To dispatch an event, pass it to `Dispatch` with the request's context. Say your application has an `Order` model with `ID`, `Email`, and `Total` fields. This handler places an order and tells the rest of your application about it:

```go
// handlers/orders/orders.go
package orders

import (
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/events"
	"app/models"
)

type PlaceOrder struct {
	Email string `json:"email"`
	Total int64  `json:"total"`
}

func Store(r *web.Request) *web.Response {
	var form PlaceOrder
	if err := r.Bind(&form); err != nil {
		return web.Fail(err)
	}

	order := models.Order{Email: form.Email, Total: form.Total}
	if err := model.Create(r.Context(), r.DB(), &order); err != nil {
		return web.Fail(err)
	}

	err := r.Events().Dispatch(r.Context(), events.OrderPlaced{OrderID: order.ID, Email: order.Email, Total: order.Total})
	if err != nil {
		return web.Fail(err)
	}

	return web.Created(order)
}
```

`Dispatch` runs the event's listeners in the handler's goroutine, one after another, and returns once they've all finished. Each listener receives the context you pass, so a listener's queries stop when the visitor leaves, as the handler's do.

<a name="failures"></a>
### Failures

When a listener returns an error, the event's remaining listeners don't run, and `Dispatch` returns that error. A failed [broadcast](broadcasting.md#dispatching-broadcast-events) is the exception: the listeners still run, and `Dispatch` returns the broadcast's error joined with theirs. The handler above passes it to `web.Fail`, which responds with an [error](errors.md). The order is already saved, so to keep a failing listener from failing the request, report its error instead:

```go
placed := events.OrderPlaced{OrderID: order.ID, Email: order.Email, Total: order.Total}

if err := r.Events().Dispatch(r.Context(), placed); err != nil {
	r.Report(err)
}

return web.Created(order)
```

<a name="dispatching-outside-a-request"></a>
### Dispatching outside a request

A [command](console.md) dispatches through `app.Events()`, which runs the same listeners:

```go
func (ImportOrders) Run(ctx context.Context, app *laravel.App, c *console.Console) error {
	count := 0

	// Import the orders, counting them...

	return app.Events().Dispatch(ctx, events.OrdersImported{Count: count})
}
```

Code deeper in your application, which takes a `ctx` and a `*db.DB` rather than a request, dispatches through the database it's given, as `conn.Events()`. The application's databases all carry its listeners, so `r.DB().Events()` is the same as `r.Events()`. Inside a transaction, dispatching through `tx` makes the listeners wait for the commit, as the next section describes.

<a name="running-listeners-after-the-response"></a>
### Running listeners after the response

Every listener runs while something waits for it, unless it's a [queued listener](#queued-listeners). For a listener that's quick but shouldn't hold up the visitor, you may instead dispatch the event once the response has been sent, with `r.OnFinish`. The request's context has ended by then, so keep its values without its cancellation, and report the error, since nobody is waiting for it:

```go
placed := events.OrderPlaced{OrderID: order.ID, Email: order.Email, Total: order.Total}

r.OnFinish(func() {
	if err := r.Events().Dispatch(context.WithoutCancel(r.Context()), placed); err != nil {
		r.Report(err)
	}
})
```

The server waits for these listeners when it [shuts down](lifecycle.md#shutting-down), but nothing stores the event, so a crash loses it, and nothing retries a failed listener. For work that must happen, use a queued listener.

<a name="database-transactions"></a>
## Database transactions

An event about a write should only go out once the write is saved. A listener that emails a receipt for an order that then rolls back sends a receipt for an order that doesn't exist. Inside a [transaction](database.md#transactions), dispatch through `tx.Events()`. Its listeners wait until the outermost transaction commits, and a rollback discards them, so they see the committed rows.

Say your application also has a `Payment` model. This function creates an order and its payment together, and announces the order only once both are saved:

```go
// orders/orders.go
package orders

import (
	"context"

	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/model"

	"app/events"
	"app/models"
)

func Place(ctx context.Context, conn *db.DB, email string, total int64) (models.Order, error) {
	order := models.Order{Email: email, Total: total}
	err := conn.Transaction(ctx, func(tx *db.DB) error {
		if err := model.Create(ctx, tx, &order); err != nil {
			return err
		}
		if err := model.Create(ctx, tx, &models.Payment{OrderID: order.ID, Amount: total}); err != nil {
			return err
		}

		return tx.Events().Dispatch(ctx, events.OrderPlaced{OrderID: order.ID, Email: email, Total: total})
	})

	return order, err
}
```

Inside the transaction, `Dispatch` returns `nil` right away and holds the event until the commit. When a held listener fails, `Transaction` returns its error in a `*db.AfterCommitError`, and the data stays committed. Don't run the transaction again, because the order already exists. A handler that calls `orders.Place` may report the error and answer as if the order succeeded:

```go
order, err := orders.Place(r.Context(), r.DB(), form.Email, form.Total)
if _, ok := errors.AsType[*db.AfterCommitError](err); ok {
	r.Report(err)
} else if err != nil {
	return web.Fail(err)
}

return web.Created(order)
```

`Dispatch` through `r.Events()` inside the transaction runs the listeners at once, before the commit, because `r.Events()` dispatches through the application's database, not the transaction. To wait for the commit with work that isn't an event, use [`tx.AfterCommit`](database.md#after-commit-work).

<a name="running-listeners-in-the-transaction"></a>
### Running listeners in the transaction

Some listeners belong inside the transaction. A listener that reserves stock for the order should succeed or fail with the order. Register such a listener with `laravel.ListenAtDispatch`. It runs when you dispatch the event, instead of after the commit, and receives the transaction:

```go
// listeners/reserve_stock.go
package listeners

import (
	"context"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/model"

	"app/events"
	"app/models"
)

func ReserveStock(ctx context.Context, app *laravel.App, tx *db.DB, e events.OrderPlaced) error {
	return model.Create(ctx, tx, &models.Reservation{OrderID: e.OrderID})
}
```

```go
var All = []laravel.Listener{
	laravel.ListenAtDispatch(ReserveStock),
	laravel.Listen(SendReceipt),
}
```

Run the listener's queries on `tx`, so that its writes commit or roll back with the order. Its error fails `Dispatch`, and returning that error from the transaction rolls the transaction back. The event's other listeners still wait for the commit. Keep these listeners fast, because the transaction holds its row locks while they run. Outside a transaction, `tx` is the database the event was dispatched through, and the listener runs like any other.

<a name="queued-listeners"></a>
## Queued listeners

When a listener does slow work, such as sending an email or calling another service, run it on the [queue](queues.md) instead. A queued listener turns each event into a [job](queues.md#creating-jobs), which the queue stores until a worker runs it, so the visitor doesn't wait, and a failure retries.

A queued listener is two things: a job, with the fields the work needs and a `Handle` method, and a function that builds the job from the event. This one emails a receipt, where `receipts.Send` stands for your own mail code:

```go
// listeners/send_receipt.go
package listeners

import (
	"context"

	laravel "github.com/laravel/go-framework"

	"app/events"
	"app/receipts"
)

type SendReceipt struct {
	OrderID int64
	Email   string
}

func QueueReceipt(e events.OrderPlaced) SendReceipt {
	return SendReceipt{OrderID: e.OrderID, Email: e.Email}
}

func (j SendReceipt) Handle(ctx context.Context, app *laravel.App) error {
	return receipts.Send(ctx, j.Email, j.OrderID)
}
```

Register it with `laravel.ListenQueued`, which takes the function and finds the event's type from its argument:

```go
var All = []laravel.Listener{
	laravel.ListenQueued(listeners.QueueReceipt),
}
```

Dispatching `OrderPlaced` now pushes a `SendReceipt` job, and a [queue worker](queues.md#running-the-worker) runs it. The event's other listeners run in the dispatch as usual. You don't need to add the job to `jobs.All`, because Laravel adds the job of each queued listener to the queue's jobs.

The job is an ordinary job, so it may have everything a job has: [retries and timeouts](queues.md#job-options), a [`Failed` method](queues.md#handling-failures), [middleware](queues.md#job-middleware), and [debouncing](queues.md#debounced-jobs). The queue stores the job's fields as JSON, so copy the values the work needs out of the event, as `QueueReceipt` does. When the event holds a model, store its ID and read the row again in `Handle`, so the job sees the row as it is when it runs.

An event dispatched through [`tx.Events()`](#database-transactions) pushes the job once the transaction commits, and a rollback drops it, so a worker never emails a receipt for an order that doesn't exist. If the queue can't take the job, the push's error is the listener's error, as any listener's is. On the `sync` connection, the job runs in the dispatch, and its error fails the dispatch.

<a name="queue-options"></a>
### Queue options

Give the job a `JobOptions` method to choose its queue, tries, backoff, and timeout, as for any job. To push to another connection, or to delay the job, call `Connection` and `Delay` on the listener when you register it:

```go
func (SendReceipt) JobOptions() queue.Options {
	return queue.Options{Queue: "emails", Tries: 3, Backoff: []time.Duration{time.Minute}}
}
```

```go
laravel.ListenQueued(listeners.QueueReceipt).Connection("reports").Delay(10 * time.Minute)
```

The queue stores the job under its type's name, such as `app/listeners.SendReceipt`. Before you move or rename a queued listener whose jobs may be waiting, give it a [`JobName`](queues.md#job-names) method that returns the old name.

<a name="skipping-the-queue"></a>
### Skipping the queue

Some events don't need the listener's work. Say your application gives a gift card for each order of $50 or more, where `Total` is in cents. Give the job a `ShouldQueue` method, and the listener pushes the job only when it returns `true`:

```go
type RewardGiftCard struct {
	OrderID int64
	Total   int64
}

func QueueGiftCard(e events.OrderPlaced) RewardGiftCard {
	return RewardGiftCard{OrderID: e.OrderID, Total: e.Total}
}

func (j RewardGiftCard) ShouldQueue() bool {
	return j.Total >= 5000
}

func (j RewardGiftCard) Handle(ctx context.Context, app *laravel.App) error {
	return model.Create(ctx, app.DB(), &models.GiftCard{OrderID: j.OrderID, Amount: 500})
}
```

`ShouldQueue` runs before the job is pushed, so a skipped event never reaches the queue. Inside a transaction, it runs once the transaction commits.

<a name="model-events"></a>
## Model events

After each write of one model, Laravel dispatches `model.Created`, `model.Updated`, or `model.Deleted` through the database the write was given, so a write inside a transaction holds its event for the commit. Listen for them to react to a write without changing the code that makes it:

```go
func SendWelcomeEmail(ctx context.Context, app *laravel.App, e model.Created[models.User]) error {
	// Send the welcome email to e.Model.Email...
	return nil
}
```

[Models](models.md#events) describes the events and which writes dispatch them.

<a name="testing-events"></a>
## Testing events

When you test code that dispatches an event, you usually want to check that it dispatched the right event, and test the listeners on their own. `eventtest.Fake` makes the application record its events instead of running their listeners. Call it on the options before you build the client, then make assertions on the recorder it returns. This test places an order through your `/orders` route:

```go
package routes_test

import (
	"testing"

	"github.com/laravel/go-framework/eventtest"
	"github.com/laravel/go-framework/laraveltest"

	"app/bootstrap"
	"app/events"
)

func TestPlacingAnOrderDispatchesAnEvent(t *testing.T) {
	options := bootstrap.Options()
	fake := eventtest.Fake(t, &options)
	client := laraveltest.New(t, options, laraveltest.RefreshDatabase)

	client.PostJSON("/api/orders", map[string]any{"email": "taylor@example.com", "total": 2500}).AssertStatus(201)

	eventtest.AssertDispatched[events.OrderPlaced](fake)
	eventtest.AssertDispatched(fake, func(e events.OrderPlaced) bool {
		return e.Email == "taylor@example.com" && e.Total == 2500
	})
	eventtest.AssertDispatchedTimes[events.OrderPlaced](fake, 1)
}
```

`eventtest.AssertNotDispatched` checks that no event of a type was dispatched, or none that matches, and `fake.AssertNothingDispatched()` checks that none was at all. To inspect the events yourself, `eventtest.Dispatched[events.OrderPlaced](fake)` returns them in the order they were dispatched.

The fake records model events too, so `eventtest.AssertDispatched[model.Created[models.User]](fake)` checks that a user was created. Inside a transaction, the fake records an event once the transaction commits, so an event that rolled back isn't recorded.

<a name="faking-selected-events"></a>
### Faking selected events

To fake only some events, name them with `eventtest.Only`. Other events run their listeners, and the fake doesn't record them:

```go
fake := eventtest.Fake(t, &options, eventtest.Only(events.OrderPlaced{}, events.OrderCancelled{}))
```

To fake every event except some, use `eventtest.Except`, as in `eventtest.Fake(t, &options, eventtest.Except(events.OrderShipped{}))`.

<a name="testing-a-listener"></a>
### Testing a listener

A listener is a function, so a test calls it with an event. `client.App()` returns the application under test, which the listener receives:

```go
func TestReservingStock(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options(), laraveltest.RefreshDatabase)

	err := listeners.ReserveStock(t.Context(), client.App(), client.DB(), events.OrderPlaced{OrderID: 42})
	if err != nil {
		t.Fatal(err)
	}

	client.AssertDatabaseHas("reservations", db.Values{"order_id": 42})
}
```

With [`RefreshDatabase`](testing.md#refreshing-the-database), listeners that wait for a commit still run once your application's own transaction commits, even though the test rolls everything back afterwards.

<a name="testing-queued-listeners"></a>
### Testing queued listeners

A queued listener pushes a job, so check it with the [queue fake](queues.md#faking-the-queue). This test checks that placing an order queues the receipt on the `emails` queue:

```go
func TestPlacingAnOrderQueuesTheReceipt(t *testing.T) {
	options := bootstrap.Options()
	fake := queuetest.Fake(t, &options)
	client := laraveltest.New(t, options, laraveltest.RefreshDatabase)

	client.PostJSON("/api/orders", map[string]any{"email": "taylor@example.com", "total": 2500}).AssertStatus(201)

	queuetest.AssertPushed(fake, func(job queuetest.Job[listeners.SendReceipt]) bool {
		return job.Job.Email == "taylor@example.com" && job.Queue == "emails"
	})
}
```

An event fake records the event without running any listener, so nothing reaches the queue. Use the queue fake on its own when you test queued listeners. To test the job's work, run it with [`queuetest.Attempt`](queues.md#testing-a-job), as for any job.
