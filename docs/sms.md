# SMS

- [Introduction](#introduction)
- [Configuration](#configuration)
    - [Telnyx](#telnyx)
    - [Adding senders](#adding-senders)
- [Sending messages](#sending-messages)
    - [Phone numbers](#phone-numbers)
    - [Queueing messages](#queueing-messages)
- [Testing](#testing)

<a name="introduction"></a>
## Introduction

Text messages reach users who aren't looking at their email, which makes them a good fit for sign-in codes and urgent alerts. Package `sms` sends text messages through [Telnyx](https://telnyx.com) in production, and writes them to your log in development.

When you want to reach users on more than one channel, such as an email and a text message about the same paid invoice, send a [notification](notifications.md#sms-messages) instead. Notifications send their text messages with the configuration on this page.

<a name="configuration"></a>
## Configuration

Laravel reads its SMS configuration from these environment variables into `cfg.SMS`:

| Variable | Sets | Default |
| --- | --- | --- |
| `SMS_SENDER` | The default sender | `log` |
| `SMS_FROM` | The number, short code, or sender ID that messages come from | None |
| `SMS_QUEUE_CONNECTION`, `SMS_QUEUE` | Where [queued messages](#queueing-messages) and [notifications' texts](notifications.md#queueing-notifications) go | The queue's default connection, and that connection's default queue |

The default `log` sender sends nothing, so a new application can't text anyone until you choose Telnyx. It logs each message's recipient at the `info` level and its text at `debug`. To read the text in development, such as a sign-in code you need to type in, set `LOG_LEVEL=debug`.

The application doesn't start when `SMS_SENDER` names a sender that doesn't exist, or `SMS_QUEUE_CONNECTION` names a queue connection that doesn't.

<a name="telnyx"></a>
### Telnyx

Create an API key in the Telnyx portal, then select the `telnyx` sender:

```ini
SMS_SENDER=telnyx
SMS_FROM=+15555550100
TELNYX_KEY=KEY0123
```

Telnyx needs to know which number a message comes from, so set `SMS_FROM`, `TELNYX_MESSAGING_PROFILE_ID`, or both. With only a messaging profile, Telnyx picks a number from the profile's number pool. Laravel also reads the key from `TELNYX_API_KEY` when `TELNYX_KEY` isn't set.

`Send` returns once Telnyx accepts a message, but a carrier may still refuse to deliver it. US carriers, for example, block messages from numbers that aren't registered for 10DLC. You'll find those failures in the message's status in the Telnyx portal, not in an error from `Send`.

<a name="adding-senders"></a>
### Adding senders

Your application may need a second Telnyx account or messaging profile, say to keep on-call alerts apart from customer messages. You may add a named sender for it in `bootstrap/app.go`:

```go
Configure: func(cfg *config.Config, env *config.Env) {
	cfg.SMS.Senders = map[string]config.Telnyx{
		"alerts": {
			Key:                env.String("TELNYX_ALERTS_KEY", ""),
			MessagingProfileID: "40017f8e-49bd-4f6a-a7a2-9c1b5d7a2f61",
			From:               "+15555550150",
		},
	}
},
```

A sender's `From` replaces `SMS_FROM` for its messages. Without one, the sender sends from `SMS_FROM`. A message that [sets its own number](#sending-messages) wins over both.

To send through the `alerts` sender, name it with `sms.Use`. It works with `Send` and `Queue`:

```go
err := sms.Use("alerts").To("+15555550123").Send(ctx, "The deploy finished.")
```

A [notification's](notifications.md#sms-messages) text names it in its `Sender`, as in `sms.Text{Body: body, Sender: "alerts"}`. Sending through a sender that doesn't exist panics, since a misspelled name is a mistake in the program.

<a name="sending-messages"></a>
## Sending messages

To send a text message, pass the recipient's number to `sms.To`, then pass the request and the text to `Send`. Say your application has an `Order` [model](models.md), and your users table has a `phone` column that may be empty. This handler texts the customer when their order ships:

```go
func Ship(r *web.Request) *web.Response {
	order, err := model.FromRoute[models.Order](r, "order")
	if err != nil {
		return web.Fail(err)
	}
	customer, err := model.Find[models.User](r, order.UserID)
	if err != nil {
		return web.Fail(err)
	}

	// Ship the order...

	if customer.Phone != "" {
		if err := sms.To(customer.Phone).Send(r, fmt.Sprintf("Order #%d has shipped.", order.ID)); err != nil {
			return web.Fail(err)
		}
	}

	return web.Back()
}
```

`Send` waits for the provider to accept the message. A [command](console.md), a job, or a listener passes the `ctx` it received in place of `r`. To send from a number other than `SMS_FROM`, call `From` first:

```go
err := sms.To("+15555550123").From("+15555550199").Send(r, "Your order shipped.")
```

Laravel checks the message before it sends anything, so an invalid number or an empty text fails at the `Send` call, before the request reaches Telnyx. It doesn't shorten or split the text. Telnyx splits a long message into parts and charges for each part. A message of up to 160 characters fits in one part, or up to 70 when it contains emoji or other characters outside the GSM alphabet, so keep sign-in codes and alerts short.

<a name="phone-numbers"></a>
### Phone numbers

A recipient is a phone number in E.164 form, with its leading `+` and country code, such as `+15555550123`. Laravel removes spaces, dashes, dots, and parentheses, so `+1 (555) 555-0123` works too.

A number without a country code, such as `555-0123`, fails the send, because the same national number exists in many countries. Store numbers in E.164 form when users enter them, rather than fixing them up when you send. `sms.Normalize` returns a number in that form, or an error, so you may check a number when a user saves it:

```go
phone, err := sms.Normalize(r.String("phone"))
if err != nil {
	return web.Fail(err)
}
```

<a name="queueing-messages"></a>
### Queueing messages

Waiting on Telnyx slows down the response, and a send that fails because Telnyx is briefly down fails the request too. `Queue` sends the message from a [queue worker](queues.md#running-the-worker) instead, which retries it when the provider fails. Before you call it, you may delay the message and choose where its job goes:

```go
err := sms.To("+15555550123").
	Delay(5*time.Minute).
	OnQueue("sms").
	Queue(r, "Your order shipped.")
```

The job holds the message encrypted with your application key, so you may queue sign-in codes. Like every job, it waits for the current [database transaction](queues.md#jobs-and-database-transactions) to commit, and a rollback discards it. The job tries three times, ten seconds and then a minute apart. A retry doesn't text the customer twice, because every attempt sends Telnyx the same idempotency key. When Telnyx refuses the message for good, such as for a number it can't text, the job fails without another try.

<a name="testing"></a>
## Testing

You don't want your test suite texting real phones. An `smstest.Fake` records messages instead of sending them, and checks each one as a real send would, so an invalid number still fails the test. Build the client, then pass it to `smstest.New`, which installs the fake in the client's application:

```go
func TestCustomersHearWhenTheirOrderShips(t *testing.T) {
	client := tests.New(t)
	texts := smstest.New(client)

	// Create the customer and their order...

	client.Post("/orders/1/ship", nil).AssertRedirect("/orders")

	texts.AssertSent(func(message sms.Message) bool {
		return message.To == "+15555550123" && strings.Contains(message.Text, "has shipped")
	})
}
```

The fake counts `Send` as sent and `Queue` as queued, and has assertions for each. A [queued notification](notifications.md#queueing-notifications)'s text counts as sent, because tests run its job on the `sync` queue. To check that a notification was queued, use the [notification fake](notifications.md#testing):

| Method | Checks or returns |
| --- | --- |
| `AssertSent(match)`, `AssertQueued(match)` | A sent, or queued, message matches `match` |
| `AssertSentTimes(count)`, `AssertQueuedTimes(count)` | Exactly `count` messages were sent, or queued |
| `AssertNothingSent()` | No message was sent or queued |
| `Sent()`, `Queued()` | Each sent, or queued, message, in order |

An `sms.Message` has `To`, `From`, and `Text`. A queued message, an `sms.QueuedMessage`, also has `Sender`, `Connection`, `Queue`, and `Delay`, so you may check where its job would go. A message queued inside a transaction is recorded once the transaction commits:

```go
texts.AssertQueued(func(message sms.QueuedMessage) bool {
	return message.Queue == "sms" && message.Delay == 5*time.Minute
})
```
