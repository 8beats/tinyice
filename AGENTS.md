# 8beats/tinyice

This is the 8beats fork of [DatanoiseTV/tinyice](https://github.com/DatanoiseTV/tinyice), the Icecast-compatible server that runs the 8beats radio.

The rest of this repository is upstream's code. Its own docs (`README.md`, `DEVELOPERS.md`, `ARCHITECTURE.md`) describe tinyice itself. This file covers only what the fork adds.

## Why the fork exists

- Upstream stopped publishing images at 2.12.3 (`ghcr.io/datanoisetv/tinyice`). We build our own: `ghcr.io/8beats/tinyice:<version>`, from a pinned upstream tag.
- We can carry fixes we need before upstream has them (for example the fallback return, for live slots).
- Our changes go upstream as pull requests. The fork stays as close to upstream as possible.

The spec is [`docs/radio.md` in 8beats/cms](https://github.com/8beats/cms/blob/main/docs/radio.md), sections "tinyice test" and "Infrastructure". The radio deploy (Kamal, tinyice's config, the pinned image version) lives in `8beats/radio`, not here.

## What the fork adds

| File | Why |
|---|---|
| `AGENTS.md`, `CLAUDE.md` | This file. `CLAUDE.md` only contains `@AGENTS.md`, so Claude Code reads it too. |
| `.github/workflows/8beats-image.yml` | Builds and pushes our image, run by hand. |
| `.github/workflows/release.yml.disabled` | Upstream's `release.yml`, renamed so GitHub never runs it here. |

Fork notes live in this file only (no separate `8BEATS.md`), so there is one place to keep up to date.

### Why `release.yml` is renamed, not guarded

Upstream's release workflow runs on every `v*` tag and would publish releases and images from our fork. GitHub only runs `.yml` and `.yaml` files, so the rename turns it off completely. Git follows the rename on upstream merges: upstream's changes to `release.yml` land in `release.yml.disabled` without conflicts, and any job upstream adds stays off too. An `if:` guard on each job would conflict whenever upstream edits those lines, and a new upstream job would run unguarded.

If an upstream merge brings back a new `release.yml` (or another workflow triggered by tags), disable it the same way.

## Build the image

1. On GitHub: Actions > **Build 8beats image** > Run workflow.
2. Enter the upstream tag (default `v2.14.0`).

The workflow checks out that tag from `DatanoiseTV/tinyice` (our fork has no tags), builds the upstream `Dockerfile` for `linux/amd64` with `VERSION` (the tag without its `v`) and `COMMIT`, and pushes `ghcr.io/8beats/tinyice:<version>`, for example `ghcr.io/8beats/tinyice:2.14.0`. It then runs `-version` on the pushed image and fails unless it prints that version. It takes about 3.5 minutes.

Build locally, the same way:

```sh
git fetch upstream tag v2.14.0 --no-tags
mkdir -p /tmp/tinyice-src && git archive v2.14.0 | tar -x -C /tmp/tinyice-src
docker build --platform linux/amd64 \
  --build-arg VERSION=2.14.0 \
  --build-arg COMMIT=$(git rev-parse 'v2.14.0^{commit}') \
  -t tinyice:2.14.0 /tmp/tinyice-src
docker run --rm tinyice:2.14.0 -version   # TinyIce 2.14.0 (commit 75a64a9ae41c, ...)
```

## Update the pinned tag

1. Read upstream's `CHANGELOG.md` for the new tag.
2. Change the `default:` of the `tag` input in `.github/workflows/8beats-image.yml`, in a pull request.
3. After the merge, run the workflow.
4. Change the image version in `8beats/radio` (its own pull request).

## Carry a fix

Not needed yet. When it is: fix it on a branch here, open the pull request upstream too, and build from our branch (the workflow will need a `repository`/`ref` input for that). Once upstream releases the fix, go back to building upstream tags.

## Merge upstream

```sh
git fetch upstream
git switch -c radio/<issue>-upstream-sync main
git merge upstream/main
```

Check that no workflow triggered by tags or pushes came back (see above), then open a pull request.

## Tests

Upstream's tests: `go test ./...` (see `DEVELOPERS.md`). The fork has no code changes yet, so there is no CI of its own beyond the image workflow.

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
