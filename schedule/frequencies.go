package schedule

import (
	"strconv"
	"strings"
	"time"
)

const (
	minuteField = iota
	hourField
	dayField
	monthField
	weekdayField
)

func (t *Task) set(field int, value string) *Task {
	t.fields[field] = value

	return t
}

func list(values []int) string {
	text := make([]string, len(values))
	for i, v := range values {
		text[i] = strconv.Itoa(v)
	}

	return strings.Join(text, ",")
}

// Cron replaces the task's schedule with a five-field cron expression, such
// as "*/5 8-17 * * MON-FRI". Fields take lists, ranges, steps, and month and
// weekday names, and the day of the month takes L for the month's last day.
// When both day fields are restricted, a day that matches either runs the
// task.
func (t *Task) Cron(expression string) *Task {
	fields := strings.Fields(expression)
	if len(fields) != 5 {
		return t.fail("the cron expression %q needs five fields, such as */5 8-17 * * MON-FRI", expression)
	}
	copy(t.fields[:], fields)

	return t
}

// EveryMinute runs the task every minute, which is the default.
func (t *Task) EveryMinute() *Task { return t.set(minuteField, "*") }

// EverySecond runs the task every second, within each minute the task's
// other frequencies pick.
func (t *Task) EverySecond() *Task { return t.repeatEvery(time.Second) }

// EveryTwoSeconds runs the task every two seconds.
func (t *Task) EveryTwoSeconds() *Task { return t.repeatEvery(2 * time.Second) }

// EveryFiveSeconds runs the task every five seconds.
func (t *Task) EveryFiveSeconds() *Task { return t.repeatEvery(5 * time.Second) }

// EveryTenSeconds runs the task every ten seconds.
func (t *Task) EveryTenSeconds() *Task { return t.repeatEvery(10 * time.Second) }

// EveryFifteenSeconds runs the task every fifteen seconds.
func (t *Task) EveryFifteenSeconds() *Task { return t.repeatEvery(15 * time.Second) }

// EveryTwentySeconds runs the task every twenty seconds.
func (t *Task) EveryTwentySeconds() *Task { return t.repeatEvery(20 * time.Second) }

// EveryThirtySeconds runs the task every thirty seconds.
func (t *Task) EveryThirtySeconds() *Task { return t.repeatEvery(30 * time.Second) }

func (t *Task) repeatEvery(d time.Duration) *Task {
	t.repeat = d

	return t.EveryMinute()
}

// EveryTwoMinutes runs the task every two minutes, from minute zero.
func (t *Task) EveryTwoMinutes() *Task { return t.set(minuteField, "*/2") }

// EveryThreeMinutes runs the task every three minutes, from minute zero.
func (t *Task) EveryThreeMinutes() *Task { return t.set(minuteField, "*/3") }

// EveryFourMinutes runs the task every four minutes, from minute zero.
func (t *Task) EveryFourMinutes() *Task { return t.set(minuteField, "*/4") }

// EveryFiveMinutes runs the task every five minutes, from minute zero.
func (t *Task) EveryFiveMinutes() *Task { return t.set(minuteField, "*/5") }

// EveryTenMinutes runs the task every ten minutes, from minute zero.
func (t *Task) EveryTenMinutes() *Task { return t.set(minuteField, "*/10") }

// EveryFifteenMinutes runs the task every fifteen minutes, from minute
// zero.
func (t *Task) EveryFifteenMinutes() *Task { return t.set(minuteField, "*/15") }

// EveryThirtyMinutes runs the task every thirty minutes, from minute zero.
func (t *Task) EveryThirtyMinutes() *Task { return t.set(minuteField, "*/30") }

// Hourly runs the task at the start of every hour.
func (t *Task) Hourly() *Task { return t.HourlyAt(0) }

// HourlyAt runs the task every hour at the minute, from 0 to 59.
func (t *Task) HourlyAt(minute int) *Task {
	return t.set(minuteField, strconv.Itoa(minute)).set(hourField, "*")
}

// EveryTwoHours runs the task every two hours, from midnight.
func (t *Task) EveryTwoHours() *Task { return t.everyHours(2) }

// EveryThreeHours runs the task every three hours, from midnight.
func (t *Task) EveryThreeHours() *Task { return t.everyHours(3) }

// EveryFourHours runs the task every four hours, from midnight.
func (t *Task) EveryFourHours() *Task { return t.everyHours(4) }

// EverySixHours runs the task every six hours, from midnight.
func (t *Task) EverySixHours() *Task { return t.everyHours(6) }

func (t *Task) everyHours(hours int) *Task {
	return t.set(minuteField, "0").set(hourField, "*/"+strconv.Itoa(hours))
}

// Daily runs the task every day at midnight.
func (t *Task) Daily() *Task { return t.At("00:00") }

// DailyAt runs the task every day at a time such as "13:00".
func (t *Task) DailyAt(at string) *Task { return t.At(at) }

// At sets the time of day the task runs at, such as "13:00", and keeps its
// days.
func (t *Task) At(at string) *Task {
	minutes, err := parseTime(at)
	if err != nil {
		return t.fail("%v", err)
	}

	return t.set(minuteField, strconv.Itoa(minutes%60)).set(hourField, strconv.Itoa(minutes/60))
}

// TwiceDaily runs the task every day at the two hours, at minute zero.
func (t *Task) TwiceDaily(first, second int) *Task { return t.TwiceDailyAt(first, second, 0) }

// TwiceDailyAt runs the task every day at the two hours, at the minute.
func (t *Task) TwiceDailyAt(first, second, minute int) *Task {
	return t.set(minuteField, strconv.Itoa(minute)).set(hourField, list([]int{first, second}))
}

// Weekly runs the task every Sunday at midnight.
func (t *Task) Weekly() *Task { return t.Daily().Sundays() }

// WeeklyOn runs the task every week on the day, at a time such as "08:00".
func (t *Task) WeeklyOn(day time.Weekday, at string) *Task { return t.Days(day).At(at) }

// Days runs the task only on these days of the week.
func (t *Task) Days(days ...time.Weekday) *Task {
	values := make([]int, len(days))
	for i, day := range days {
		values[i] = int(day)
	}

	return t.set(weekdayField, list(values))
}

// Weekdays runs the task only from Monday to Friday.
func (t *Task) Weekdays() *Task { return t.set(weekdayField, "1-5") }

// Weekends runs the task only on Saturday and Sunday.
func (t *Task) Weekends() *Task { return t.set(weekdayField, "0,6") }

// Mondays runs the task only on Mondays.
func (t *Task) Mondays() *Task { return t.Days(time.Monday) }

// Tuesdays runs the task only on Tuesdays.
func (t *Task) Tuesdays() *Task { return t.Days(time.Tuesday) }

// Wednesdays runs the task only on Wednesdays.
func (t *Task) Wednesdays() *Task { return t.Days(time.Wednesday) }

// Thursdays runs the task only on Thursdays.
func (t *Task) Thursdays() *Task { return t.Days(time.Thursday) }

// Fridays runs the task only on Fridays.
func (t *Task) Fridays() *Task { return t.Days(time.Friday) }

// Saturdays runs the task only on Saturdays.
func (t *Task) Saturdays() *Task { return t.Days(time.Saturday) }

// Sundays runs the task only on Sundays.
func (t *Task) Sundays() *Task { return t.Days(time.Sunday) }

// Monthly runs the task on the first day of every month at midnight.
func (t *Task) Monthly() *Task { return t.MonthlyOn(1, "00:00") }

// MonthlyOn runs the task every month on the day, from 1 to 31, at a time
// such as "15:00".
func (t *Task) MonthlyOn(day int, at string) *Task {
	return t.set(dayField, strconv.Itoa(day)).At(at)
}

// DaysOfMonth runs the task at midnight on these days of every month, from
// 1 to 31. Add [Task.At] for another time.
func (t *Task) DaysOfMonth(days ...int) *Task {
	return t.Daily().set(dayField, list(days))
}

// TwiceMonthly runs the task on two days of every month, at a time such as
// "13:00".
func (t *Task) TwiceMonthly(first, second int, at string) *Task {
	return t.DaysOfMonth(first, second).At(at)
}

// LastDayOfMonth runs the task on the last day of every month, at a time
// such as "15:00".
func (t *Task) LastDayOfMonth(at string) *Task {
	return t.set(dayField, "L").At(at)
}

// Quarterly runs the task at midnight on the first day of January, April,
// July, and October.
func (t *Task) Quarterly() *Task { return t.QuarterlyOn(1, "00:00") }

// QuarterlyOn runs the task on the day of January, April, July, and
// October, at a time such as "14:00".
func (t *Task) QuarterlyOn(day int, at string) *Task {
	return t.MonthlyOn(day, at).set(monthField, "1,4,7,10")
}

// Yearly runs the task on January 1st at midnight.
func (t *Task) Yearly() *Task { return t.YearlyOn(time.January, 1, "00:00") }

// YearlyOn runs the task every year on the month and day, at a time such as
// "17:00".
func (t *Task) YearlyOn(month time.Month, day int, at string) *Task {
	return t.MonthlyOn(day, at).set(monthField, strconv.Itoa(int(month)))
}
