package config

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
)

// Log holds the logger's settings.
type Log struct {
	// Level is the lowest level that is logged, unless a channel has a
	// level of its own, from LOG_LEVEL: debug, info, warning, or error. It
	// also accepts warn for warning, notice for info, and critical, alert,
	// and emergency for error.
	Level slog.Level
	// Format is text or json, unless a channel has a format of its own,
	// from LOG_FORMAT.
	Format string
	// Channels are where log lines are written, from the comma-separated
	// LOG_CHANNEL, such as stderr,daily. Every channel receives every line
	// at or above its level.
	Channels []LogChannel
	// Days is how many days of files the daily channel keeps, from
	// LOG_DAILY_DAYS. Zero keeps them all.
	Days int
}

// LogChannel is a destination for log lines.
type LogChannel struct {
	// Name is where the channel writes: stderr, stdout, or daily, which
	// writes a file per day in storage/logs, such as
	// laravel-2026-11-12.log. A daily file starts at midnight in the
	// server's time zone.
	Name string
	// Level is the lowest level the channel writes, from
	// LOG_<NAME>_LEVEL, such as LOG_DAILY_LEVEL. Nil means [Log.Level].
	Level slog.Leveler
	// Format is text or json, from LOG_<NAME>_FORMAT, such as
	// LOG_DAILY_FORMAT. Empty means [Log.Format].
	Format string
}

func logFromEnv(env *Env) Log {
	names := Value(env, "LOG_CHANNEL", []string{"stderr"}, parseLogChannels)
	channels := make([]LogChannel, len(names))
	for i, name := range names {
		channels[i].Name = name
		prefix := "LOG_" + strings.ToUpper(name)
		if _, ok := env.Lookup(prefix + "_LEVEL"); ok {
			channels[i].Level = Value(env, prefix+"_LEVEL", slog.LevelInfo, parseLevel)
		}
		channels[i].Format = Value(env, prefix+"_FORMAT", "", parseLogFormat)
	}

	return Log{
		Level:    Value(env, "LOG_LEVEL", slog.LevelInfo, parseLevel),
		Format:   Value(env, "LOG_FORMAT", "text", parseLogFormat),
		Channels: channels,
		Days:     Value(env, "LOG_DAILY_DAYS", 14, parseCount),
	}
}

var errChannels = errors.New("isn't a list of the log channels stderr, stdout, and daily")

func parseLogChannels(value string) ([]string, error) {
	var names []string
	for name := range strings.SplitSeq(value, ",") {
		switch name = strings.ToLower(strings.TrimSpace(name)); {
		case name == "":
		case name != "stderr" && name != "stdout" && name != "daily":
			return nil, errChannels
		case slices.Contains(names, name):
			return nil, fmt.Errorf("lists %s twice", name)
		default:
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil, errChannels
	}

	return names, nil
}

// parseLevel accepts slog's level names and Laravel's, which have more levels
// than slog does.
func parseLevel(value string) (slog.Level, error) {
	switch strings.ToLower(value) {
	case "debug":
		return slog.LevelDebug, nil
	case "info", "notice":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error", "critical", "alert", "emergency":
		return slog.LevelError, nil
	}

	return 0, errors.New("isn't a log level: debug, info, warning, or error")
}

func parseLogFormat(value string) (string, error) {
	switch format := strings.ToLower(value); format {
	case "text", "json":
		return format, nil
	}

	return "", errors.New("isn't text or json")
}
