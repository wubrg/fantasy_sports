APP    := app
MODEL  := model
PY     := python3
DEMO_LOG := /tmp/edgectl-demo.jsonl

.PHONY: help build check test vet fmt fmt-check lint clean list \
	board board-check board-report \
	data data-status data-clean \
	roster roster-refresh lateround urps-scorecard \
	fit fit-residuals fit-conditionals fit-belief fit-line-model power-table verify-model lag targets-gate1 findings \
	demo demo-clean edgectl-split

# This is the working entry point for the edge app. It covers both halves:
# the Go module under app/ (which the ROOT Makefile also builds, alongside the
# other two modules) and the Python model pipeline under model/, which the root
# knows nothing about.
#
# The split is deliberate. Python fits; Go serves. The boundary is a committed
# JSON artifact read via go:embed, so edgectl has no runtime data dependency and
# a model refresh is a data change reviewed in a diff.

help: ## Show this help
	@echo "edge — wagering math and the frameworks it enforces"
	@echo
	@awk 'BEGIN {FS = ":.*?## "} /^[a-zA-Z0-9_.-]+:.*?## /{printf "  %-18s %s\n", $$1, $$2}' $(MAKEFILE_LIST)
	@echo
	@echo "  vet fmt fmt-check lint clean   also forwarded to app/"
	@echo
	@echo "Typical first run:"
	@echo "  make data     # ~500 MB of open NFL data, once"
	@echo "  make check    # Go tests"
	@echo "  make demo     # worked examples, no data needed"

## --- Go (delegated to app/; the root Makefile builds this too) ---

build: ## Build edgectl
	$(MAKE) -C $(APP) build

check: ## fmt-check + vet + test (the pre-commit bundle)
	$(MAKE) -C $(APP) check

test: ## Run go test ./...
	$(MAKE) -C $(APP) test

vet fmt fmt-check lint clean:
	$(MAKE) -C $(APP) $@

list: ## List available targets
	@awk 'BEGIN {FS = ":.*?## "} /^[a-zA-Z0-9_.-]+:.*?## /{printf "  %-26s %s\n", $$1, $$2}' $(MAKEFILE_LIST) | sort

## --- Line board ---

board: ## Scaffold the per-week line board from the schedule (never overwrites a price)
	@$(MAKE) -C $(APP) build
	@cd $(APP) && ./edgectl board scaffold

board-check: ## Parse every board cell and report the malformed ones
	@cd $(APP) && ./edgectl board validate

# WEEK and BOOK are the only knobs worth a Make variable; everything else
# (stake, shots, target) is a per-run decision and belongs on the command line.
board-report: ## Analyse one week: make board-report WEEK=1 [BOOK=consensus]
	@$(MAKE) -C $(APP) build
	@cd $(APP) && ./edgectl board report -week $(WEEK) -book $(or $(BOOK),consensus)

## --- macOS-only: the board as a launchd agent + tailscale serve ---
##
## `tailscale serve` is tailnet-only. This board carries your wagering
## positions and the prices you took; it must NEVER be `tailscale funnel`,
## which would publish all of it to the public internet.
##
## One-time setup (plist placeholders, path-mount caveats) follows the same
## shape as leagueweb and draftroom -- see league_home/README.md.

EDGE_PLIST := com.edge.serve.plist
EDGE_PLIST_DEST := $(HOME)/Library/LaunchAgents/$(EDGE_PLIST)

board-install: ## (macOS) Copy the board plist template into ~/Library/LaunchAgents
	cp $(APP)/com.edge.serve.plist.template $(EDGE_PLIST_DEST)
	@echo "$(EDGE_PLIST_DEST) copied. Paths are pre-filled for this checkout; edit if yours differs, then: make board-load"

board-load: ## (macOS) launchctl load the board launch agent
	launchctl load $(EDGE_PLIST_DEST)

board-unload: ## (macOS) launchctl unload the board launch agent
	launchctl unload $(EDGE_PLIST_DEST)

board-restart: board-unload board-load ## (macOS) unload then load the board launch agent

board-status: ## (macOS) Show whether the board launch agent is loaded
	launchctl list | grep com.edge.serve || echo "not loaded"

board-serve-mount: ## (macOS) Mount the line board at /edge via tailscale serve
	tailscale serve --bg --set-path=/edge localhost:8085

board-serve-unmount: ## (macOS) Remove the /edge tailscale serve mount
	tailscale serve --set-path=/edge off

board-serve-status: ## (macOS) Show current tailscale serve mappings
	tailscale serve status

## --- Data (open nflverse files; network, and it is large) ---

data: ## Fetch the nflverse cache (~500 MB, idempotent, gitignored)
	$(PY) $(MODEL)/ingest/nflverse.py

data-status: ## Show what is cached without fetching
	@$(PY) $(MODEL)/ingest/nflverse.py --dry-run

data-clean: ## Delete the cache (regenerable with `make data`)
	rm -rf $(MODEL)/data/raw

roster: ## Sleeper roster + injury status. make roster TEAM=GB [TEAM2=DET] [PLAYER=Parsons] [POSITION=CB] [FORCE=1]
	@cd $(MODEL)/ingest && $(PY) sleeper.py \
		$(if $(TEAM),--team $(TEAM)) $(if $(TEAM2),--team $(TEAM2)) \
		$(if $(PLAYER),--player "$(PLAYER)") $(if $(POSITION),--position $(POSITION)) \
		$(if $(FORCE),--force)

roster-refresh: ## Force a fresh Sleeper pull with no team/player filter
	@cd $(MODEL)/ingest && $(PY) sleeper.py --force

lateround: ## Late Round matchup-notes newsletter, cached for citation. make lateround WEEK=3 [SEASON=2026] [FORCE=1]
	@cd $(MODEL)/ingest && $(PY) lateround.py --week $(WEEK) $(if $(SEASON),--season $(SEASON)) $(if $(FORCE),--force)

## --- Model ---
##
## The fit targets REWRITE COMMITTED ARTIFACTS under
## app/internal/scenario/artifacts/. Run them deliberately, and read the diff:
## a refit changes what edgectl prices. Use verify-model to check the numbers
## without touching anything.

verify-model: ## Re-run both fits read-only and print calibration (writes nothing)
	@echo "== residuals: held-out calibration =="
	@$(PY) $(MODEL)/analysis/fit_residuals.py --validate-only
	@echo
	@echo "== conditionals: scenario separation =="
	@$(PY) $(MODEL)/analysis/fit_conditionals.py --report

fit: fit-residuals fit-conditionals fit-belief fit-line-model ## Regenerate ALL artifacts (rewrites committed files)

fit-residuals: ## Refit the game-line residual distribution
	$(PY) $(MODEL)/analysis/fit_residuals.py

fit-conditionals: ## Refit the pooled q/r grid
	$(PY) $(MODEL)/analysis/fit_conditionals.py

fit-belief: ## Refit P(scenario occurs) from team prior form -- the `s` half
	$(PY) $(MODEL)/analysis/fit_belief.py

fit-line-model: ## Refit the line-only reference -- P(scenario) from total+spread, the belief probe's honest null
	$(PY) $(MODEL)/analysis/fit_line_model.py

power-table: ## Regenerate the belief-probe power table with the shipped calib (writes nothing; paste into the plan)
	cd app && go run ./cmd/powersim

# A backtest must score an ARTIFACT, not a reconstruction of one: a measurement
# that rebuilds the grid in memory cannot see anything the serialisation does,
# which is how a one-decimal rounding survived every calibration check here.
# So this fits a real grid through 2024 into a scratch file, then reads it.
BACKTEST_DIR := /tmp/edge-backtest

backtest: ## Score the tool on a season it never saw (slow: fits a 2009-2024 grid first)
	@mkdir -p $(BACKTEST_DIR)
	$(PY) $(MODEL)/analysis/fit_conditionals.py --through 2024 --out $(BACKTEST_DIR)/grid.json
	$(PY) $(MODEL)/analysis/fit_belief.py --through 2024 --out $(BACKTEST_DIR)/belief.json
	@cd $(MODEL)/analysis && $(PY) backtest.py --grid $(BACKTEST_DIR)/grid.json \
		--belief $(BACKTEST_DIR)/belief.json --from 2025

backtest-tails: ## What a tail costs to chase, and whether the belief model can pay it
	@cd $(MODEL)/analysis && $(PY) backtest.py --grid $(BACKTEST_DIR)/grid.json \
		--belief $(BACKTEST_DIR)/belief.json --from 2025 --tails

## --- Belief probe (see docs/plans/prompt-then-validate.md) ---

BELIEF_DIR := beliefs

belief-pack: ## What a forecaster is shown. make belief-pack SEASON=2026 WEEK=1
	@cd $(MODEL)/analysis && $(PY) beliefpack.py pack \
		--season $(SEASON) --week $(WEEK) --out-dir ../../$(BELIEF_DIR)/$(SEASON)

belief-outcomes: ## Did each scenario occur? make belief-outcomes SEASON=2025 WEEK=5
	@cd $(MODEL)/analysis && $(PY) beliefpack.py outcomes \
		--season $(SEASON) --week $(WEEK) \
		--out ../../$(BELIEF_DIR)/$(SEASON)/week$(shell printf %02d $(WEEK)).outcomes.json

belief-ingest: ## Ingest a week's forecasts. make belief-ingest SEASON=2026 WEEK=1 FILE=...
	@cd $(APP) && ./edgectl beliefs ingest -file ../$(FILE) \
		-pack ../$(BELIEF_DIR)/$(SEASON)/week$(shell printf %02d $(WEEK)).input.json \
		-log ../$(BELIEF_DIR)/log.jsonl

belief-settle: ## Settle a week from its outcome pack. make belief-settle SEASON=2026 WEEK=1
	@cd $(APP) && ./edgectl beliefs settle \
		-outcomes ../$(BELIEF_DIR)/$(SEASON)/week$(shell printf %02d $(WEEK)).outcomes.json \
		-log ../$(BELIEF_DIR)/log.jsonl

urps-scorecard: ## Grade the URPS reports' wagers vs the box score; write the vault scorecard. make urps-scorecard WEEKS=7-10 [WRITEBACK=1]
	@cd $(MODEL)/analysis && $(PY) urps_scorecard.py --weeks $(WEEKS) $(if $(WRITEBACK),--writeback)

belief-score: ## Score every recorded belief
	@cd $(APP) && ./edgectl beliefs score -log ../$(BELIEF_DIR)/log.jsonl

backtest-oracle: ## The ceiling: what a PERFECT belief would earn, to bound the rest
	@cd $(MODEL)/analysis && $(PY) backtest.py --grid $(BACKTEST_DIR)/grid.json \
		--belief $(BACKTEST_DIR)/belief.json --from 2025 --tails --oracle

backtest-slate: ## The same, restricted to the January 2026 slate
	@cd $(MODEL)/analysis && $(PY) backtest.py --grid $(BACKTEST_DIR)/grid.json \
		--belief $(BACKTEST_DIR)/belief.json --from 2025 --since 2026-01-01

lag: ## Run the utilization-lag test (~10s)
	$(PY) $(MODEL)/analysis/utilization_lag.py

targets-gate1: ## Go/no-go: is targets/pass-attempts fittable as an outcome? (FINDINGS.md 19; ~10s)
	$(PY) $(MODEL)/analysis/targets_gate1.py

compare-oos: ## Reproduce the rejected magnitude-aware out-of-sample table (FINDINGS.md 4)
	@cd $(MODEL)/analysis && $(PY) validate.py --compare-oos

calibration: ## Stratified calibration error, by posted total and by own baseline (FINDINGS.md 11)
	@cd $(MODEL)/analysis && $(PY) calibration.py --strata

calibration-search: ## The full axis-set search behind FINDINGS.md 11 (slow)
	@cd $(MODEL)/analysis && $(PY) calibration.py

constants: ## What MIN_CELL and OOS_SPLIT buy at each setting (FINDINGS.md 13)
	@cd $(MODEL)/analysis && $(PY) validate.py --sweep

recheck: ## Re-run the two checks that went stale (FINDINGS.md 6 and 8; slow)
	@cd $(MODEL)/analysis && $(PY) recheck.py

permutation: ## Permutation null for the per-site gate, FINDINGS.md 12 (VERY slow, ~30 min)
	@cd $(MODEL)/analysis && $(PY) permutation.py

findings: verify-model lag compare-oos calibration constants recheck ## Reproduce every measured claim in model/FINDINGS.md

## --- Examples ---

demo: build demo-clean ## Walk through every command with real numbers
	@./$(APP)/edgectl card bonus
	@echo
	@echo "================================================================"
	@echo " A player's game log, and what price it can support"
	@echo "================================================================"
	@./$(APP)/edgectl hitrate -label "Player A — receiving yards" \
		-line 52.5 -side over \
		-values "61,58,55,72,39,58,44,66,71,49,63,57,80,41,54,68,45" \
		-price -110
	@echo
	@echo "================================================================"
	@echo " The same wager as a belief, priced off the game line"
	@echo "================================================================"
	@./$(APP)/edgectl scenario -name shootout -total 49 -threshold 50 \
		-belief 0.55 -baseline 55 -trend 0.07 -line 52.5 \
		-price 100 -stake 3 -label "Player A over 52.5 rec yds" -log $(DEMO_LOG)
	@echo
	@echo "================================================================"
	@echo " An alternate-line ladder: which rung needs the smallest leap"
	@echo "================================================================"
	@echo " -rungs takes YOUR conditionals, not the grid's. The q and r below"
	@echo " are the fitted values for this cell at each line, so the demo shows"
	@echo " what the tool measures rather than a number chosen to look good."
	@echo ""
	@echo " Every rung comes back beyond-your-read, and that is the honest"
	@echo " result: the grid pools every player in the band, so a line set at"
	@echo " one player's own median sits above the cohort's. See"
	@echo " docs/reviews/2026-08-23-adversarial.md, finding C3."
	@./$(APP)/edgectl scenario -name shootout -total 49 -threshold 50 -belief 0.55 \
		-bankroll bonus -stake 10 \
		-rungs "52.5:-110:0.550:0.435,75.5:145:0.342:0.226,100.5:450:0.192:0.090"
	@echo
	@echo "================================================================"
	@echo " Settle it, then score your calibration"
	@echo "================================================================"
	@id=$$(./$(APP)/edgectl log list -file $(DEMO_LOG) | awk 'NR>2 && NF{print $$1; exit}'); \
		./$(APP)/edgectl log settle -file $(DEMO_LOG) -id "$$id" -result won -note "cleared by 12"
	@./$(APP)/edgectl log score -file $(DEMO_LOG)
	@echo
	@echo "demo log: $(DEMO_LOG)   (make demo-clean to remove)"

demo-clean: ## Remove the demo bet log
	@rm -f $(DEMO_LOG)

## --- edgectl repo (docs/superpowers/specs/2026-12-02-edgectl-own-repo-design.md) ---
##
## One-time and optional: copies app/ and its full history into its own repo.
## Nothing here runs unless you call it, and it never changes this checkout's files.

EDGECTL ?= $(HOME)/waltr-home/github/edgectl
SPLIT_BRANCH := edgectl-split

edgectl-split: ## Copy app/ + history into an EMPTY repo. make edgectl-split EDGECTL=~/waltr-home/github/edgectl [YES=1]
	@test -d "$(EDGECTL)/.git" || { echo "edgectl-split: $(EDGECTL) is not a git repo (git init it first)"; exit 1; }
	@if git -C "$(EDGECTL)" rev-parse -q --verify HEAD >/dev/null 2>&1; then \
		echo "edgectl-split: $(EDGECTL) already has commits; refusing (the split only seeds an empty repo)"; exit 1; fi
	@git fetch -q origin main
	@src=$$(git rev-parse origin/main); \
	echo "edgectl-split will:"; \
	echo "  1. split edge/app from origin/main ($$src) into branch $(SPLIT_BRANCH)"; \
	echo "  2. fetch it into $(EDGECTL) as main (fetch, not push: main may be checked out there)"; \
	echo "  3. remove the temporary local $(SPLIT_BRANCH) branch"; \
	if [ "$(YES)" != "1" ]; then printf "Proceed? [y/N] "; read a; [ "$$a" = y ] || [ "$$a" = Y ] || { echo aborted; exit 1; }; fi; \
	cd "$$(git rev-parse --show-toplevel)" && \
	{ git branch -D $(SPLIT_BRANCH) >/dev/null 2>&1 || true; } && \
	git subtree split -q --prefix=edge/app origin/main -b $(SPLIT_BRANCH) && \
	git -C "$(EDGECTL)" fetch -q "$$(git rev-parse --show-toplevel)" $(SPLIT_BRANCH) && \
	git -C "$(EDGECTL)" checkout -q -B main FETCH_HEAD && \
	split=$$(git rev-parse $(SPLIT_BRANCH)) && \
	git branch -q -D $(SPLIT_BRANCH) && \
	echo "split commit  $$split" && \
	echo "source        fantasy_sports@$$src   <- the initial PROVENANCE source (plan Task 6)"

## --- Model -> edgectl (RUNBOOK.md "Model-refit release" in the edgectl repo) ---
##
## The fits write edge/model/artifacts/. edgectl embeds a COPY of them, with a
## PROVENANCE file naming the fantasy_sports commit they came from; its build
## refuses artifacts that do not match it. Ship only what main has: a refit is
## reviewed in a PR here first.

ARTIFACTS     := model/artifacts
ARTIFACT_SET  := belief.json conditionals.json line_model.json residuals.json
EDGECTL_ART    = $(EDGECTL)/internal/scenario/artifacts

ship-model: ## Copy the fitted artifacts + PROVENANCE into the edgectl repo. make ship-model [EDGECTL=...] [YES=1]
	@test -d "$(EDGECTL_ART)" || { echo "ship-model: $(EDGECTL_ART) not found (EDGECTL=$(EDGECTL))"; exit 1; }
	@test -z "$$(git status --porcelain -- $(ARTIFACTS))" || { echo "ship-model: $(ARTIFACTS) has uncommitted changes; commit them via PR first"; exit 1; }
	@git fetch -q origin main && git merge-base --is-ancestor HEAD origin/main || \
		{ echo "ship-model: HEAD is not on origin/main; merge the refit PR first"; exit 1; }
	@src=$$(git rev-parse HEAD); \
	echo "ship-model will copy $(ARTIFACT_SET) from fantasy_sports@$$src"; \
	echo "  into $(EDGECTL_ART) and rewrite its PROVENANCE"; \
	if [ "$(YES)" != "1" ]; then printf "Proceed? [y/N] "; read a; [ "$$a" = y ] || [ "$$a" = Y ] || { echo aborted; exit 1; }; fi; \
	old=$$(mktemp); cp "$(EDGECTL_ART)/PROVENANCE" "$$old" 2>/dev/null || : > "$$old"; \
	for f in $(ARTIFACT_SET); do cp "$(ARTIFACTS)/$$f" "$(EDGECTL_ART)/$$f"; done; \
	{ echo "source fantasy_sports@$$src"; echo "path edge/$(ARTIFACTS)"; \
	  (cd "$(EDGECTL_ART)" && sha256sum $(ARTIFACT_SET) | awk '{print "sha256 "$$1"  "$$2}'); } > "$(EDGECTL_ART)/PROVENANCE"; \
	echo "PROVENANCE diff:"; diff "$$old" "$(EDGECTL_ART)/PROVENANCE" && echo "  (artifacts unchanged)"; rm -f "$$old"; \
	echo "next, in $(EDGECTL): make ship-model-check, then make pr / make merge / make release-minor"
