# Task scheduling

- [Introduction](#introduction)
- [Defining schedules](#defining-schedules)
    - [Scheduling commands and programs](#scheduling-commands-and-programs)
    - [Scheduling queued jobs](#scheduling-queued-jobs)
- [Running the scheduler](#running-the-scheduler)
    - [Running the scheduler locally](#running-the-scheduler-locally)
    - [Listing tasks](#listing-tasks)
- [Frequencies and constraints](#frequencies-and-constraints)
    - [Additional constraints](#additional-constraints)
    - [Timezones](#timezones)
- [Preventing overlap](#preventing-overlap)
- [Running on one runner](#running-on-one-runner)
- [Running tasks in order](#running-tasks-in-order)
- [Sub-minute tasks](#sub-minute-tasks)
- [Task output](#task-output)
- [Task hooks](#task-hooks)
- [Events](#events)
- [Scheduling from packages](#scheduling-from-packages)
- [Ticks](#ticks)
- [Testing](#testing)

<a name="introduction"></a>
## Introduction

Some work in your application happens on a clock instead of in response to a request, such as sending a weekly digest or deleting stale records every night. In the past, you may have written a cron entry on your server for each of these tasks. Then your schedule lives on the server instead of in source control, and you have to log in to the server to see or change it.

Laravel's scheduler lets you define your schedule in your application's code, next to the commands it runs. The schedule goes through code review and deploys with the rest of your application, and your server needs only one cron entry, which runs the scheduler every minute.

<a name="defining-schedules"></a>
## Defining schedules

The skeleton defines its schedule in the `Schedule` function in `commands/schedule.go`, which `bootstrap/app.go` passes to the application as `Options.Schedule`. The function receives the schedule, and a context that carries the application, so it may read your configuration with `config.From(ctx)`. Each task's function receives a `ctx` of its own when it runs, and reaches the database, the queue, and the rest of the application through it. This schedule clears a table every day at midnight:

```go
package commands

import (
	"context"

	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/schedule"
)

func Schedule(ctx context.Context, s *schedule.Schedule) {
	s.Call("prune-recent-users", func(ctx context.Context) error {
		_, err := db.Table("recent_users").Delete(ctx)

		return err
	}).Daily()
}
```

`Call` takes the task's name, which `schedule:list`, the log, and the scheduler's locks use, and a function. When the function returns an error or panics, the task fails.

<a name="scheduling-commands-and-programs"></a>
### Scheduling commands and programs

Besides functions, you may schedule your own [console commands](console.md#writing-commands) and other programs. `Command` runs one of your commands in a new process of your application. Write the command line as you'd type it after `go run .`. The scheduler splits it into words the way a shell does, but it doesn't run a shell, so `$HOME` and `*` stay as written:

```go
s.Command("emails:send Taylor --force").DailyAt("08:00")
```

When your code computes an argument, such as a value from configuration, pass it after the command line instead. Those arguments follow the command line's own exactly as given, so spaces, quotes, and `$` need no escaping. `Exec` runs another program and takes its arguments the same way:

```go
s.Command("backup:run --disk", config.From(ctx).Filesystems.Default).Daily()
s.Exec("node", "scripts/report.js").Hourly()
```

To run a shell command line, with pipes or redirects, use `Shell`:

```go
s.Shell("node scripts/report.js | gzip > storage/report.gz").Daily()
```

Pass `Shell` only command lines you wrote, never user input. Every process runs in your application's base directory, so relative paths start there.

<a name="scheduling-queued-jobs"></a>
### Scheduling queued jobs

A function runs inside the `schedule:run` process, so a deploy or a crash can stop it partway through. For work that takes more than a few seconds, schedule a [queued job](queues.md) with `Job`. The scheduler pushes the job onto your queue when it's due, and a worker runs it:

```go
s.Job(jobs.SendWeeklyDigest{}).WeeklyOn(time.Monday, "08:00")
```

The job's type must be in `jobs.All`, as for any job you dispatch.

<a name="running-the-scheduler"></a>
## Running the scheduler

The `schedule:run` command starts every task that's due in the current minute. On your server, add one cron entry that runs it every minute, using your built binary:

```cron
* * * * * cd /path/to/your-app && ./app schedule:run >> /dev/null 2>&1
```

Due tasks run at the same time, and `schedule:run` waits for all of them to finish before it exits. When a task fails, the scheduler logs the error and still runs the other tasks, then exits with status 1. The scheduler doesn't catch up on minutes it missed, such as while the server was down.

<a name="running-the-scheduler-locally"></a>
### Running the scheduler locally

You usually won't add a cron entry on your local machine. Run `schedule:work` instead. It runs the due tasks at the start of every minute and shows their output until you stop it:

```shell
go run . schedule:work
```

The skeleton's `npm run dev` already runs `schedule:work` alongside your server and queue worker, and restarts it when your code changes.

<a name="listing-tasks"></a>
### Listing tasks

To see every task with its schedule and next run time, run `schedule:list`. Add `-v` to include each task's full command line, or `--json` for output that other tools can read:

```shell
go run . schedule:list
```

<a name="frequencies-and-constraints"></a>
## Frequencies and constraints

A task runs every minute unless you give it another frequency. You may choose any of these:

| Method | Schedule |
| --- | --- |
| `Cron("*/5 8-17 * * MON-FRI")` | A custom five-field cron expression |
| `EverySecond()`, `EveryFiveSeconds()`, `EveryThirtySeconds()`, and others | Several times within each minute, as [sub-minute tasks](#sub-minute-tasks) describes |
| `EveryMinute()` | Every minute |
| `EveryTwoMinutes()`, `EveryFiveMinutes()`, `EveryFifteenMinutes()`, and others | Every few minutes |
| `Hourly()`, `HourlyAt(17)` | Every hour, at minute zero or the given minute |
| `EveryTwoHours()`, `EverySixHours()`, and others | Every few hours, counting from midnight |
| `Daily()`, `DailyAt("13:00")` | Every day, at midnight or the given time |
| `TwiceDaily(1, 13)`, `TwiceDailyAt(1, 13, 15)` | Every day at the two given hours, at minute zero or the given minute |
| `Weekly()`, `WeeklyOn(time.Monday, "08:00")` | Sunday at midnight, or the given weekday and time |
| `Monthly()`, `MonthlyOn(4, "15:00")` | The first day at midnight, or the given day and time |
| `DaysOfMonth(1, 10, 20)` | The given days of the month, at midnight |
| `TwiceMonthly(1, 16, "13:00")` | Two days of the month, at the given time |
| `LastDayOfMonth("15:00")` | The month's last day, at the given time |
| `Quarterly()`, `QuarterlyOn(4, "14:00")` | The first day of January, April, July, and October at midnight, or the given day and time of those months |
| `Yearly()`, `YearlyOn(time.June, 1, "17:00")` | January 1st at midnight, or the given month, day, and time |

You may narrow a frequency to certain days of the week with `Weekdays`, `Weekends`, or `Mondays` through `Sundays`. `Days(time.Sunday, time.Wednesday)` picks the days you name, and `At("13:00")` sets the time of day. This task runs every Monday at 13:00:

```go
s.Command("reports:generate").Weekly().Mondays().At("13:00")
```

<a name="additional-constraints"></a>
### Additional constraints

`Between` runs a task only within a window of time, and `UnlessBetween` skips it within one. Both include the end times, and the window may cross midnight, such as `23:00` to `04:00`:

```go
s.Command("emails:send").Hourly().Between("08:00", "17:00")
```

`Environments` runs a task only in the given [environments](configuration.md), as `APP_ENV` sets them:

```go
s.Command("emails:send").Daily().Environments("staging", "production")
```

`When` runs a task only when a function returns `true`, and `Skip` skips the task when one does. When you add several `When` functions, the task runs only if they all return `true`. An error fails the task:

```go
s.Command("emails:send").Daily().Skip(func(ctx context.Context) (bool, error) {
	_, month, day := date.Now(ctx).Date()

	return month == time.December && day == 25, nil
})
```

<a name="timezones"></a>
### Timezones

The scheduler reads every time in UTC unless you give a task a time zone. Say a report should go out at 8:00 in Chicago all year, which is 13:00 UTC in summer and 14:00 UTC in winter. `Timezone` reads the task's times in Chicago, so the task follows daylight saving time:

```go
s.Command("reports:send").Timezone("America/Chicago").DailyAt("08:00")
```

On the days the clocks change, a time in the hour the clocks skip doesn't run, and a time in the hour they repeat runs twice. Keep tasks that must run once a day out of the small hours, or schedule them in UTC.

<a name="preventing-overlap"></a>
## Preventing overlap

By default, a task starts even if its previous run is still going. To skip a run while an earlier one is still in progress, use `WithoutOverlapping`:

```go
s.Command("emails:send").EveryMinute().WithoutOverlapping()
```

`WithoutOverlapping` holds a lock in your [cache](cache.md) while the task runs. Each `schedule:run` is its own process, so the lock needs a store that every process shares, such as the [`database` store](cache.md#the-database-store) with its lock table. The `memory` store keeps the lock inside one process, where the next minute's `schedule:run` can't see it, and `schedule:list` warns you when you use it with a lock.

The lock expires after 24 hours, in case a crash leaves it behind. To choose a shorter time, use `WithoutOverlappingFor`, and pick a length longer than the task's longest run:

```go
s.Call("prune-recent-users", pruneRecentUsers).EveryMinute().WithoutOverlappingFor(10 * time.Minute)
```

If a crash leaves a task's lock behind, the `schedule:clear-cache` command releases the overlap locks of every task. Run it only to recover from a crash, because it also releases the locks of tasks that are still running:

```shell
go run . schedule:clear-cache
```

<a name="running-on-one-runner"></a>
## Running on one runner

When `schedule:run` runs on several servers, every server runs every task. Say you generate a report every Friday night, and three servers run the scheduler. You get three reports. `OnOneRunner` makes sure that only one server runs the task each minute:

```go
s.Command("reports:generate").Fridays().At("17:00").OnOneRunner()
```

The first server to reach the task takes a lock in your cache for that minute, and the others skip the task. Every server must share the same cache store, so set it up as [preventing overlap](#preventing-overlap) describes. Servers recognize a task by its name, schedule, and the command it runs, so when you schedule one function or job type several times with different values, give each task its own name. A job's task takes one from `Name`, such as `s.Job(jobs.SendDigest{Plan: "pro"}).Name("pro-digest")`.

`OnOneRunner` doesn't stop a long task from overlapping the next minute's run, so combine it with `WithoutOverlapping` when a run may last longer than a minute.

<a name="running-tasks-in-order"></a>
## Running tasks in order

Due tasks start in the order you defined them, but they run at the same time, so they may finish in any order. When the tasks after one should wait for it to finish, mark it `Sequential`:

```go
s.Command("reports:generate").Hourly()
s.Command("accounts:reconcile").Hourly().Sequential()
s.Command("statements:send").Hourly()
```

Here, `statements:send` waits for reconciliation to finish, but reconciliation doesn't wait for the report that started before it. If several steps must always run together, put them in one function or command.

<a name="sub-minute-tasks"></a>
## Sub-minute tasks

Cron starts a command at most once a minute, but a scheduled task may run as often as every second:

```go
s.Command("orders:sync").EveryTenSeconds()
```

When a sub-minute task is due, `schedule:run` keeps running for the rest of the minute and repeats the task within it. The other frequency methods still pick the minutes, so `EveryTenSeconds().Weekdays()` repeats only on weekdays. If a repeat comes due while the previous run is still going, the scheduler skips it. Keep sub-minute tasks short by [scheduling a queued job](#scheduling-queued-jobs) for longer work, and use [`OnOneRunner`](#running-on-one-runner) when several servers run the scheduler.

Because `schedule:run` keeps running, a process that started before a deploy runs your old code until its minute ends. To stop it sooner, send it `SIGTERM` from your deploy script. It then stops starting repeats and waits for the runs in progress.

For work that repeats inside each server process, such as flushing counts buffered in memory, use a [tick](#ticks) instead. Ticks run inside `serve` and need no cron entry.

<a name="task-output"></a>
## Task output

The scheduler discards what a command, program, or shell command prints. To keep it, use `SendOutputTo`, which replaces a file's contents with the output, or `AppendOutputTo`, which adds the output to the end of a file. A relative path starts at your application's base directory, and the file's directory must exist:

```go
s.Command("emails:send").Daily().SendOutputTo("storage/logs/emails.log")
```

A function or a job has no output to capture, so [log](logging.md) from it instead.

<a name="task-hooks"></a>
## Task hooks

You may run code before a task with `Before`, and after it with `After`, `OnSuccess`, and `OnFailure`. A task fails when it returns an error, panics, or exits with a status other than 0. If a `Before` hook fails, the task doesn't run. The other hooks receive a `schedule.Result`, which holds the task's `Err`, `ExitCode`, `Duration`, and `Output` file:

```go
s.Command("emails:send").Daily().
	OnSuccess(func(ctx context.Context, result schedule.Result) error {
		slog.InfoContext(ctx, "Sent the emails.", "duration", result.Duration)

		return nil
	}).
	OnFailure(func(ctx context.Context, result schedule.Result) error {
		return notification.Send(ctx, notifications.TaskFailed{Task: result.Task.Name}, admin)
	})
```

Here `notifications.TaskFailed` and `admin` stand for a notification and a notifiable of your own. Hooks run in the order you add them, and one hook's error doesn't stop the next.

<a name="events"></a>
## Events

The scheduler dispatches these [events](events.md) from the `schedule` package as tasks run. Listen for `schedule.TaskFailed` to handle every task's failures in one place:

| Event | Dispatched when |
| --- | --- |
| `TaskStarting` | A task starts. |
| `TaskFinished` | A task and its hooks finish, whether or not the task succeeded. |
| `TaskSkipped` | A due task doesn't run because of a `When` or `Skip` function, another runner, or an overlap lock. |
| `TaskFailed` | A task, check, lock, or hook fails. |

```go
func ReportFailedTask(ctx context.Context, e schedule.TaskFailed) error {
	slog.ErrorContext(ctx, "A scheduled task failed.", "task", e.Result.Task.Name, "error", e.Result.Err)

	return nil
}
```

List it in `listeners.All` with `laravel.Listen(ReportFailedTask)`, as the [events guide](events.md) describes.

<a name="scheduling-from-packages"></a>
## Scheduling from packages

A package may ship tasks of its own, such as a report it generates every morning. It schedules them from its `Register` method, before the application's own schedule:

```go
func (Package) Register(app *laravel.Registrar) error {
	app.Commands(&GenerateReport{})
	app.Schedule(func(ctx context.Context, s *schedule.Schedule) {
		s.Command("reports:generate").DailyAt("06:00")
	})

	return nil
}
```

<a name="ticks"></a>
## Ticks

Some state lives in each server's memory, such as view counts you buffer so that you don't write to the database on every request. A tick runs a function at an interval inside each server process, which lets you flush that state on a timetable. List ticks in `Options.Ticks` in `bootstrap/app.go`:

```go
Ticks: []laravel.Tick{
	{Name: "flush-view-counts", Every: 10 * time.Second, Run: counts.Flush, RunOnShutdown: true},
},
```

`counts.Flush` stands for a function of your own, `func(ctx context.Context) error`. Laravel logs a tick's errors and panics, and the next tick runs as usual. A package adds ticks with `app.Ticks` in its `Register` method.

The interval counts from when the previous tick finishes, so ticks never overlap. These fields adjust a tick:

| Field | Effect |
| --- | --- |
| `Name` | Names the tick in its log lines. Every tick needs a name of its own |
| `Immediately` | Runs the first tick as soon as the server starts, rather than one interval later |
| `Jitter` | Waits up to this much longer or shorter than the interval, at random, so servers started together don't tick at once |
| `RunOnShutdown` | Runs the tick once more when the server stops, after the requests and [background work](context.md#background-work) in progress finish, so what they buffered isn't lost |

Only `serve` runs ticks. Other commands, the scheduler, and tests don't. To run one in a test, call the client's `Tick` with its name. It returns the tick's error, and with [`RefreshDatabase`](testing.md#refreshing-the-database) the tick's queries run in the client's transaction:

```go
func TestFlushingSavesViewCounts(t *testing.T) {
	client := tests.New(t, laraveltest.RefreshDatabase)

	if err := client.Tick("flush-view-counts"); err != nil {
		t.Fatal(err)
	}

	// Assert on what the tick saved...
}
```

> [!NOTE]
> Every server process runs every tick. For work that should run once across all your servers, or at a time of day, schedule a task instead.

<a name="testing"></a>
## Testing

To test your schedule, [travel](testing.md#time-travel) to the minute a task should run, then run `schedule:run` with the [test client](console.md#testing-commands). The scheduler runs the tasks due at your application's time:

```go
package feature_test

import (
	"testing"
	"time"

	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/laraveltest"

	"app/tests"
)

func TestRecentUsersArePrunedAtMidnight(t *testing.T) {
	client := tests.New(t, laraveltest.RefreshDatabase)

	if err := db.Table("recent_users").Insert(client.Context(), db.Values{"name": "Taylor"}); err != nil {
		t.Fatal(err)
	}

	client.TravelTo(time.Date(2026, 11, 19, 0, 0, 0, 0, time.UTC))
	client.Command("schedule:run").AssertSuccessful()

	client.AssertDatabaseCount("recent_users", 0)
}
```

Functions, jobs, and programs run as usual. Scheduled commands run in the test's own process instead of a new one, with the test's database.

Sub-minute repeats wait in real time for the rest of the minute, so a test of an `EveryTenSeconds` task would wait up to a minute. Run that test in a `testing/synctest` bubble instead, whose clock starts at midnight UTC on January 1st, 2000, and where `time.Sleep` moves time forward at once. Leave out `Travel` there, and sleep to the minute you want, as in `time.Sleep(time.Until(time.Date(2000, 1, 2, 0, 0, 0, 0, time.UTC)))`, so repeats return at once too.
