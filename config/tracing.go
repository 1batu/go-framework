package config

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
)

// Tracing holds the settings of the exporter that sends the application's
// traces over OTLP, from OpenTelemetry's standard OTEL_* variables. The
// exporter reads its other variables, such as OTEL_EXPORTER_OTLP_TIMEOUT,
// from the process's environment.
type Tracing struct {
	// Endpoint is the full URL to export traces to, or "" to export none.
	// It's OTEL_EXPORTER_OTLP_TRACES_ENDPOINT, or else
	// OTEL_EXPORTER_OTLP_ENDPOINT with /v1/traces added. It's "" when
	// OTEL_SDK_DISABLED is true or OTEL_TRACES_EXPORTER is none.
	Endpoint string
	// Headers are sent with each export, such as an API key, from
	// OTEL_EXPORTER_OTLP_HEADERS and then OTEL_EXPORTER_OTLP_TRACES_HEADERS,
	// each a list such as x-api-key=secret,x-team=storefront.
	Headers map[string]string
	// ServiceName is the service the traces are exported under, from
	// OTEL_SERVICE_NAME. Empty means the service.name in
	// ResourceAttributes, or else [App.Name].
	ServiceName string
	// ResourceAttributes describe the service, from OTEL_RESOURCE_ATTRIBUTES,
	// such as deployment.environment.name=production.
	ResourceAttributes map[string]string
	// Sampler decides which traces are kept, from OTEL_TRACES_SAMPLER:
	// always_on, always_off, traceidratio, parentbased_always_on (the
	// default), parentbased_always_off, or parentbased_traceidratio.
	Sampler string
	// SamplerRatio is the share of traces that the traceidratio samplers
	// keep, from OTEL_TRACES_SAMPLER_ARG: 1 keeps every trace and 0.1 one
	// in ten.
	SamplerRatio float64
}

func tracingFromEnv(env *Env) Tracing {
	headers := Value(env, "OTEL_EXPORTER_OTLP_HEADERS", nil, parseKeyValues)
	for name, value := range Value(env, "OTEL_EXPORTER_OTLP_TRACES_HEADERS", nil, parseKeyValues) {
		if headers == nil {
			headers = map[string]string{}
		}
		headers[name] = value
	}

	return Tracing{
		Endpoint:           tracesEndpoint(env),
		Headers:            headers,
		ServiceName:        env.String("OTEL_SERVICE_NAME", ""),
		ResourceAttributes: Value(env, "OTEL_RESOURCE_ATTRIBUTES", nil, parseKeyValues),
		Sampler:            Value(env, "OTEL_TRACES_SAMPLER", "parentbased_always_on", parseSampler),
		SamplerRatio:       Value(env, "OTEL_TRACES_SAMPLER_ARG", 1.0, parseRatio),
	}
}

func tracesEndpoint(env *Env) string {
	if env.Bool("OTEL_SDK_DISABLED", false) || strings.EqualFold(env.String("OTEL_TRACES_EXPORTER", "otlp"), "none") {
		return ""
	}
	if endpoint := Value(env, "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "", parseEndpoint); endpoint != "" {
		return endpoint
	}
	if base := Value(env, "OTEL_EXPORTER_OTLP_ENDPOINT", "", parseEndpoint); base != "" {
		return strings.TrimRight(base, "/") + "/v1/traces"
	}

	return ""
}

func parseEndpoint(value string) (string, error) {
	u, err := url.Parse(value)
	if err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("isn't an http or https URL, such as http://localhost:4318")
	}

	return value, nil
}

// parseKeyValues reads OpenTelemetry's lists of percent-encoded pairs, such
// as x-api-key=secret,x-team=storefront.
func parseKeyValues(value string) (map[string]string, error) {
	pairs := map[string]string{}
	for pair := range strings.SplitSeq(value, ",") {
		if strings.TrimSpace(pair) == "" {
			continue
		}
		key, raw, ok := strings.Cut(pair, "=")
		decoded, err := url.PathUnescape(strings.TrimSpace(raw))
		if key = strings.TrimSpace(key); !ok || key == "" || err != nil {
			return nil, errors.New("isn't a list of key=value pairs, such as x-api-key=secret")
		}
		pairs[key] = decoded
	}

	return pairs, nil
}

func parseSampler(value string) (string, error) {
	switch sampler := strings.ToLower(value); sampler {
	case "always_on", "always_off", "traceidratio", "parentbased_always_on", "parentbased_always_off", "parentbased_traceidratio":
		return sampler, nil
	}

	return "", errors.New("isn't a sampler: always_on, always_off, traceidratio, parentbased_always_on, parentbased_always_off, or parentbased_traceidratio")
}

func parseRatio(value string) (float64, error) {
	ratio, err := strconv.ParseFloat(value, 64)
	if err != nil || ratio < 0 || ratio > 1 {
		return 0, errors.New("isn't a number from 0 to 1")
	}

	return ratio, nil
}
