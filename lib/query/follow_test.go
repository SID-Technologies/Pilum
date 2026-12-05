package query

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"

	"github.com/stretchr/testify/require"
)

// followHarness runs a Follower against canned poll replies. After the
// replies run out, the next sleep cancels the context.
type followHarness struct {
	replies  []func() (string, error)
	commands [][]string
	printed  []string
	warned   []string
}

func (h *followHarness) follower(svc serviceinfo.ServiceInfo, cancel context.CancelFunc) *Follower {
	return &Follower{
		Service: svc,
		Run: func(c []string) (string, error) {
			h.commands = append(h.commands, c)
			reply := h.replies[0]
			h.replies = h.replies[1:]
			return reply()
		},
		Print: func(line string) { h.printed = append(h.printed, line) },
		Warn:  func(msg string) { h.warned = append(h.warned, msg) },
		Sleep: func(context.Context, time.Duration) {
			if len(h.replies) == 0 {
				cancel()
			}
		},
		Now: func() time.Time { return time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC) },
	}
}

func reply(s string) func() (string, error) { return func() (string, error) { return s, nil } }

func failure(msg string) func() (string, error) {
	return func() (string, error) { return "", errors.New(msg) }
}

func runService() serviceinfo.ServiceInfo {
	return serviceinfo.ServiceInfo{Name: "web", Type: "gcp-cloud-run", Provider: "gcp", Region: "us-central1", Project: "p"}
}

func TestFollowPrintsSnapshotThenNewEntries(t *testing.T) {
	t.Parallel()

	// Snapshot, newest first. Two entries share a timestamp.
	snapshot := `[
	  {"insertId": "c", "timestamp": "2026-12-04T10:00:02Z", "jsonPayload": {"message": "third"}},
	  {"insertId": "b", "timestamp": "2026-12-04T10:00:01Z", "textPayload": "second"},
	  {"insertId": "a", "timestamp": "2026-12-04T10:00:01Z", "textPayload": "first"}
	]`
	h := &followHarness{replies: []func() (string, error){
		// Polls are oldest first and include entries at since again.
		reply(`[
		  {"insertId": "c", "timestamp": "2026-12-04T10:00:02Z", "jsonPayload": {"message": "third"}},
		  {"insertId": "d", "timestamp": "2026-12-04T10:00:02.5Z", "severity": "ERROR", "jsonPayload": {"message": "fourth", "order": 42}}
		]`),
		reply(``),
		reply(`[{"insertId": "e", "timestamp": "2026-12-04T10:00:03Z", "textPayload": "fifth"}]`),
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	err := h.follower(runService(), cancel).Follow(ctx, snapshot)
	require.NoError(t, err)
	require.Equal(t, []string{
		"2026-12-04 10:00:01 first",
		"2026-12-04 10:00:01 second",
		"2026-12-04 10:00:02 third",
		"2026-12-04 10:00:02 ERROR fourth order=42",
		"2026-12-04 10:00:03 fifth",
	}, h.printed)

	// Each poll reads from the newest timestamp printed so far.
	require.Len(t, h.commands, 3)
	first := strings.Join(h.commands[0], " ")
	require.Contains(t, first, `resource.type="cloud_run_revision" AND resource.labels.service_name="web"`)
	require.Contains(t, first, `timestamp>="2026-12-04T10:00:02Z"`)
	require.Contains(t, first, "--order=asc")
	require.Contains(t, first, "--project p")
	require.Contains(t, strings.Join(h.commands[1], " "), `timestamp>="2026-12-04T10:00:02.5Z"`)
}

// A poll that returns older entries again (a backend ignoring the timestamp
// filter) doesn't reprint them.
func TestFollowSkipsEntriesOlderThanTheNewestPrinted(t *testing.T) {
	t.Parallel()

	snapshot := `[{"insertId": "b", "timestamp": "2026-12-04T10:00:02Z", "textPayload": "newest"}]`
	h := &followHarness{replies: []func() (string, error){
		reply(`[
		  {"insertId": "a", "timestamp": "2026-12-04T10:00:01Z", "textPayload": "older"},
		  {"insertId": "b", "timestamp": "2026-12-04T10:00:02Z", "textPayload": "newest"},
		  {"insertId": "c", "timestamp": "2026-12-04T10:00:03Z", "textPayload": "new"}
		]`),
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	require.NoError(t, h.follower(runService(), cancel).Follow(ctx, snapshot))
	require.Equal(t, []string{"2026-12-04 10:00:02 newest", "2026-12-04 10:00:03 new"}, h.printed)
}

func TestFollowStartsFromNowWithEmptySnapshot(t *testing.T) {
	t.Parallel()

	h := &followHarness{replies: []func() (string, error){reply(``)}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	require.NoError(t, h.follower(runService(), cancel).Follow(ctx, ""))
	require.Contains(t, strings.Join(h.commands[0], " "), `timestamp>="2026-12-04T10:00:00Z"`)
	require.Empty(t, h.printed)
}

func TestFollowReadsJobLogs(t *testing.T) {
	t.Parallel()

	svc := runService()
	svc.Type = "gcp-cloud-run-job"
	h := &followHarness{replies: []func() (string, error){reply(``)}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	require.NoError(t, h.follower(svc, cancel).Follow(ctx, ""))
	require.Contains(t, strings.Join(h.commands[0], " "), `resource.type="cloud_run_job" AND resource.labels.job_name="web"`)
}

func TestFollowRetriesTransientFailures(t *testing.T) {
	t.Parallel()

	h := &followHarness{replies: []func() (string, error){
		failure("ERROR: (gcloud.logging.read) connection reset"),
		reply(`[{"insertId": "a", "timestamp": "2026-12-04T10:00:05Z", "textPayload": "back"}]`),
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	require.NoError(t, h.follower(runService(), cancel).Follow(ctx, ""))
	require.Len(t, h.warned, 1)
	require.Equal(t, []string{"2026-12-04 10:00:05 back"}, h.printed)
}

func TestFollowStopsOnAuthErrors(t *testing.T) {
	t.Parallel()

	h := &followHarness{replies: []func() (string, error){
		failure("ERROR: (gcloud.logging.read) PERMISSION_DENIED: logging.logEntries.list"),
		reply(``),
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	err := h.follower(runService(), cancel).Follow(ctx, "")
	require.ErrorContains(t, err, "PERMISSION_DENIED")
	require.Empty(t, h.warned)
}

func TestFollowGivesUpAfterRepeatedFailures(t *testing.T) {
	t.Parallel()

	var replies []func() (string, error)
	for range maxFollowFailures + 1 {
		replies = append(replies, failure("connection reset"))
	}
	h := &followHarness{replies: replies}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	err := h.follower(runService(), cancel).Follow(ctx, "")
	require.ErrorContains(t, err, "following logs")
	require.Len(t, h.warned, maxFollowFailures-1)
}

func TestFollowsByPolling(t *testing.T) {
	t.Parallel()

	require.True(t, FollowsByPolling(serviceinfo.ServiceInfo{Type: "gcp-cloud-run", Provider: "gcp"}))
	require.True(t, FollowsByPolling(serviceinfo.ServiceInfo{Type: "gcp-cloud-run-job", Provider: "gcp"}))
	require.False(t, FollowsByPolling(serviceinfo.ServiceInfo{Type: "aws-lambda", Provider: "aws"}))
	require.False(t, FollowsByPolling(serviceinfo.ServiceInfo{Type: "azure-container-apps", Provider: "azure"}))
}
