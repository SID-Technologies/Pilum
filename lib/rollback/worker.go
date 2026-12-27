package rollback

import (
	"github.com/sid-technologies/pilum/ingredients/cloudflare"
	"github.com/sid-technologies/pilum/lib/errors"
	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"
	"github.com/sid-technologies/pilum/lib/workerversions"
)

// planWorker sends a Worker's traffic back to an earlier version. --to takes
// the tag it was deployed with or a version ID.
func planWorker(plan *Plan, svc serviceinfo.ServiceInfo, to string, run Runner) error {
	listed, err := run(cloudflare.GenerateWorkerDeploymentsCommand(svc))
	if err != nil {
		return errors.Wrap(err, "listing deployments of %s", svc.DisplayName())
	}
	deployments, versions, err := workerversions.ParseDeployments(listed)
	if err != nil {
		return errors.Wrap(err, "%s", svc.DisplayName())
	}
	live, err := workerversions.Live(deployments, versions)
	if err != nil {
		return errors.Wrap(err, "%s", svc.DisplayName())
	}

	var target workerversions.Version
	var found bool
	if to == "" {
		target, found = workerversions.Previous(deployments, versions, live)
		if !found {
			return nothingToDo("%s: no earlier deployed version than %s among the recent ones; pass --to <version ID>",
				svc.DisplayName(), workerversions.Label(versions, live.ID))
		}
	} else {
		target, found = workerversions.Find(versions, to)
		if !found {
			return errors.New("%s: no recent version has the tag or ID %q; an older one needs its full version ID",
				svc.DisplayName(), to)
		}
	}

	// In a gradual rollout the live version still shares traffic, so asking
	// for it by name finishes the rollout rather than changing nothing.
	if target.ID == live.ID && len(deployments[0].Versions) == 1 {
		return nothingToDo("%s: version %s is already live", svc.DisplayName(), workerversions.Label(versions, live.ID))
	}

	plan.From = workerversions.Label(versions, live.ID)
	plan.To = workerversions.Label(versions, target.ID)
	plan.Command = cloudflare.GenerateWorkerRollbackCommand(svc, target.ID)
	return nil
}
