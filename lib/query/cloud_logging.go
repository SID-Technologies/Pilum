package query

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"
)

// maxFieldValueLen caps how much of one structured field a log line shows.
const maxFieldValueLen = 80

// messageKeys returns the jsonPayload keys that hold a structured line's
// message, in the order they are tried: Cloud Logging's own, slog and pino's
// "msg", structlog's "event".
func messageKeys() []string {
	return []string{"message", "msg", "event"}
}

// isNoiseKey reports whether a jsonPayload key is left out of a rendered
// line: the level is shown as the severity, the time is the entry's
// timestamp, pino's pid/hostname/v say nothing about the message, and
// logging.googleapis.com/* keys are Cloud Logging's own metadata.
func isNoiseKey(key string) bool {
	switch key {
	case "level", "severity", "time", "timestamp", "ts", "pid", "hostname", "v":
		return true
	default:
		return strings.HasPrefix(key, "logging.googleapis.com/")
	}
}

// cloudLogEntry is the part of a Cloud Logging LogEntry a log line shows.
type cloudLogEntry struct {
	InsertID     string          `json:"insertId"`
	Timestamp    string          `json:"timestamp"`
	Severity     string          `json:"severity"`
	TextPayload  string          `json:"textPayload"`
	JSONPayload  map[string]any  `json:"jsonPayload"`
	ProtoPayload map[string]any  `json:"protoPayload"`
	HTTPRequest  *cloudLogHTTPRq `json:"httpRequest"`
}

type cloudLogHTTPRq struct {
	RequestMethod string `json:"requestMethod"`
	RequestURL    string `json:"requestUrl"`
	Status        any    `json:"status"`
	Latency       string `json:"latency"`
}

// RenderLogs turns a logs snapshot into the lines `pilum logs` prints. Cloud
// Run services and jobs are read as Cloud Logging JSON (newest first, see
// gcp.GenerateLogsCommand), so they are rendered here oldest first, one
// `<timestamp> <SEVERITY> <message> <field=value...>` line per entry. Other
// providers' output, and output that isn't the JSON expected, is returned
// as it is.
func RenderLogs(svc serviceinfo.ServiceInfo, logs string) string {
	if !readsCloudLogging(svc) {
		return logs
	}
	return RenderCloudLoggingEntries(logs)
}

// readsCloudLogging reports whether GenerateLogsCommand reads the service's
// logs as Cloud Logging JSON. It mirrors the dispatch in GenerateLogsCommand.
func readsCloudLogging(svc serviceinfo.ServiceInfo) bool {
	switch svc.Type {
	case "gcp-cloud-run", "gcp-cloud-run-job":
		return true
	case "gcp-mig-container", "azure-container-apps", "aws-lambda", "aws-lambda-image",
		"aws-lambda-sam", "aws-ecs", "cloudflare-pages", "cloudflare-workers":
		return false
	default:
		return svc.Provider == "gcp"
	}
}

// RenderCloudLoggingEntries renders `gcloud logging read --format=json
// --order=desc` output oldest first. Output that doesn't parse as a list of
// entries is returned unchanged, so an unexpected gcloud reply is still seen.
func RenderCloudLoggingEntries(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}

	var entries []cloudLogEntry
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.UseNumber()
	err := dec.Decode(&entries)
	if err != nil {
		return raw
	}

	// Read newest first so --limit keeps the newest; print oldest first.
	slices.Reverse(entries)

	var b strings.Builder
	for _, e := range entries {
		b.WriteString(renderCloudLogEntry(e))
		b.WriteString("\n")
	}
	return b.String()
}

func renderCloudLogEntry(e cloudLogEntry) string {
	parts := []string{formatLogTimestamp(e.Timestamp)}

	severity := entrySeverity(e)
	if severity != "" {
		parts = append(parts, severity)
	}

	if e.HTTPRequest != nil {
		parts = appendNonEmpty(parts, renderHTTPRequest(*e.HTTPRequest))
	}

	switch {
	case e.TextPayload != "":
		parts = append(parts, strings.TrimRight(e.TextPayload, "\n"))
	case e.JSONPayload != nil:
		parts = appendNonEmpty(parts, renderJSONPayload(e.JSONPayload))
	case e.ProtoPayload != nil:
		parts = appendNonEmpty(parts, renderProtoPayload(e.ProtoPayload))
	default:
		// No payload: the timestamp and severity are all there is.
	}

	return strings.Join(parts, " ")
}

func appendNonEmpty(parts []string, s string) []string {
	if s == "" {
		return parts
	}
	return append(parts, s)
}

// formatLogTimestamp prints an entry's time like `gcloud run services logs
// read` did: UTC, to the second. A time that doesn't parse is shown as given.
func formatLogTimestamp(ts string) string {
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return ts
	}
	return t.UTC().Format(time.DateTime)
}

// entrySeverity is the entry's severity, or, when Cloud Logging didn't set
// one (pino's numeric levels, a "level" key it doesn't map), the payload's
// own level. DEFAULT means none was set and isn't shown.
func entrySeverity(e cloudLogEntry) string {
	if e.Severity != "" && e.Severity != "DEFAULT" {
		return e.Severity
	}

	level, ok := e.JSONPayload["level"]
	if !ok {
		return ""
	}

	switch v := level.(type) {
	case string:
		return strings.ToUpper(v)
	case json.Number:
		return pinoSeverity(v)
	default:
		return ""
	}
}

// pinoSeverity maps pino's numeric levels to Cloud Logging severities.
func pinoSeverity(n json.Number) string {
	level, err := n.Int64()
	if err != nil {
		return ""
	}

	switch {
	case level >= 60:
		return "CRITICAL"
	case level >= 50:
		return "ERROR"
	case level >= 40:
		return "WARNING"
	case level >= 30:
		return "INFO"
	default:
		return "DEBUG"
	}
}

// renderHTTPRequest prints a request log as `GET 200 <url> <latency>`.
func renderHTTPRequest(r cloudLogHTTPRq) string {
	parts := []string{}
	parts = appendNonEmpty(parts, r.RequestMethod)
	if r.Status != nil {
		parts = appendNonEmpty(parts, scalarString(r.Status))
	}
	parts = appendNonEmpty(parts, r.RequestURL)
	parts = appendNonEmpty(parts, r.Latency)
	return strings.Join(parts, " ")
}

// renderJSONPayload prints a structured line's message followed by its
// other fields as sorted key=value pairs.
func renderJSONPayload(payload map[string]any) string {
	parts := []string{}

	messageKey := ""
	for _, key := range messageKeys() {
		v, ok := payload[key]
		if !ok {
			continue
		}
		messageKey = key
		parts = appendNonEmpty(parts, strings.TrimRight(scalarString(v), "\n"))
		break
	}

	keys := make([]string, 0, len(payload))
	for key := range payload {
		if key == messageKey || isNoiseKey(key) {
			continue
		}
		keys = append(keys, key)
	}
	slices.Sort(keys)

	for _, key := range keys {
		parts = append(parts, key+"="+fieldValue(payload[key]))
	}
	return strings.Join(parts, " ")
}

// renderProtoPayload prints an audit log entry as its method and resource.
func renderProtoPayload(payload map[string]any) string {
	parts := []string{}
	for _, key := range []string{"methodName", "resourceName"} {
		s, ok := payload[key].(string)
		if ok {
			parts = appendNonEmpty(parts, s)
		}
	}
	return strings.Join(parts, " ")
}

// fieldValue prints one structured field compactly: bare when it can be,
// quoted when it has spaces or quotes, cut to maxFieldValueLen.
func fieldValue(v any) string {
	s := scalarString(v)
	runes := []rune(s)
	if len(runes) > maxFieldValueLen {
		s = string(runes[:maxFieldValueLen]) + "..."
	}

	_, isString := v.(string)
	if isString && (s == "" || strings.ContainsAny(s, " \t\n\"=")) {
		return strconv.Quote(s)
	}
	return s
}

// scalarString prints a decoded JSON value: strings and numbers as they are,
// objects and lists as compact JSON.
func scalarString(v any) string {
	switch val := v.(type) {
	case nil:
		return "null"
	case string:
		return val
	case json.Number:
		return val.String()
	case bool:
		return strconv.FormatBool(val)
	default:
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		err := enc.Encode(val)
		if err != nil {
			return fmt.Sprint(val)
		}
		return strings.TrimRight(buf.String(), "\n")
	}
}
