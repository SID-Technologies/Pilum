package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/sid-technologies/pilum/lib/output"
)

const (
	defaultEndpoint = "https://t.pilum.dev/v1/events"
	// sendTimeout bounds how long telemetry can delay a command's exit.
	sendTimeout = time.Second
	pauseFor    = 7 * 24 * time.Hour
	maxEvents   = 50
)

// endpoint is t.pilum.dev, or PILUM_TELEMETRY_ENDPOINT for tests and local Worker development.
func endpoint() string {
	if v := os.Getenv("PILUM_TELEMETRY_ENDPOINT"); v != "" {
		return v
	}
	return defaultEndpoint
}

func lastPath() (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "last-telemetry.json"), nil
}

// Last returns the last payload sent, for `pilum telemetry last`.
func Last() ([]byte, error) {
	p, err := lastPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p) //nolint:gosec // path is the user's own config dir
	if err != nil {
		return nil, errors.New("no telemetry has been sent from this machine")
	}
	return data, nil
}

func paused(s Settings, now time.Time) bool {
	if s.PausedUntil == "" {
		return false
	}
	until, err := time.Parse(time.RFC3339, s.PausedUntil)
	return err == nil && now.Before(until)
}

// Flush sends the current run, if there is one and telemetry is on. It never
// returns an error and gives up after one second, so it can't slow down or
// fail a command. Call it once, after the command has finished.
func Flush(version string, runErr error) {
	r := take()
	if r == nil {
		return
	}
	if on, _ := Enabled(); !on {
		return
	}
	now := time.Now()
	if paused(Load(), now) {
		return
	}

	events := BuildEvents(r, version, runErr, now)
	if len(events) > maxEvents {
		events = events[:maxEvents]
	}
	body, err := json.Marshal(Batch{
		Schema:    schemaVersion,
		InstallID: installID(),
		SentAt:    now.UTC().Format(time.RFC3339),
		Events:    events,
	})
	if err != nil {
		return
	}
	if p, err := lastPath(); err == nil {
		_ = os.WriteFile(p, body, 0o600)
	}

	rep, err := send(body)
	if err != nil {
		output.Debugf("telemetry not sent: %v", err)
		return
	}
	until := now.Add(pauseFor).UTC()
	output.Debugf("%s", describeReply(rep, until))
	if !rep.Accept {
		s := Load()
		s.PausedUntil = until.Format(time.RFC3339)
		_ = Save(s)
	}
}

// reply is the endpoint's answer to a batch.
type reply struct {
	Accept   bool `json:"accept"`
	Accepted int  `json:"accepted"`
	Dropped  int  `json:"dropped"`
}

// describeReply is the debug line for a batch the endpoint answered. until is
// when sending resumes if the endpoint asked to pause.
func describeReply(r reply, until time.Time) string {
	if !r.Accept {
		return "telemetry paused by the endpoint until " + until.Format(time.RFC3339) + "; nothing is sent before then"
	}
	if r.Dropped > 0 {
		return fmt.Sprintf("telemetry sent: %d accepted, %d dropped by the endpoint "+
			"(this build reports values the endpoint's schema doesn't list)", r.Accepted, r.Dropped)
	}
	return fmt.Sprintf("telemetry sent: %d accepted", r.Accepted)
}

func send(body []byte) (reply, error) {
	ctx, cancel := context.WithTimeout(context.Background(), sendTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint(), bytes.NewReader(body))
	if err != nil {
		return reply{}, err
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: sendTimeout}
	res, err := client.Do(req)
	if err != nil {
		return reply{}, err
	}
	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusAccepted {
		return reply{}, errors.New("endpoint answered " + strconv.Itoa(res.StatusCode))
	}
	var rep reply
	err = json.NewDecoder(res.Body).Decode(&rep)
	if err != nil {
		return reply{}, err
	}
	return rep, nil
}
