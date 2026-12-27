// Package workerversions reads the versions and deployments of a Cloudflare
// Worker from wrangler's JSON output, and picks the version to roll back to.
//
// A version is an immutable upload of a Worker's code and settings. A
// deployment says which version, or split of versions, gets traffic.
// Changing a secret or setting makes a version too, without a tag.
package workerversions

import (
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/sid-technologies/pilum/lib/errors"
)

// shortIDLen is how much of a version ID Label shows, and the least --to
// accepts as the start of one.
const shortIDLen = 8

// versionID matches a full version ID, a UUID.
var versionID = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// Version is one uploaded version.
type Version struct {
	ID       string `json:"id"`
	Metadata struct {
		CreatedOn time.Time `json:"created_on"`
	} `json:"metadata"`
	Annotations map[string]string `json:"annotations"`
}

// Tag is the release the version was deployed with, or "".
func (v Version) Tag() string {
	return v.Annotations["workers/tag"]
}

// Share is a version's part of a deployment's traffic.
type Share struct {
	VersionID  string  `json:"version_id"`
	Percentage float64 `json:"percentage"`
}

// Deployment is what got traffic from CreatedOn until the next deployment.
type Deployment struct {
	CreatedOn string  `json:"created_on"`
	Versions  []Share `json:"versions"`
}

// ParseStatus reads `wrangler deployments status --json` followed by
// `wrangler versions list --json`.
func ParseStatus(out string) (Deployment, []Version, error) {
	var live Deployment
	var versions []Version
	err := decodeAll(out, &live, &versions)
	return live, versions, err
}

// ParseDeployments reads `wrangler deployments list --json` followed by
// `wrangler versions list --json`. Both come back newest first.
func ParseDeployments(out string) ([]Deployment, []Version, error) {
	var deployments []Deployment
	var versions []Version
	err := decodeAll(out, &deployments, &versions)
	if err != nil {
		return nil, nil, err
	}

	// created_on is RFC 3339 in UTC with a fixed width, so it sorts as text.
	slices.SortStableFunc(deployments, func(a, b Deployment) int { return strings.Compare(b.CreatedOn, a.CreatedOn) })
	slices.SortStableFunc(versions, func(a, b Version) int { return b.Metadata.CreatedOn.Compare(a.Metadata.CreatedOn) })
	return deployments, versions, nil
}

// decodeAll reads the JSON documents in out into targets, one each.
func decodeAll(out string, targets ...any) error {
	dec := json.NewDecoder(strings.NewReader(out))
	for _, target := range targets {
		err := dec.Decode(target)
		if errors.Is(err, io.EOF) {
			return errors.New("wrangler printed less than expected")
		}
		if err != nil {
			return errors.Wrap(err, "reading wrangler's JSON output")
		}
	}
	return nil
}

// Label is how a version is shown: "a1b2c3d4 (v1.4.0)", or only the short ID
// for a version without a tag.
func Label(versions []Version, id string) string {
	label := id
	if len(id) > shortIDLen {
		label = id[:shortIDLen]
	}
	for _, v := range versions {
		if v.ID == id && v.Tag() != "" {
			return label + " (" + v.Tag() + ")"
		}
	}
	return label
}

// Live returns the version that is live: the newest one when a gradual
// rollout splits traffic, since that is the one a rollback undoes.
func Live(deployments []Deployment, versions []Version) (Version, error) {
	if len(deployments) == 0 || len(deployments[0].Versions) == 0 {
		return Version{}, errors.New("the Worker has no deployment")
	}

	var ids []string
	for _, share := range deployments[0].Versions {
		ids = append(ids, share.VersionID)
	}
	for _, v := range versions {
		if slices.Contains(ids, v.ID) {
			return v, nil
		}
	}

	// Older than the versions wrangler lists, after rolling back that far.
	return Version{ID: ids[0]}, nil
}

// Previous returns the newest version before live that has had traffic, so
// repeated rollbacks keep stepping back, and a version that was uploaded but
// never deployed isn't chosen. It is false when wrangler lists none.
func Previous(deployments []Deployment, versions []Version, live Version) (Version, bool) {
	deployed := map[string]bool{}
	for _, d := range deployments {
		for _, share := range d.Versions {
			deployed[share.VersionID] = true
		}
	}
	for _, v := range versions {
		if deployed[v.ID] && v.Metadata.CreatedOn.Before(live.Metadata.CreatedOn) {
			return v, true
		}
	}
	return Version{}, false
}

// Find returns the version to names: a tag, a version ID or the start of
// one. A tag deployed twice means its newest version. A full ID wrangler
// doesn't list is returned as it is, because Cloudflare can roll back
// further than wrangler lists.
func Find(versions []Version, to string) (Version, bool) {
	for _, v := range versions {
		if v.ID == to || v.Tag() == to {
			return v, true
		}
	}
	if len(to) >= shortIDLen {
		for _, v := range versions {
			if strings.HasPrefix(v.ID, to) {
				return v, true
			}
		}
	}
	if versionID.MatchString(to) {
		return Version{ID: to}, true
	}
	return Version{}, false
}
