package query

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/sid-technologies/pilum/ingredients/gcp"
	"github.com/sid-technologies/pilum/lib/errclass"
	"github.com/sid-technologies/pilum/lib/errors"
	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"
)

// FollowInterval is how often `pilum logs --follow` polls Cloud Logging.
// About 20 reads a minute, well within Cloud Logging's read quota.
const FollowInterval = 3 * time.Second

// maxFollowFailures is how many polls in a row may fail before following
// gives up. A credential or permission error ends it at once.
const maxFollowFailures = 5

// FollowsByPolling reports whether `pilum logs --follow` polls Cloud
// Logging for the service rather than running a streaming command.
func FollowsByPolling(svc serviceinfo.ServiceInfo) bool {
	return readsCloudLogging(svc)
}

// Follower prints a Cloud Run resource's new log entries as they arrive.
type Follower struct {
	Service serviceinfo.ServiceInfo
	Run     func(cmd []string) (string, error) // Runs a gcloud command, returning its stdout
	Print   func(line string)
	Warn    func(msg string)
	Sleep   func(ctx context.Context, d time.Duration) // Returns early when ctx ends
	Now     func() time.Time

	since time.Time       // Timestamp of the newest entry printed
	seen  map[string]bool // insertIds printed at since
}

// Follow prints the snapshot (the newest entries, as `pilum logs` read
// them), then polls for newer entries until ctx ends.
func (f *Follower) Follow(ctx context.Context, snapshot string) error {
	f.seen = map[string]bool{}
	entries, ok := parseEntries(snapshot)
	if !ok {
		f.Print(strings.TrimRight(snapshot, "\n"))
	}
	// The snapshot is newest first; print oldest first.
	for i := len(entries) - 1; i >= 0; i-- {
		f.emit(entries[i])
	}
	if f.since.IsZero() {
		f.since = f.Now().UTC()
	}

	failures := 0
	for {
		f.Sleep(ctx, FollowInterval)
		if ctx.Err() != nil {
			return nil
		}

		err := f.poll()
		if err == nil {
			failures = 0
			continue
		}
		if ctx.Err() != nil {
			return nil
		}
		failures++
		if errclass.NonRetryable(err.Error()) != errclass.None || failures >= maxFollowFailures {
			return errors.Wrap(err, "following logs")
		}
		f.Warn("reading logs failed; retrying: " + firstLine(err.Error()))
	}
}

// poll prints the entries at or after since that haven't been printed.
func (f *Follower) poll() error {
	job := f.Service.Type == "gcp-cloud-run-job"
	raw, err := f.Run(gcp.GenerateLogsSinceCommand(f.Service, job, f.since.Format(time.RFC3339Nano)))
	if err != nil {
		return err
	}
	entries, ok := parseEntries(raw)
	if !ok {
		return errors.New("unexpected gcloud logging output: %s", firstLine(raw))
	}
	for _, e := range entries {
		f.emit(e)
	}
	return nil
}

// emit prints an entry not printed before and moves since forward.
// Entries can share a timestamp, so those at since are told apart by
// insertId. An entry older than since was printed already (or arrived too
// late to keep the output in order) and is skipped. An entry whose
// timestamp doesn't parse is printed but doesn't move since.
func (f *Follower) emit(e cloudLogEntry) {
	if e.InsertID != "" && f.seen[e.InsertID] {
		return
	}
	ts, err := time.Parse(time.RFC3339Nano, e.Timestamp)
	if err == nil && ts.Before(f.since) {
		return
	}
	if err == nil {
		if ts.After(f.since) {
			f.since = ts
			f.seen = map[string]bool{}
		}
		if ts.Equal(f.since) && e.InsertID != "" {
			f.seen[e.InsertID] = true
		}
	}
	f.Print(renderCloudLogEntry(e))
}

// parseEntries reads `gcloud logging read --format=json` output. Empty
// output is no entries.
func parseEntries(raw string) ([]cloudLogEntry, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, true
	}
	var entries []cloudLogEntry
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.UseNumber()
	err := dec.Decode(&entries)
	if err != nil {
		return nil, false
	}
	return entries, true
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}
