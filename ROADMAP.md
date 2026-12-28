# Pilum Roadmap

> Last updated: 2026-12-06. This is a plan, not a promise. Order changes when users ask for something; open an issue or comment on one to move it up.

Pilum deploys code onto infrastructure you already have. Terraform, Pulumi or the console create the resources, and Pilum builds, pushes and ships new versions onto them, for many services at once, in dependency order, with the cloud's own CLI. The roadmap keeps to that line: it adds ways to ship and verify releases, not ways to create infrastructure.

## Now

**Make every release trustworthy.**
- **Fake-cloud tests on every pull request.** Pilum is tested against a harness of fake GCP and AWS APIs (95 scenarios, plus a nightly fault-injection run). Running it as a required check on every pull request, not only nightly, catches regressions before they merge.
- **Check status and rollback parsers against recorded CLI output** ([#146](https://github.com/SID-Technologies/Pilum/issues/146)).
- **Cloudflare Pages production deploys with a version tag.** Today only the tags `main` and `latest` deploy a Pages site to production, so `pilum deploy --tag=v1.4.0` ships the site as a preview while every other service goes live. Add a way to always deploy to production.
- **Builds shouldn't wait on `depends_on`.** Deploys run in dependency waves, as they should. Builds and pushes still run in waves too, which only slows a run down: images don't depend on each other.

## Next

**1. Migrating from AWS Copilot.** AWS ended support for the Copilot CLI on June 12, 2026. Its users keep working ECS services and the CloudFormation stacks Copilot made, and need something to ship new versions onto them. That's what Pilum's [`aws-ecs`](https://pilum.dev/docs/providers/aws-ecs) recipe already does.
- A [Migrate From AWS Copilot](https://pilum.dev/docs/guides/migrate-from-aws-copilot) guide.
- `pilum init` reads `copilot/<service>/manifest.yml` and writes the matching `pilum.yaml`.

**2. Pull request previews (Cloud Run first).** Deploy a pull request's services as tagged Cloud Run revisions that serve no production traffic (`--no-traffic --tag pr-123`), post the preview URLs on the pull request, and remove the tags when it closes. No new infrastructure, and the same `pilum.yaml`. SST, Encore and Porter all have preview environments; on Cloud Run today people write this by hand in CI.

**3. Verify a release, and roll back when it fails.**
- A `verify` step: an HTTP health check, or a command, that must pass after a service deploys and before its dependents start.
- `--rollback-on-failure`: when verify or a later step fails, move that service back to the version it replaced.
- **Canary deploys** ([#148](https://github.com/SID-Technologies/Pilum/issues/148)), Cloud Run first: send a share of traffic to the new revision, verify, then move the rest. Cloud Run's traffic splitting makes this a small step once verify exists.

## Later

Picked up when someone asks for them, roughly in this order:

- **Built for AI agents:** `pilum mcp`, an MCP server that exposes `list`, `check`, `dry-run`, `status`, `logs` and `history`, with `deploy` and `rollback` behind explicit confirmation; `--json` on every command; no interactive prompts when stdin isn't a terminal; and an agent skill for the `check`, `dry-run`, `deploy` loop. Netlify, Vercel, Fly.io, Cloud Run and GoReleaser now ship MCP servers; Pilum's would cover many services across several clouds.
- **Docker Hub and GHCR images** ([#157](https://github.com/SID-Technologies/Pilum/issues/157)): publish a public image alongside a release.
- **Cloudflare Workers** ([#155](https://github.com/SID-Technologies/Pilum/issues/155)), next to the existing Pages recipe.
- **Static sites on S3 and CloudFront** ([#152](https://github.com/SID-Technologies/Pilum/issues/152)).
- **Shared deployment history and locks for teams** ([#147](https://github.com/SID-Technologies/Pilum/issues/147)): today both are local files, so they don't coordinate separate machines or CI runners.
- **Kubernetes** ([#149](https://github.com/SID-Technologies/Pilum/issues/149)): update the image of an existing Deployment, with an explicit `context` so a deploy can never land on the wrong cluster. Kept small, because Pilum's users mostly chose managed services over Kubernetes.
- **Fly.io** ([#150](https://github.com/SID-Technologies/Pilum/issues/150)) and **DigitalOcean App Platform** ([#151](https://github.com/SID-Technologies/Pilum/issues/151)).
- **Secrets from other stores at deploy time** (AWS SSM and Secrets Manager, Vault). Cloud Run already reads Secret Manager references.

## Not planned

- **Creating infrastructure.** Terraform, Pulumi, CDK and SST do it well; Pilum works alongside them.
- **Vercel and Netlify** ([#153](https://github.com/SID-Technologies/Pilum/issues/153), [#154](https://github.com/SID-Technologies/Pilum/issues/154)). Their git integrations already deploy on push and skip unchanged monorepo projects, so a Pilum recipe adds little. A custom recipe can call their CLIs if you need one.
- **Signed binary releases with SBOMs** ([#156](https://github.com/SID-Technologies/Pilum/issues/156) in part). GoReleaser does this thoroughly. Pilum's Homebrew and npm recipes can run after it.
- **A hosted dashboard.** Pilum stays a CLI that runs where your code and credentials are.

## Recently shipped

- **v0.15:** deploys in dependency waves, so a failure stops only that service and its dependents; each region rolls back on its own.
- **v0.12:** AWS ECS, Lambda (zip and image) and rollback on AWS.
- **Custom recipes** loaded alongside the built-in ones, with config variables.

Full history: [releases](https://github.com/SID-Technologies/Pilum/releases).
