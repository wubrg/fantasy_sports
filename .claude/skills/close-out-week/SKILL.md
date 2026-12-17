---
name: close-out-week
description: Close out an NFL week in edge. Refresh stats, settle the week's beliefs and projections, score projections against the market, and write actuals into the vault scorecard and reports. Use when the user asks to close out, settle or score a week once Monday night is final.
---

# Close out a week

The procedure is `edge/docs/operations.md`, "Closing out a week". Follow it; this is the checklist.

1. **Check the week is over.** The last game is final, and the week's wagers are logged and settled (skill
   `log-settled-wagers`).
2. **Work in a worktree** on a branch named `closeout/weekNN`, created from `origin/main`. The main checkout may
   be on the user's own branch with uncommitted work; leave it alone.
3. **Refresh stats:** `python3 model/ingest/nflverse.py --seasons <season> --force` from `edge/`. Confirm the
   newest week in `model/data/raw/stats_player_week_<season>.csv` includes Monday night.
4. **Settle beliefs** (`beliefpack.py outcomes`, then `edge beliefs settle`). No row for the week should stay
   pending.
5. **Settle projections** (`projections_outcomes.py`, then `edge projections settle`). Look at the voids: each
   one should be a player who didn't play.
6. **Score:** `edge projections score -log beliefs/projections.jsonl`. Its four-way table (market line, player
   median, baseline, cohort median) is the main read; see operations.md for what each comparison asks and the
   two caveats (scenario-conditional medians; ladder rungs as the market line). Report, per outcome, our error against
   the market's and how often we were closer. Add calibration by bucket and any bias that repeats from earlier
   weeks.
7. **Vault:** copy the week's folder and `URPS-Scorecard-<season>.md` to
   `~/waltr-home/edge-ledger-backups/vault-before-wNN-closeout/`. Then run
   `python3 model/analysis/urps_scorecard.py --weeks 7-N --writeback`.
8. **Commit** `beliefs/log.jsonl`, `beliefs/projections.jsonl` and the two new `beliefs/<season>/weekNN.*.json`
   files. Open a PR, and **ask** before merging.

Caveats to repeat in the report:
- A projection settled `won` means measured.
- Rows overlap across scenarios, so treat the error figures as a trend.
- The scorecard's "Placed?" column is unreliable.
