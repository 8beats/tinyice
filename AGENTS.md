# 8beats/tinyice

This is the 8beats fork of [DatanoiseTV/tinyice](https://github.com/DatanoiseTV/tinyice), the Icecast-compatible server that runs the 8beats radio.

The rest of this repository is upstream's code. Its own docs (`README.md`, `DEVELOPERS.md`, `ARCHITECTURE.md`) describe tinyice itself. This file covers only what the fork adds.

## Why the fork exists

- Upstream stopped publishing images at 2.12.3 (`ghcr.io/datanoisetv/tinyice`). We build our own: `ghcr.io/8beats/tinyice:<version>`, from a tag of this fork.
- We can carry fixes we need before upstream has them (for example the fallback return, for live slots).
- Our changes go upstream as pull requests. The fork stays as close to upstream as possible. Exception: scoped API tokens are fork-only, not offered upstream.

The spec is [`docs/radio.md` in 8beats/cms](https://github.com/8beats/cms/blob/main/docs/radio.md), sections "tinyice test" and "Infrastructure". The radio deploy (Kamal, tinyice's config, the pinned image version) lives in `8beats/radio`, not here.

## What the fork adds

| File | Why |
|---|---|
| `AGENTS.md`, `CLAUDE.md` | This file. `CLAUDE.md` only contains `@AGENTS.md`, so Claude Code reads it too. |
| `.github/workflows/8beats-image.yml` | Builds and pushes our image from a tag of this fork, run by hand. |
| `.github/workflows/8beats-ci.yml` | `gofmt`, `go vet` and `go test` on pull requests and on `main`. |
| `server/token_scopes.go`, `server/token_scopes_test.go`, small changes in `config/config.go` (`APIToken.Mounts`, `APIToken.Scopes`), `server/auth.go` (`checkAuth`), `server/handlers_api_v2.go` (token endpoints), `server/server.go` (middleware), the admin token page, `API.md`, `server/openapi.yaml` | Scoped API tokens ([#3](https://github.com/8beats/tinyice/issues/3)): a token limited to some mounts and scopes (`read`, `autodj:control`, `metadata`). Zamboni's and the CMS's tokens only skip and read on `/auto`. Fork-only. |
| `server/admin_ips.go`, `server/admin_ips_test.go`, small changes in `config/config.go` (`AdminAllowedIPs`), `main.go` (`-admin-allowed-ips`, `TINYICE_ADMIN_ALLOWED_IPS`), `server/server.go` (middleware) | Admin address allowlist: with `admin_allowed_ips` set (IPs or CIDRs; the flag or the `TINYICE_ADMIN_ALLOWED_IPS` variable override it, so the addresses can stay in a secret), the API, the admin UI, login, setup and `/metrics` answer 403 to other addresses, before any auth. Streams, `/status-json.xsl`, `/events`, ACME and DJs' metadata updates stay public. Empty means no limit, as upstream. Could go upstream. |
| `relay/streamer_shutdown.go`, `server/autodj_hooks.go` and their tests, small changes in `config/config.go` (`AutoDJConfig.OnShutdownCommand`), `main.go` (runs the commands on SIGTERM/SIGINT), `relay/streamer.go` (`RescanMusicDir`, a scan also removes deleted files), `server/handlers_api_v2.go` (the field in the AutoDJ API), `server/server.go` and `server/token_scopes.go` (the scan route, scope `autodj:control`), the admin AutoDJ form, `API.md`, `server/openapi.yaml` | AutoDJ shutdown command and rescan ([#7](https://github.com/8beats/tinyice/issues/7)). `on_shutdown_command` runs, before the graceful shutdown, for each playing AutoDJ, with the on-play variables plus `TINYICE_POSITION` and `TINYICE_DURATION`, 3 s at most: Zamboni tells a planned restart from a crash. `POST /api/autodj/{mount}/scan` reads `music_dir` again, so Zamboni can change the safety playlist without a restart. Could go upstream, apart from the token scope. |
| `.github/workflows/release.yml.disabled` | Upstream's `release.yml`, renamed so GitHub never runs it here. |

Fork notes live in this file only (no separate `8BEATS.md`), so there is one place to keep up to date.

### Why `release.yml` is renamed, not guarded

Upstream's release workflow runs on every `v*` tag and would publish releases and images from our fork. GitHub only runs `.yml` and `.yaml` files, so the rename turns it off completely. Git follows the rename on upstream merges: upstream's changes to `release.yml` land in `release.yml.disabled` without conflicts, and any job upstream adds stays off too. An `if:` guard on each job would conflict whenever upstream edits those lines, and a new upstream job would run unguarded.

If an upstream merge brings back a new `release.yml` (or another workflow triggered by tags), disable it the same way.

## Tags

Our releases are tagged `v<upstream version>-8b.<N>` on this fork: `v2.14.0-8b.1`, then `v2.14.0-8b.2`, and so on. `N` starts again at 1 on a new upstream version. The image tag is the tag without its `v`: `ghcr.io/8beats/tinyice:2.14.0-8b.1`. Upstream tags (`v2.14.0`) can be built too, once they are pushed to this fork. Only Lucas pushes tags.

## Build the image

1. On GitHub: Actions > **Build 8beats image** > Run workflow.
2. Enter the tag (default `v2.14.0-8b.1`).

The workflow checks out that tag of this repository, builds the upstream `Dockerfile` for `linux/amd64` with `VERSION` (the tag without its `v`) and `COMMIT`, and pushes `ghcr.io/8beats/tinyice:<version>`, for example `ghcr.io/8beats/tinyice:2.14.0-8b.1`. It then runs `-version` on the pushed image and fails unless it prints that version. It takes about 3.5 minutes.

Build locally, the same way:

```sh
git fetch origin tag v2.14.0-8b.1 --no-tags
mkdir -p /tmp/tinyice-src && git archive v2.14.0-8b.1 | tar -x -C /tmp/tinyice-src
docker build --platform linux/amd64 \
  --build-arg VERSION=2.14.0-8b.1 \
  --build-arg COMMIT=$(git rev-parse 'v2.14.0-8b.1^{commit}') \
  -t tinyice:2.14.0-8b.1 /tmp/tinyice-src
docker run --rm tinyice:2.14.0-8b.1 -version   # TinyIce 2.14.0-8b.1 (commit ..., ...)
```

## Release a new version

1. Merge the pull requests on `main` (Lucas).
2. Tag `main` with the next `v<upstream version>-8b.<N>` and push the tag (Lucas).
3. Change the `default:` of the `tag` input in `.github/workflows/8beats-image.yml` (a pull request), and run the workflow with the tag.
4. Change the image version in `8beats/radio` (its own pull request).

## Carry a fix

Fix it on a branch here and merge it on `main`, then release a new `-8b.N` tag. If the fix is useful upstream, open the pull request upstream too, and drop our copy at the next upstream merge.

## Merge upstream

```sh
git fetch upstream
git switch -c radio/<issue>-upstream-sync main
git merge upstream/main
```

Check that no workflow triggered by tags or pushes came back (see above), then open a pull request.

## Tests

`go test ./...` (see `DEVELOPERS.md`), with `go vet ./...` and `gofmt -l .`. `.github/workflows/8beats-ci.yml` runs them on every pull request. A relay test (pion WebRTC/mDNS) sometimes hangs locally: run it again.

The web UI in `server/frontend/dist` is committed and embedded in the Go binary. The Docker image builds it again from `server/frontend/src`, so a change to the UI source reaches the image without a new `dist`. To check a UI change: `cd server/frontend && npm ci && npx tsc --noEmit`.

## Rules (from [8beats/cms#35](https://github.com/8beats/cms/issues/35))

1. Read `docs/radio.md` in 8beats/cms, this file, then the issue. The spec's decisions are settled: ask in a comment instead of re-opening them in a pull request.
2. Pick the first unchecked item in 8beats/cms#35 whose dependencies are all checked, labelled `agent-ready`, with no assignee and no `in-progress` label. Add `in-progress` and comment "Picking this up".
3. Work on a branch named `radio/<issue number>-<short-name>`. **Never push to `main`, never deploy, never merge.**
4. **Never push `v*` tags** (or any tags) to this fork.
5. Open a pull request that closes the issue. CI must pass. Describe what you checked and how.
6. If the work changes a decision or a detail of the spec, update `docs/radio.md` in 8beats/cms (a small pull request there).
7. **Stop and comment** on the issue, with the label `needs-lucas`, when you need a credential, a deploy, a server or DNS change, a purchase, or a decision the spec doesn't settle. Don't guess.
8. No AI attribution in commits, pull requests or issues.
9. Lucas reviews and merges, then checks the box in 8beats/cms#35.
