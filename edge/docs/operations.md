# Operations: running edge on waltr

Where everything lives and the routine each week follows. The walkthroughs in `campaigns/` explain
the method; this page is the procedure. Code changes go to [wubrg/edgectl](https://github.com/wubrg/edgectl)
(its RUNBOOK covers releases), never here.

## Where things live

| What | Where | Notes |
|---|---|---|
| `edge` binary | `~/bin/edge` → `~/.local/share/edge/current` | `~/bin/edgectl` is the same link. `edge version` names the release. |
| Edge home (board, props, beliefs, nflverse cache) | this `edge/` folder | `home:` in `~/.config/edge/config.yaml` |
| Sportsbook captures (`.har`) | `/srv/apps/edge/ingest` | `ingest:` in the config |
| Bankroll and betlog | `/srv/apps/edge/home/bankroll.jsonl`, `fanatics-bonus.jsonl` | `ledger:` in the config (edge ≥ v1.1.0). Private money records: never in a repo. |
| Line board | k3s deployment `apps/edge`, served at `/edge` on the tailnet | Runs the active release. Its saves land here as uncommitted `moneylines/weekNN.yaml` changes. |
| Weekly reports (URPS) | Obsidian vault `Edge/Week N <season>/` | Not a git repo: back it up before a script writes to it. |
| Ledger and vault backups | `~/waltr-home/edge-ledger-backups/` | One copy per destructive step, named for the step. |

`make doctor` in edgectl checks all of it. The config is written by `make install-config EDGE_HOME=…
EDGE_INGEST=… EDGE_LEDGER=…` in edgectl.

## The week

1. **Board and prices.** Board saves show up here as changes to `moneylines/weekNN.yaml`; commit them on a
   branch and merge by PR. Captures go to `/srv/apps/edge/ingest`; check there before pricing.
   The ordinary DraftKings capture (`dk_weekNN.har`, the NFL page) has the ladders but not the over/under
   props. For those, use **copy DK O/U pull** on the board's slate · props (or `edge board dk-ou -week N`),
   paste the script into the console of your signed-in DraftKings tab, and move the `dk_weekNN-ou.har` it
   saves after about a minute into the ingest folder. It takes the game ids from the ordinary capture, so
   save that first; run it again closer to the games to pick up lines posted or moved late.
2. **Price and pick.** See [Pricing the week's reports](#pricing-the-weeks-reports): `urps_week.py` prices
   every prop on the menu, shortlists candidates and logs the projections to `beliefs/projections.jsonl` so
   they get scored. For one prop by hand, `python3 model/analysis/player.py …` prints the `edge scenario`
   command to run.
3. **Bets placed from the board** are logged and debited as they are placed.
4. **Bets placed at a book directly** are logged after they settle, from the book's settled page. See
   [Logging settled wagers](#logging-settled-wagers).
5. **Reconcile** each book: `edge ledger balances` against the balance the book shows. A difference with no
   missing wager behind it is recorded as a `grant` (or `withdraw`) whose note starts
   `RECONCILIATION TRUE-UP` and says it is not bet P&L. Ask before writing one.
6. **Close out the week** once Monday night is final. See [Closing out a week](#closing-out-a-week).

## Pricing the week's reports

`model/analysis/urps_week.py` drives player.py and `edge scenario` for every player prop on each game's
DraftKings menu (ladder rungs, both sides of each O/U, anytime TD) under every scenario, and the report steps
around it. It finds the week's inputs itself: the newest `props/<season>/weekNN-slate-*.json`, and
`beliefs/<season>/weekNN.forecast.json` and `.input.json`. Its work files go to
`~/.cache/edge/urps/<season>-wNN/`, outside the repo. A game is `AWAY_HOME` (`SF_LAC`) or its game id; leave
`--games` off for the whole week. Run it from `edge/`.

Before it: the belief forecast is merged, and the week's DraftKings snapshot (with the O/U pull) is saved
under `props/`. In a worktree, link `model/data/raw` to the main checkout's (the nflverse cache is
gitignored); the tool stops and says so if it is missing.

```sh
U=model/analysis/urps_week.py
python3 $U price --week N                        # whole slate, ~30s a game
python3 $U shortlist --week N                    # positive in every priced scenario, with hit rates
python3 $U hitrate --week N --game SF_LAC 'David Njoku|receptions|2.5|under'
python3 $U ranks --week N --game SF_LAC          # Method P pass/run EPA, success, explosive ranks
python3 $U ladders --week N --game SF_LAC        # each team's lead players; --pick 'Name:outcome' to choose
python3 $U frontmatter --week N --game SF_LAC --recommend 'David Njoku|receptions|under|2.5' > rows.yaml
python3 $U legs --week N                          # grid inputs for the board's SGP slip
python3 $U log --week N --games SF_LAC --dry-run # then without --dry-run, and commit before kickoff
```

What it decides, so a report doesn't have to:
- **Beliefs.** The forecast's belief for the scenario. Where the forecast abstained, shootout and
  blowout_loss price at the market's own s (URPS-Prompt-v3), and pass_heavy and efficient_offense at the
  base rate. Each row says which (`belief_source`); `shortlist` drops props resting only on base rates.
- **Spread.** `-spread` is the player's own team's spread, favourite negative.
- **Names.** Projections are labelled with player.py's nflverse name ("Deebo Samuel Sr."), which close-out
  matches on.
- **Legs.** `legs` writes `beliefs/<season>/weekN.legs.json`: per game, player and stat, the grid inputs behind
  each scenario (baseline, trend, posted total, the scenario's basis and threshold) and the belief priced. The
  board's SGP slip reads it to price any line and side a book offers, and to price legs that share a scenario
  together. It isn't scored, so it can be rewritten; re-run it after each re-price and commit it with the
  projections. Pairs the grid refuses in every scenario are left out, and the slip treats them as no read.
- **Logging.** Overs only, as every week has. `log` refuses a game that has kicked off or that was priced on
  an older snapshot than the newest (re-price after an O/U re-pull), and skips projections already in the log
  (same week, player, stat, scenario, line and side), so re-pricing and logging again never double-counts.

Log each game once, at its final pass before kickoff; the TNF game usually goes first on its own. Reading the
results into a report (scheme, inactives, the SGPs and the recommendation) is still judgment: the spec is
`URPS-Prompt-v3.md` in the vault, and the reports go in the vault's `Week NN <season>/` folder.

## Logging settled wagers

The book's settled page is saved ("Web page, complete") into the week's vault folder, e.g.
`Week 14 2026/bet365week14-pt1.html`.

1. **Read the page.** `python3 -I model/analysis/book_page_text.py "<page>.html"` prints the visible text of the
   page and of every frame saved with it. bet365's default view keeps the bets in a frame
   (`<page>_files/a_data/a_*.html`) with placement times; its alternate view and Caesars keep them in the main
   page. Take from each bet: selection and legs, price, stake, whether it was a **bonus bet**, any profit
   boost, placement time, result and return.
2. **Price each slip as it stood when placed.** Write the slips as JSON and run
   `python3 model/analysis/slip_predict.py --season S --week N --snapshot props/S/weekNN-slate-<latest before
   the bet>.json slips.json`. Each leg comes from our projection where one was logged, else the DraftKings
   capture (de-vigged, raw, or interpolated between ladder rungs); the slip is the product of its legs,
   independence assumed. A slip with an unpriced leg falls back to its own implied price, and the narrative
   says so.
3. **Back up** both ledger files to `~/waltr-home/edge-ledger-backups/` (`<file>.before-<step>.jsonl`).
4. **Log and settle**, at the real times:

   ```
   edge bet place -at "2026-12-13 11:12" -book bet365 -bankroll cash|bonus -week N \
     -selection "…" -price P -stake S -predicted 0.17 -legs "leg:price,leg:price" -narrative "…"
   edge bet settle -id <id> -at "<game end>" -result won|lost|push|void \
     -returns R -returns-asset cash -book bet365 -note "…"
   ```

   - `-returns` is what the book paid back: stake plus profit for cash, profit only for a bonus bet.
   - Book times are Central. Where a page shows no placement time, use kickoff and say so in the narrative;
     settle at kickoff + 3h20m of the bet's last game and say that too.
   - A wager whose money a reconciliation already absorbed is logged with `-record-only`: it is scored, and the
     bankroll does not move.
   - Leg selections may not contain `:` or `,`.
5. **Check:** `edge ledger balances` matches the book (cash and bonus separately), and no betlog entry for the
   week is still open.

## Closing out a week

Run in a worktree of this repo on a branch, then merge by PR. `N` is the week, `NN` zero-padded.

```
python3 model/ingest/nflverse.py --seasons 2026 --force          # stats through Monday night
python3 model/analysis/beliefpack.py outcomes --season 2026 --week N --out beliefs/2026/weekNN.outcomes.json
edge beliefs settle -log beliefs/log.jsonl -outcomes beliefs/2026/weekNN.outcomes.json
python3 model/analysis/projections_outcomes.py --season 2026 --week N --projections beliefs/projections.jsonl \
  > beliefs/2026/weekNN.projections-outcomes.json
edge projections settle -log beliefs/projections.jsonl -outcomes beliefs/2026/weekNN.projections-outcomes.json
edge projections score -log beliefs/projections.jsonl
python3 model/analysis/urps_scorecard.py --weeks 7-N --writeback  # back up the vault first
```

- `projections score` grades four point estimates on the same settled rows: the market's line, the **player
  median** (the grid's forecast for him: its ratio median times his baseline), his plain **baseline** (the naive
  forecast), and the **cohort median** (the typical game of every player in his cell). Player median against
  the market asks whether we beat the book; player median against baseline asks whether the grid adds
  anything to his own average; cohort against player shows what the cell's composition does. Rows logged
  before edge v1.10 carry the player median as an `annotate` entry from `edge projections backfill`.
- Read it with two caveats. Both medians are the *scenario-occurred* cell's, so in games where the scenario
  didn't happen they are biased by design (passing yards under shootout/pass_heavy run high). And each row's
  "market line" is the line it priced, ladder rungs included, so the market's error is inflated by rungs far
  from the middle.
- A projection settled `won` means *measured*, not that a bet won.
- A projection voided for want of a stat row is a player who did not play; check the voids are real inactives.
- The scorecard's "Placed?" column matches by player and stat only, so it can credit a parlay leg or a player
  who sat. Real results are the betlog's.

## Ground rules

- **This repo is public.** Never commit an email address or phone number, in data or docs. Commit as
  `wubrg@users.noreply.github.com` (set per repo).
- **Ask before** writing a reconciliation entry, merging a PR or releasing edgectl.
- **Back up before** any step that rewrites the ledger, the betlog or the vault.
