# edgectl in its own repo, released as `edge`

Date: 2026-12-02 · Status: draft, awaiting approval

## Intent

`edgectl`, the Go CLI and board server at `fantasy_sports/edge/app`, can only run from inside that folder.
It isn't on PATH, and the launchd board runs whatever binary was last built in the repo.

The operator wants three things:
- edgectl in its **own git repo** (`~/adori/edgectl`, which exists and is empty).
- **Semantic versions** for every release.
- An installed binary named **`edge`** on PATH.

The board GUI should run a **released version**, never a working-tree build. A model refit is a release: fit, then
release. A version number therefore pins both the code and the model that priced a bet.

## Goals

- `edge <cmd>` works from any directory.
- Every installed binary reports its version, commit and model fingerprint (`edge version`).
- One command cuts a release: `make release VERSION=x.y.z`. It refuses a dirty tree or failing checks.
- One command rolls back: `make use VERSION=x.y.z`.
- The launchd board runs the active release and restarts on release or rollback.
- Model refits in `fantasy_sports` flow into the edgectl repo and ship as a release.
- edge/app's git history is preserved in the new repo.

## Non-goals

- Homebrew tap, goreleaser, CI-built binaries, or multi-platform builds. This is single-user, macOS only.
- Moving the Python model, data, beliefs, moneylines or props out of `fantasy_sports`.
- Changing any command's behaviour, flags or output (beyond `version` and `EDGE_HOME`).

## Anti-goals (a failure even if it "works")

- A bet's price that can't be traced to a version. The narrative or betlog can't say which model priced it.
- The board silently running a dev build, or a build newer than the active release.
- Any change to `~/fanatics-bonus.jsonl` or `~/bankroll.jsonl` formats, or to how existing rows are read.
- A release that embeds model artifacts different from the committed ones in `fantasy_sports`.

## Constraints and facts (as of 2026-12-02)

- **Module.** `edge/app` is module `edge` (Go 1.25, one dependency, yaml.v3). It contains `cmd/edgectl`,
  `cmd/powersim` and `internal/...`.
- **cwd-relative defaults.** These only resolve from `edge/app`:
  - `-dir ../moneylines`
  - `../props`
  - `../model/data/raw/games.csv`

  Betlog and ledger defaults are already absolute (`~/…jsonl`).
- **Embedded model artifacts.** `internal/scenario/artifacts/{residuals,conditionals,belief,line_model}.json` are
  `go:embed`ded. The fit scripts write them into the Go tree:
  - `model/analysis/fit_residuals.py`, `fit_conditionals.py`, `fit_belief.py`, `fit_line_model.py`
  - Their `ARTIFACT` constants point at `../app/internal/scenario/artifacts/`.
- **Embedded board UI.** `board_serve.go` embeds the static board UI.
- **Makefiles.**
  - `fantasy_sports/edge/Makefile` calls `./app/edgectl` or `cd app && ./edgectl` in about 15 targets: board*,
    beliefs*, demo, power-table. It also forwards the Go targets to `app/`.
  - The repo-root `Makefile` builds and checks `edge/app` as one of its modules.
- **Weekly forecast.** `edge/beliefs/mechanical_forecast.py` runs `./edgectl` with `cwd=edge/app`.
- **Cutover window:** any time. The operator said the board can go down whenever.
- **Remote:** the operator approved creating the private GitHub repo `wubrg/edgectl`.
- **launchd.** `app/com.edge.serve.plist.template` runs the repo binary on `:8085`, with
  `WorkingDirectory=edge/app` (load-bearing because of the relative defaults).
- **No CI.** `fantasy_sports` has no GitHub Actions.
- **PATH and tools.** `~/bin`, `~/.local/bin` and `~/go/bin` are on PATH. go, gh and brew are installed;
  goreleaser is not.
- **Skills, docs and memory** reference `edgectl` and `edge/app`:
  - `.claude/skills/{urps,bet-logging}`
  - `URPS-Prompt-v3.md`
  - memory files
- **Session isolation.** A Claude session isolated to the `fantasy_sports` worktree cannot run git in
  `~/adori/edgectl`. Repo work there runs in a session started in that repo.

## Approaches

1. **Local `make release` (chosen by the operator).**
   - Release flow: tag `vX.Y.Z` → build with ldflags → install to `~/.local/share/edge/versions/edge-vX.Y.Z` → point
     `~/bin/edge` at it.
   - Rollback re-points the symlink.
   - GitHub Actions runs `make check` on PRs only.
   - Fits a single-user Mac and gives launchd a stable path.
2. **GitHub Releases + Homebrew tap.** CI builds on tag and you upgrade with `brew upgrade edge`. Rejected: a tap
   repo plus private-repo credentials is more setup than one user needs, and rollback is clumsier.
3. **`go install …@vX.Y.Z`.** Rejected:
   - It needs private-module setup.
   - The binary name follows the folder.
   - Nothing records which version is live.

Model coupling: the operator chose **option A**. Artifacts stay compiled in, and a refit ships as a release. The
rejected alternative was runtime-loaded artifacts, which would unpin the version from the model.

## Design

### Repo layout (`~/adori/edgectl`)

- History comes from `git subtree split --prefix=edge/app` on `fantasy_sports` main, so edge/app's commits keep
  their messages and dates.
- **Module path** `github.com/wubrg/edgectl`; all `edge/internal/...` imports are rewritten. *(my call)*
- **Command folder** `cmd/edgectl` → `cmd/edge`, so the binary is `edge`. `powersim` stays as `cmd/powersim`.
- **Remote:** a private GitHub repo `wubrg/edgectl`. Feature work follows the standing branch → PR → merge flow.
  *(approved by the operator 2026-12-02)*
- Committed `internal/scenario/artifacts/*.json` stay as they are. Their provenance is described below.

### Version stamping

- `internal/buildinfo` holds `Version`, `Commit` and `BuildDate`, set by `-ldflags -X`. An unstamped build says
  `dev`.
- `ModelHash` is computed at runtime: sha256 over the embedded artifact bytes, sorted by name, first 12 hex.
- `edge version` prints all four. `edge --version` and `edge -v` are aliases.
- **Every betlog writer stamps its rows** *(my call)*: `bet place`, the board's `/api/place` (`handlePlace`,
  `board_log_api.go`, the main way bets get logged), and `scenario -log`.
  - The stamp is two new JSON keys on the `bet` object, `edge_version` and `model_hash`, written through one shared
    helper. No existing key changes or is reused, and the narrative text is untouched.
  - Readers (the GUI log tab, edgectl itself, `model/analysis/urps_scorecard.py`) ignore unknown keys today. A test
    round-trips an old row and a new row through the Go reader.
  - Projection and belief log rows get the same two keys.
- `board serve` shows the version and model hash in the page footer and in `/api/version`.

### Semver policy *(my call; correct if you disagree)*

| Bump | When |
|---|---|
| MAJOR | Something that breaks existing data or habits: removing or renaming a command or flag, changing betlog or ledger semantics, changing an existing command's output contract in a way scripts rely on. |
| MINOR | A model refit (prices change), a new command, flag or board feature. |
| PATCH | A bug fix that changes no price and no interface. |

The first release from the new repo is **v1.0.0**. It's the same code and model as the last `fantasy_sports` build;
only the binary name, `EDGE_HOME` and `version` are new.

### Data location: `EDGE_HOME`

All path defaults are covered *(my call; the builder check found seven more than the first draft listed)*:

| Today | Becomes |
|---|---|
| `../moneylines`, `../props`, `../model/data/raw/games.csv` (relative to `edge/app`) | `$EDGE_HOME/moneylines`, `$EDGE_HOME/props`, `$EDGE_HOME/model/data/raw/games.csv` |
| `beliefs/log.jsonl` (`beliefs.go:172,321,402`, `beliefs_score.go:79`), relative to the caller's cwd, so it only worked from `edge/` | `$EDGE_HOME/beliefs/log.jsonl` |
| `beliefs/projections.jsonl` (`projections.go:46,254,295`), likewise | `$EDGE_HOME/beliefs/projections.jsonl` |
| board beliefs dir = `filepath.Dir(-dir)/beliefs` | unchanged; it follows `-dir`, which now defaults under `EDGE_HOME` |

Each new default resolves to the **same file** the existing Makefile targets already pass explicitly, so no row
lands in a different file. A test pins every default to its `$EDGE_HOME` path.

- Resolution order: the flag, then `EDGE_HOME`, then `~/.config/edge/config.yaml` (`home: …`), then an error
  naming all three. The cwd-relative defaults are removed.
- `EDGE_HOME` = `/Users/adamwieberg/adori/fantasy_sports/edge`.
- Defaults become `$EDGE_HOME/moneylines`, `$EDGE_HOME/props` and `$EDGE_HOME/model/data/raw/games.csv`.
- Betlog and ledger defaults stay as they are.
- `make install-config` in the edgectl repo writes the config file once.

### Release and install (edgectl repo Makefile)

**`make release VERSION=x.y.z`:**
1. Refuse if the tree is dirty, not on `main`, `VERSION` isn't greater than the latest tag, or the tag exists.
2. Run `make check` (fmt-check, vet, test, UI smoke).
3. Tag `vX.Y.Z` (annotated, message = the CHANGELOG section).
4. Build `edge` with ldflags into `~/.local/share/edge/versions/edge-vX.Y.Z`.
5. `make use VERSION=x.y.z`.
6. `git push --follow-tags`.

**`make use VERSION=x.y.z`:**
- Point `~/bin/edge` → that version's binary, plus a compatibility symlink `~/bin/edgectl` → same.
- Restart the board agent (`launchctl kickstart -k gui/$UID/com.edge.serve`).
- Print `edge version`.

**Other targets:**
- `make versions` lists installed versions and marks the active one.
- `make build` stays a dev build in the repo (version `dev`). It never touches `~/bin`.

**Changelog:** `CHANGELOG.md` in Keep-a-Changelog form. `release` refuses if there's no section for `VERSION`.

### launchd board

- The plist template moves to the edgectl repo.
- `ProgramArguments[0]` = `/Users/adamwieberg/bin/edge`, with `EnvironmentVariables` `EDGE_HOME`.
- `WorkingDirectory` is no longer load-bearing.
- `make board-install` moves with it. The board always runs the active release.

### Model refit flow (fantasy_sports → edgectl)

1. The fit scripts' artifact path changes to `fantasy_sports/edge/model/artifacts/`. That folder is committed in
   `fantasy_sports` and is the source of truth.
   - Only `fit_residuals.py:55` and `fit_conditionals.py:61` hard-code the path. `fit_belief.py`,
     `fit_line_model.py`, `beliefpack.py` and `player.py` derive theirs from `fit_conditionals.ARTIFACT`, so
     repointing those two constants moves all the writers and readers.
2. A new `fantasy_sports` target, `make ship-model EDGECTL=~/adori/edgectl`:
   - **refuses** if `model/artifacts/` has uncommitted changes, or if `HEAD` isn't on `origin/main`;
   - copies the four JSONs into `edgectl/internal/scenario/artifacts/`;
   - writes `PROVENANCE` there (the `fantasy_sports` commit `HEAD` plus each file's sha256);
   - prints the new model hash and the diff summary.

   Nothing else is written.
3. In the edgectl repo, the refit goes through the usual branch → PR → merge, then
   `make release VERSION=<minor bump>`. The CHANGELOG entry names the `fantasy_sports` commit the artifacts came
   from.
4. A test in the edgectl repo, `TestArtifactsHaveProvenance`, requires `internal/scenario/artifacts/PROVENANCE`
   (written by `ship-model`) to name a source commit and the sha256 of each file, and checks that the hashes
   match. A hand-edited artifact fails the build.

**The initial PROVENANCE** (v1.0.0) names the `fantasy_sports` main commit the subtree split was cut from, with the
artifacts' path at that commit (`edge/app/internal/scenario/artifacts/`).

**Refit freeze:** no `make fit*` runs between step 1 and the step 6 merge, so the artifacts can't fork.

### fantasy_sports after cutover

The step 6 PR covers everything that calls or builds `edge/app`:

- `edge/Makefile`:
  - Targets call `edge` on PATH instead of `./app/edgectl`.
  - The Go forwarding targets (`build check test vet fmt fmt-check lint clean`, lines 36-46) are removed.
- The repo-root `Makefile` drops `EDGE_DIR := edge/app` from its module list (`Makefile:3-4, :22`).
- `edge/beliefs/mechanical_forecast.py` (the live weekly forecast path) runs `edge` on PATH, the **active release**,
  instead of `./edgectl` with `cwd=edge/app`. It records `edge version` in the forecast's provenance.
- Past-week builders (`week04.forecast.build.py`, `week10.forecast.build.py`) are historical records under ADR-002
  and are left untouched.
- `power-table` becomes `cd $(EDGECTL) && go run ./cmd/powersim`, with `EDGECTL ?= ~/adori/edgectl`.
- `edge/app/` is deleted from `fantasy_sports` in a PR, **only after** v1.0.0 is installed, the board is serving
  from it, and one URPS pricing plus one `bet place` have run against it.
- Skills (`urps`, `bet-logging`), `URPS-Prompt-v3.md` and memory switch from `edgectl` / `cd edge/app` to `edge`.
  The `edgectl` symlink keeps old habits working during the transition.

### CI (edgectl repo)

- One GitHub Actions workflow on PRs to `main` runs `make check`: go 1.25 and node, for the UI smoke test.
- Releases are built locally, never by CI.

## Make is the whole interface (operator requirement, 2026-12-03)

Every action in this design, one-time cutover steps included, is a `make` target. The operator must be able to run
all of it **without a Claude or agent session**. Claude sessions only *implement* the targets; nothing in the
running process depends on one.

**Rules:**
- **Self-documenting.** `make` with no target (or `make help`) lists every target with a one-line `##` description
  and its required variables.
- **Plain shell steps.** Each target is a sequence of plain shell steps.
- **Safety checks.** A destructive or outward-facing target (release, push, board swap, delete `edge/app`) prints
  what it will do and asks `y/N`. `YES=1` skips the prompt.
- **Re-runnable.** Running a target twice is safe: it detects work already done and says so.
- **`RUNBOOK.md`** in the edgectl repo lists, in order, the exact `make` commands for:
  - the cutover;
  - a feature release;
  - a model-refit release;
  - a rollback;
  - "the board is down".

  It contains no prose step that isn't a make command.

**edgectl repo targets:**

| Target | Does |
|---|---|
| `help` | List targets (default) |
| `doctor` | Check `edge` on PATH, active version, `EDGE_HOME` resolves, board agent loaded, `/api/version` answers, go/node present |
| `build` / `check` / `test` / `vet` / `fmt` / `fmt-check` / `lint` / `smoke` | Dev build into the repo (version `dev`) and the pre-commit bundle |
| `feature NAME=…` | `git switch -c feat/NAME` from an up-to-date `main` |
| `pr` | Push the branch and `gh pr create` with the CHANGELOG `Unreleased` section as the body |
| `merge` | `gh pr merge --squash` once checks pass, then `git switch main && git pull` |
| `release-patch` / `release-minor` / `release-major` | Compute the next version from the latest tag, move the CHANGELOG `Unreleased` section under it, then run `release` |
| `release VERSION=x.y.z` | The release steps in "Release and install" |
| `use VERSION=x.y.z` | Activate an installed version and restart the board |
| `rollback` | `use` the previously active version (recorded in `~/.local/share/edge/previous`) |
| `versions` | List installed versions; mark the active one |
| `install-config EDGE_HOME=…` | Write `~/.config/edge/config.yaml` |
| `board-install` / `board-load` / `board-unload` / `board-restart` / `board-status` | launchd agent for the released `edge` |
| `board-cutover` | Back up the old plist as `.pre-v1`, install the new one, swap, verify `/api/version` |
| `board-rollback` | Restore `.pre-v1` and confirm `:8085` answers |
| `compare OLD=… ARGS="…"` | Run the same command through the old binary and `edge`; diff the output (cutover step 5) |
| `ship-model-check` | Verify `internal/scenario/artifacts/PROVENANCE` matches the files (the same check as the test) |

**fantasy_sports targets** (added to `edge/Makefile`):

| Target | Does |
|---|---|
| `edgectl-split EDGECTL=~/adori/edgectl` | One-time: `git subtree split --prefix=edge/app` from `origin/main` and push to the edgectl repo's `main` (refuses if it isn't empty) |
| `ship-model EDGECTL=…` | As in "Model refit flow" |
| `edgectl-retire` | One-time: refuses unless `edge version` reports ≥ 1.0.0 and the board answers it; then removes `edge/app/` on a branch and opens the PR |

The GitHub remote is created once with a target too: `make remote` in the edgectl repo runs
`gh repo create wubrg/edgectl --private --source=. --push`.

## Who runs what *(my call)*

| Steps | Run by | Approvals |
|---|---|---|
| 1–5 | A Claude session started in `~/adori/edgectl`, working from this design and the plan | The operator approves each write outside the repo as it's prompted: `~/bin`, `~/.local/share/edge`, `~/.config/edge`, `~/Library/LaunchAgents`, `launchctl` |
| 6–7 | A session in `fantasy_sports` (this one or the next) | Normal PR flow |

The old binary stays at `fantasy_sports/edge/app/edgectl` until step 6, so step 5 can compare old and new side by
side.

## Board cutover and rollback

- The old plist is saved as `~/Library/LaunchAgents/com.edge.serve.plist.pre-v1` before the swap.
- `make board-rollback` in the edgectl repo:
  1. unloads the new plist;
  2. restores `.pre-v1` and loads it;
  3. curls `:8085` to confirm the board is back.
- The swap itself is unload, then load, then a check that `/api/version` answers, about a minute of board downtime.
  It runs inside the cutover window in the Constraints section.

## Cutover sequence

1. **Split and seed.** `git subtree split` of edge/app → push to `~/adori/edgectl` main. Create the
   `wubrg/edgectl` remote (after confirmation).
2. **Restructure in edgectl via PR:** module path, `cmd/edge`, buildinfo + `version`, `EDGE_HOME`, release, use and
   versions targets, CHANGELOG, CI, plist, provenance test with an initial PROVENANCE for the current artifacts.
3. `make install-config`, then `make release VERSION=1.0.0`. `edge version` works from `~`.
4. **Board switch.** Install the new plist, unload the old agent, load the new one. Confirm `/api/version` shows
   v1.0.0.
5. **Smoke.** One `edge hitrate`, one `edge board report`, and one `bet place` to a scratch betlog (`-betlog /tmp/…`)
   all match the old binary's output on the same inputs.
6. **fantasy_sports PR:**
   - Makefile on `edge`.
   - Fit scripts write to `model/artifacts/`.
   - `ship-model`.
   - Skills and docs updated.
   - Delete `edge/app/`.
7. Update memory: this flow becomes the standing "feature work" path for edgectl.

## Left to the builder

- Exact Makefile shell for the version comparison, symlink swap and launchctl calls.
- Where `EDGE_HOME` resolution lives (a small `internal/home` package is the obvious spot) and how each command
  reaches it.
- CI workflow details (caching, node version).
- Wording of `edge version` output and the board footer.
