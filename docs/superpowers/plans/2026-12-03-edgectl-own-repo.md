# edgectl → own repo, released as `edge` — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Move `fantasy_sports/edge/app` to `~/adori/edgectl` with history. Release it with semver as `edge` on
PATH through `make` targets the operator can run without an agent. Repoint `fantasy_sports` at the released binary.

**Architecture:** The edgectl repo owns the code, the embedded model artifacts and every release, install and board
target. `fantasy_sports` keeps the fits, the data and the weekly workflow, and calls `edge` on PATH. Artifacts flow
one way through `make ship-model`, with a PROVENANCE file the edgectl build verifies.

**Tech Stack:** Go 1.25, GNU make (macOS `/usr/bin/make`), git, gh, launchd, Python 3 (fantasy_sports fits),
GitHub Actions (PR checks only).

**Spec:** `docs/superpowers/specs/2026-12-02-edgectl-own-repo-design.md`. Read it first. This plan argues from it.

## Amendments for waltr (2026-12-14, operator decisions)

Edge moved from the Mac to waltr (k3s) on 2026-12-11. Where this plan and these amendments disagree, the amendments win.

- **Repo:** `~/waltr-home/github/edgectl` (not `~/adori/edgectl`). Remote: private `wubrg/edgectl`.
- **`EDGE_HOME`:** `/home/waltr/waltr-home/github/fantasy_sports/edge` on the host; `/work` inside the board pod.
- **Board:** runs in k3s (manifest `~/homelab/k8s/apps/fantasy-sports.yaml`, Deployment `apps/edge`). It is no longer a Mac launchd agent.
  - **No per-release image** (revised 2026-12-14 during Task 8, superseding "release builds `edge:vX.Y.Z`"). Release binaries are static (`CGO_ENABLED=0`). The pod runs `/home/waltr/.local/share/edge/current` from a read-only hostPath mount at the same path, on the pinned distroless `static-debian13:nonroot` base, which k3s pulls itself. `EDGE_HOME=/work`, `workingDir: /work`. So `use` and `rollback` move the board by swapping the link and running `kubectl rollout restart`; no sudo import, and no manifest bump per release.
  - Task 8's launchd targets are replaced by `board-status`, `board-cutover` (saves the live Deployment to `~/.local/share/edge/board.pre-v1.yaml`, applies only the edge Deployment from the homelab manifest, auto-rolls back if `/api/version` never answers), `board-rollback` and `board-restart`. `compare` is unchanged.
  - **Done 2026-12-14:** v1.0.0 released (edgectl `7ce7c83`, model `98f345d709f0`); `board-cutover` applied; homelab commit `1c90961`; the three `compare` runs were identical.
- **No Mac targets.** The Mac board is retired.
- **Task 1 fix:** `edgectl-split` fetches into the target rather than pushing, because pushing to a checked-out `main` is refused. Ran 2026-12-14: split `06f9076`, source `fantasy_sports@cc6ff1a`.

## Global Constraints

- Every operator action is a `make` target. Plain `make` / `make help` lists targets with `##` descriptions and
  required vars.
- Destructive or outward-facing targets print the plan and ask `y/N`. `YES=1` skips. Every target is safe to re-run.
- Module path is `github.com/wubrg/edgectl`. The binary is `edge` (`cmd/edge`). `cmd/powersim` stays.
- Versions:
  - Install dir: `~/.local/share/edge/versions/edge-vX.Y.Z`.
  - Active links: `~/bin/edge` and `~/bin/edgectl` → the active version.
  - The previous version is recorded in `~/.local/share/edge/previous`.
- Config: `~/.config/edge/config.yaml` with key `home:`. Resolution order: flag, then `EDGE_HOME`, then config,
  then an error naming all three.
  - `EDGE_HOME` = `/Users/adamwieberg/adori/fantasy_sports/edge`.
- Semver:
  - MAJOR = break a command, flag, or betlog/ledger semantics.
  - MINOR = model refit, or a new command/flag/feature.
  - PATCH = a fix that changes no price or interface.
  - The first release is **v1.0.0**.
- Betlog and ledger formats don't change. The only addition is the keys `edge_version` and `model_hash` (omitempty)
  on `bet`, `projection` and belief-log rows.
- launchd label `com.edge.serve`, port `:8085`, logs `/tmp/edgeboard.log` / `/tmp/edgeboard.error.log`. The plist
  runs `/Users/adamwieberg/bin/edge board serve -addr :8085 -ingest-dir /Users/adamwieberg/adori/Edge/ingest` with
  `EnvironmentVariables.EDGE_HOME`.
- No `make fit*` in fantasy_sports between Task 1 and the Task 11 merge.
- Commits end with the session's attribution lines. Feature work goes branch → PR → merge.
- Never commit `edge/beliefs/2026/week04.input.json` / `week04.prompt.md`.

## Review Focus

1. **`EDGE_HOME` unset and no config file.** Any command needing a data path fails with one message naming the
   flag, `EDGE_HOME` and `~/.config/edge/config.yaml`. It never falls back to cwd. *(Task 4 test.)*
2. **`make use VERSION=` for a version that isn't installed.** It refuses, and `~/bin/edge` and `previous` are
   untouched. *(Task 7 make-test.)*
3. **`make release` on a dirty tree, off `main`, with an existing tag, a non-increasing version, or no CHANGELOG
   section.** It refuses before tagging, so there's no tag, no binary and no push. *(Task 7 make-test.)*
4. **An old betlog row without the new keys.** It loads, lists and settles exactly as before. A new row
   round-trips. *(Task 5 test.)*
5. **`board-cutover` re-run after success, or `board-rollback` with no `.pre-v1` backup.** The first reports
   "already cut over" and changes nothing. The second errors clearly and leaves the live plist alone.
   *(Task 8 make-test.)*

---

## Phase A — run in a Claude session started in `~/adori/edgectl` (Task 1 runs in fantasy_sports)

### Task 1: `edgectl-split` target (fantasy_sports)

**Files:**
- Modify: `edge/Makefile` (new section `## --- edgectl repo ---`)

**Interfaces:**
- Produces: `make edgectl-split EDGECTL=~/adori/edgectl [YES=1]`.

- [ ] **Step 1: Add the target.**
  - It refuses if `$(EDGECTL)` has any commit (`git -C $(EDGECTL) rev-parse HEAD` succeeds).
  - It runs `git fetch origin main`, then `git subtree split --prefix=edge/app origin/main -b edgectl-split`.
  - It pushes with `git push $(EDGECTL) edgectl-split:main`, then deletes the local `edgectl-split` branch.
  - It prints the split commit and the source `origin/main` sha. That sha is the initial PROVENANCE source (Task 6).
- [ ] **Step 2: Verify.** `make help | grep edgectl-split` shows it. On a non-empty target it refuses:
  `make edgectl-split EDGECTL=$(mktemp -d)` after a `git init` + empty commit in that dir.
- [ ] **Step 3: Commit, PR, merge** (fantasy_sports flow).
- [ ] **Step 4: Operator runs** `make -C edge edgectl-split EDGECTL=~/adori/edgectl`. Expected: `~/adori/edgectl`
  main holds edge/app's history, and `git -C ~/adori/edgectl log --oneline | wc -l` > 1.

### Task 2: Repo identity, `cmd/edge`, base Makefile, CI, `make remote`

**Files:**
- Modify: `go.mod` (`module github.com/wubrg/edgectl`), every `import "edge/…"` → `"github.com/wubrg/edgectl/…"`
- Move: `cmd/edgectl/` → `cmd/edge/`
- Modify: `Makefile`. Default target `help` (awk over `##`). Keep `build` (→ `./edge`), `test`, `vet`, `fmt`,
  `fmt-check`, `lint`, `smoke`, `check`, `clean`. Add `feature`, `pr`, `merge`, `remote`.
- Create: `.github/workflows/check.yml` (on `pull_request` to `main`: setup-go from `go.mod`, setup-node 20,
  `make check`)
- Create: `.gitignore` (`/edge`, `/edgectl`)
- Delete: the committed `edgectl` binary if tracked

**Interfaces:**
- Produces: binary `edge`, and the make targets `help build check feature NAME= pr merge remote`.
  - `pr` uses `gh pr create --fill-first --body-file <CHANGELOG Unreleased section>`.
  - `merge` = `gh pr merge --squash --delete-branch` after `gh pr checks --watch`, then
    `git switch main && git pull`.
  - `remote` = `gh repo create wubrg/edgectl --private --source=. --push`. It's a no-op if `origin` already exists.

- [ ] **Step 1:** `go build ./... && go vet ./...` fail after the module rename until the imports are rewritten.
  Rewrite them (`gofmt -r` or `sed` over `*.go`), then run again. Expected: PASS.
- [ ] **Step 2:** `make check`. Expected: PASS, with the same test count as `fantasy_sports` `edge/app` (record it).
- [ ] **Step 3:** `make help`. Expected: every target listed with a description.
- [ ] **Step 4:** Commit to `main` (the repo has no remote yet). Then run `make remote` (operator approved). From
  here on, all work goes `make feature` → `make pr` → `make merge`.

### Task 3: Build info and `edge version`

**Files:**
- Create: `internal/buildinfo/buildinfo.go`, `internal/buildinfo/buildinfo_test.go`
- Modify: `cmd/edge/main.go` (subcommand `version`, flags `--version`/`-v`), `cmd/edge/board_serve.go` (`GET /api/version`),
  `cmd/edge/static/app.js` + `index.html` (footer), `cmd/edge/static/smoke.js` (assert footer renders)
- Modify: `internal/scenario` to export `func ArtifactBytes() map[string][]byte` (name → embedded bytes)

**Interfaces:**
- Produces:
  - `var Version = "dev"`, `Commit = "none"`, `BuildDate = ""` (set with `-ldflags -X github.com/wubrg/edgectl/internal/buildinfo.Version=…`).
  - `func ModelHash() string`: sha256 over the artifact bytes, sorted by name, each `name\n` + bytes; first 12 hex.
  - `func String() string` → `edge v1.0.0 (commit abc1234, built 2026-12-03, model 0123456789ab)`.
  - `/api/version` → `{"version","commit","build_date","model_hash"}`.

- [ ] **Step 1: Tests.**
  - `TestModelHashStable`: two calls are equal, and the result is 12 lowercase hex characters.
  - `TestModelHashChangesWithBytes`: the hash function applied to a modified map differs. Factor
    `hashArtifacts(map[string][]byte) string` to make this testable.
  - `TestStringDev`: an unstamped build contains `edge dev`.
  - `TestAPIVersion`: an httptest GET `/api/version` decodes all four keys.
- [ ] **Step 2:** Run them and see them fail. Implement. Run `make check`. Expected: PASS, including smoke.
- [ ] **Step 3:** `make feature NAME=buildinfo` → commit → `make pr` → `make merge`.

### Task 4: `EDGE_HOME` resolution for every data default

**Files:**
- Create: `internal/home/home.go`, `internal/home/home_test.go`
- Modify:
  - `cmd/edge/board.go:14,17` (`defaultBoardDir`, `defaultSchedule`)
  - `cmd/edge/board_props_report.go:44`
  - `cmd/edge/beliefs.go:172,321,402`
  - `cmd/edge/beliefs_score.go:79`
  - `cmd/edge/projections.go:46,254,295`
  - every other `"../…"` default found by `grep -rn '"\.\./' cmd`

**Interfaces:**
- Produces:
  - `func Dir() (string, error)`: resolution order `EDGE_HOME`, then `~/.config/edge/config.yaml` `home:`, then the
    error `edge home not set: pass the flag, set EDGE_HOME, or write ~/.config/edge/config.yaml (make install-config)`.
  - `func Path(rel ...string) (string, error)`.
- Flag defaults become `""`. Each command resolves an empty flag with `home.Path(...)`:
  - `moneylines`
  - `props`
  - `model/data/raw/games.csv`
  - `beliefs/log.jsonl`
  - `beliefs/projections.jsonl`

  An explicit flag always wins.

- [ ] **Step 1: Tests** (with `t.Setenv` and a temp `HOME`):
  - `TestDirEnvWins`
  - `TestDirFromConfig`
  - `TestDirErrorNamesAllThree` (asserts the message contains `EDGE_HOME`, `config.yaml` and `flag`)
  - `TestDefaultsResolveUnderHome`: table-driven over each command's flag, run from a cwd ≠ home; each resolves to
    `$EDGE_HOME/<rel>`.
  - `TestExplicitFlagWins`
- [ ] **Step 2:** Fail → implement → `make check`. Expected: PASS.
- [ ] **Step 3:** Branch → PR → merge.

### Task 5: Stamp `edge_version` and `model_hash` on written rows

**Files:**
- Modify:
  - `internal/betlog/betlog.go` (`Bet` gains `EdgeVersion string json:"edge_version,omitempty"` and
    `ModelHash string json:"model_hash,omitempty"`)
  - `Append` (line 225) fills both on `e.Bet` and `e.Projection` when empty
  - `internal/betlog/projection.go` (`Projection` gets the same two fields)
  - the belief-log writer reached from `beliefs ingest` (`cmd/edge/beliefs.go:172`): its row struct gets the same
    two fields
- Test: `internal/betlog/stamp_test.go`

**Interfaces:**
- Consumes: `buildinfo.Version`, `buildinfo.ModelHash()`.
- `Append` is the single chokepoint for `bet place` (`bet.go`), the board's `/api/place` (`board_log_api.go`),
  `scenario -log` (`scenario.go`) and `journal`. No caller changes.

- [ ] **Step 1: Tests.**
  - `TestAppendStampsBet`: the written JSON has `bet.edge_version` == `buildinfo.Version` and `bet.model_hash` ==
    `ModelHash()`.
  - `TestAppendKeepsCallerStamp`: a pre-set value isn't overwritten.
  - `TestOldRowRoundTrips`: a fixture row copied from a real pre-change betlog line (no new keys) is read by
    `Load`, listed and settled the same way, and the re-marshalled bet has no `edge_version` key.
  - `TestProjectionStamped`.
  - `TestBeliefRowStamped`.
- [ ] **Step 2:** Fail → implement → `make check`. Expected: PASS.
- [ ] **Step 3:** Branch → PR → merge.

### Task 6: Artifact PROVENANCE

**Files:**
- Create: `internal/scenario/artifacts/PROVENANCE`, `internal/scenario/provenance_test.go`
- Modify: `Makefile` (`ship-model-check`)

**Interfaces:**
- PROVENANCE format, line-oriented:
  - `source fantasy_sports@<sha>` and `path <path at that commit>`
  - then one `sha256 <hex>  <file>` per artifact, sorted by file name.
- The initial file:
  - `<sha>` = the `origin/main` sha that Task 1 printed;
  - `path edge/app/internal/scenario/artifacts`;
  - hashes from `shasum -a 256`.

- [ ] **Step 1: Test.** `TestArtifactsHaveProvenance`:
  - parse PROVENANCE;
  - require a 40-hex source sha;
  - require exactly the set `{belief,conditionals,line_model,residuals}.json`;
  - require each embedded file's sha256 to equal its line.

  A one-byte edit to a temp copy must fail. Factor `checkProvenance(prov []byte, files map[string][]byte) error`.
- [ ] **Step 2:** Run it before PROVENANCE exists → FAIL. Write PROVENANCE → PASS. `make ship-model-check` runs
  only this test.
- [ ] **Step 3:** Branch → PR → merge.

### Task 7: Release, install and version targets

**Files:**
- Modify: `Makefile`
- Create:
  - `CHANGELOG.md` (Keep a Changelog; `## [Unreleased]`, then `## [1.0.0]` describing the move, `edge`,
    `EDGE_HOME`, `version` and stamps)
  - `scripts/semver.sh` (next version, compare)
  - `scripts/test-make.sh` (runs targets against a temp `HOME` with stub `launchctl`/`gh`/`git push` on `PATH`)
- Make target `test-make` runs `scripts/test-make.sh`. `check` doesn't include it; CI runs both.

**Interfaces:**
- Produces:
  - `release VERSION=x.y.z [YES=1]`
  - `release-patch|release-minor|release-major`
  - `use VERSION=x.y.z`
  - `rollback`
  - `versions`
  - `install-config EDGE_HOME=…`
  - `doctor`
- `release` follows the spec's "Release and install" order exactly. Its guards run before any side effect, and the
  CHANGELOG `[x.y.z]` section must exist (`release-*` creates it from `Unreleased` first).
- ldflags: `-X …buildinfo.Version=vX.Y.Z -X …Commit=$(git rev-parse --short HEAD) -X …BuildDate=$(date -u +%F)`.
- `use`:
  1. Refuse if the binary is missing.
  2. Write the current target to `previous`.
  3. Swap both links atomically (`ln -sfn` via a temp link + `mv`).
  4. `launchctl kickstart -k gui/$(id -u)/com.edge.serve` if loaded.
  5. Print `edge version`.

**`test-make.sh` cases:**

| Case | Expected |
|---|---|
| release refuses dirty tree | no tag created |
| release refuses existing tag | refusal |
| release refuses `VERSION` ≤ latest | refusal |
| release refuses missing CHANGELOG section | refusal |
| happy path in a temp clone | binary installed, `~/bin/edge version` prints `edge v9.9.9`, tag exists |
| `use` of a missing version | refuses; link and `previous` unchanged |
| `rollback` | restores the previous link |
| `release-minor` from `v1.2.3` | proposes `1.3.0` |
| `doctor` with unset `EDGE_HOME` | reports it as a failure line, non-zero exit |
| re-run `install-config` with the same value | "already set" |

- [ ] **Step 1:** Write `test-make.sh` with these cases. Run it → FAIL.
- [ ] **Step 2:** Implement the targets and scripts. `make test-make` and `make check` → PASS.
- [ ] **Step 3:** Add `make test-make` to `check.yml`. Branch → PR → merge.

### Task 8: launchd board targets, cutover, rollback, compare

**Files:**
- Move: `com.edge.serve.plist.template` → `launchd/com.edge.serve.plist.template`
  - `ProgramArguments[0]` = `/Users/adamwieberg/bin/edge`
  - add `EnvironmentVariables` → `EDGE_HOME`
  - `WorkingDirectory` = `$EDGE_HOME`
- Modify: `Makefile`, `scripts/test-make.sh`

**Interfaces:**
- Produces: `board-install board-load board-unload board-restart board-status board-cutover board-rollback compare`.
- `board-cutover`:
  1. If the installed plist already points at `~/bin/edge` → print "already cut over", exit 0.
  2. Else back up `~/Library/LaunchAgents/com.edge.serve.plist` → `…plist.pre-v1`.
  3. Unload, install from the template, load.
  4. Poll `curl -fsS localhost:8085/api/version` for up to 15s and print it.
  5. On failure, run `board-rollback` automatically.
- `board-rollback`: refuses if `.pre-v1` is missing; else unload, restore, load, then confirm `curl -fsS
  localhost:8085/` answers.
- `compare OLD=<path> ARGS="…"`: runs `$(OLD) $(ARGS)` and `edge $(ARGS)`, then `diff -u`. It exits non-zero on
  any difference other than lines matching `edge_version|model_hash`.

- [ ] **Step 1:** Add `test-make.sh` cases (stub `launchctl`, `curl`, temp `LaunchAgents`):
  - cutover on a fresh install → backup made, new plist points at `~/bin/edge`
  - re-run → "already cut over"
  - rollback without a backup → error, live plist byte-identical
  - cutover with `curl` stubbed to fail → auto-rollback restores the backup

  Run → FAIL.
- [ ] **Step 2:** Implement. `make test-make` → PASS. Branch → PR → merge.

### Task 9: RUNBOOK and the cutover itself

**Files:**
- Create: `RUNBOOK.md`, sections in this order. Each is a list of `make` commands with a one-line expected result,
  no other prose steps:
  - **Cutover (one time)**
  - **Feature release**
  - **Model-refit release**
  - **Rollback**
  - **Board is down**
- Modify: `README.md` (point to `RUNBOOK.md` and `make help`)

- [ ] **Step 1:** Write the RUNBOOK. Cutover order:
  1. `make install-config EDGE_HOME=/Users/adamwieberg/adori/fantasy_sports/edge`
  2. `make release VERSION=1.0.0`
  3. `make doctor`
  4. `make board-cutover`
  5. `make compare OLD=/Users/adamwieberg/adori/fantasy_sports/edge/app/edgectl ARGS="hitrate -line 0.5 -side over -price 100 -values 1,1,0,1,0,1,1,0,1,1"`
  6. `make compare OLD=… ARGS="board report -week 12 -book bet365"`
  7. `make compare OLD=… ARGS="bet place -betlog /tmp/edge-cut.jsonl -ledger /tmp/edge-cut-ledger.jsonl -selection X -price 100 -stake 1 -book bet365 -bankroll cash -week 13 -predicted 0.5"`

     Its diff is limited to ids, times and the stamp keys. The compare filter must also ignore `"id"` and `"time"`
     for this case. Add that to Task 8's filter if it isn't there.
- [ ] **Step 2:** Operator (or the session, with each prompt approved) runs the cutover block in order.
  Expected:
  - `make doctor` all green;
  - `curl -s localhost:8085/api/version` shows `v1.0.0`;
  - all three compares are clean.
- [ ] **Step 3:** Commit RUNBOOK and README via PR. Then cut `make release-patch` only if a fix was needed
  during the cutover.

## Phase B — run in fantasy_sports

### Task 10: Fits write to `model/artifacts/`; `ship-model`

**Files:**
- Move: `edge/app/internal/scenario/artifacts/*.json` → `edge/model/artifacts/` (copy; `edge/app` is deleted in
  Task 11)
- Modify:
  - `edge/model/analysis/fit_residuals.py:55` → `ROOT / "model" / "artifacts" / "residuals.json"` (adjust to
    the module's `ROOT` meaning)
  - `edge/model/analysis/fit_conditionals.py:61` → the same folder, `conditionals.json`
  - Dependents (`fit_belief.py:36`, `fit_line_model.py:50`, `beliefpack.py:48`, `player.py:31`) follow
    automatically. Verify, don't edit.
- Modify: `edge/Makefile` (`ship-model EDGECTL=~/adori/edgectl [YES=1]`)

**Interfaces:**
- `ship-model`:
  1. Refuse if `git status --porcelain edge/model/artifacts` is non-empty.
  2. Refuse if `git merge-base --is-ancestor HEAD origin/main` fails.
  3. Copy the four JSONs.
  4. Write PROVENANCE (Task 6 format, `source fantasy_sports@$(git rev-parse HEAD)`, `path edge/model/artifacts`).
  5. Print the `shasum` diff against the previous PROVENANCE.

  It writes nothing else.

- [ ] **Step 1:** Run `python3 -c "import sys; sys.path.insert(0,'edge/model/analysis'); import fit_conditionals as F; print(F.ARTIFACT)"`.
  Expected: the path ends in `edge/model/artifacts/conditionals.json`. Run `python3 edge/model/analysis/player.py
  --help` → no error.
- [ ] **Step 2:** `make -C edge verify-model` runs without writing (`git status` clean afterwards).
- [ ] **Step 3:** `ship-model` refusal check: touch a JSON in `edge/model/artifacts`, run `make ship-model` →
  refuses. Revert, and it would copy (run with `EDGECTL=$(mktemp -d)/x` pre-created → files plus PROVENANCE
  appear).
- [ ] **Step 4:** Branch → PR → merge.

### Task 11: Repoint fantasy_sports at `edge`; retire `edge/app`

**Files:**
- Modify: `edge/Makefile`
  - every `./$(APP)/edgectl` / `cd $(APP) && ./edgectl` → `edge` (drop the `../` prefixes on `-file`, `-log` and
    the like; paths are now relative to `edge/`)
  - remove `build check test vet fmt fmt-check lint clean` forwarding (lines 36-46) and the board-* launchd targets
    (now in edgectl)
  - `power-table` → `cd $(EDGECTL) && go run ./cmd/powersim`, with `EDGECTL ?= $(HOME)/adori/edgectl`
  - add `edgectl-retire`: refuses unless `edge version` parses ≥ `v1.0.0` and `curl -fsS localhost:8085/api/version`
    answers; then `git switch -c chore/retire-edge-app origin/main`, `git rm -r edge/app`, commit,
    `gh pr create --fill`
- Modify: repo-root `Makefile` (remove `EDGE_DIR` from every forwarded target and the board-* delegations)
- Modify: `edge/beliefs/mechanical_forecast.py:39-69`
  - run `edge` (`shutil.which("edge")`, error if absent) with `cwd=edge/`, not `./edgectl` in `edge/app`
  - add `edge version` output to the forecast file's provenance field
- Modify:
  - `.claude/skills/urps/SKILL.md`
  - `.claude/skills/bet-logging/SKILL.md`
  - `edge/README.md`
  - the vault's `URPS-Prompt-v3.md` (`~/Documents/adori/Edge/`)

  In each, `edgectl`/`cd edge/app && ./edgectl` → `edge`.

- [ ] **Step 1:** `make -C edge help` lists no Go/board targets. `make -C edge demo` runs end-to-end on `edge`.
  `make -C edge board-report WEEK=12 BOOK=bet365` matches the pre-change output.
- [ ] **Step 2:** `python3 edge/beliefs/mechanical_forecast.py --help` (or its dry-run mode) finds `edge`.
- [ ] **Step 3:** `grep -rn "edge/app\|./edgectl" edge .claude Makefile` → only historical files
  (`week04.forecast.build.py`, `week10.forecast.build.py`, `docs/`).
- [ ] **Step 4:** Branch → PR → merge. Then the operator runs `make -C edge edgectl-retire` → PR → merge.

### Task 12: Standing-process memory

**Files:**
- Modify: memory `feature-work-branch-pr-merge-default.md`, plus a new memory `edgectl-release-flow.md`
  - edgectl lives at `~/adori/edgectl`.
  - Releases happen only through `make release-*`, and refits through `make ship-model` → PR → `make release-minor`.
  - The board runs the active release, and `RUNBOOK.md` is the source.
- Modify: `MEMORY.md` pointer.

- [ ] **Step 1:** Write and verify that `MEMORY.md` lists it.
