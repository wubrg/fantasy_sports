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
2. **Price and pick.** `edge board props-report -week N`, `python3 model/analysis/player.py …` (it prints the
   `edge scenario` command to run). Log what you project to `beliefs/projections.jsonl` so it gets scored.
3. **Bets placed from the board** are logged and debited as they are placed.
4. **Bets placed at a book directly** are logged after they settle, from the book's settled page. See
   [Logging settled wagers](#logging-settled-wagers).
5. **Reconcile** each book: `edge ledger balances` against the balance the book shows. A difference with no
   missing wager behind it is recorded as a `grant` (or `withdraw`) whose note starts
   `RECONCILIATION TRUE-UP` and says it is not bet P&L. Ask before writing one.
6. **Close out the week** once Monday night is final. See [Closing out a week](#closing-out-a-week).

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

- A projection settled `won` means *measured*, not that a bet won.
- A projection voided for want of a stat row is a player who did not play; check the voids are real inactives.
- The scorecard's "Placed?" column matches by player and stat only, so it can credit a parlay leg or a player
  who sat. Real results are the betlog's.

## Ground rules

- **This repo is public.** Never commit an email address or phone number, in data or docs. Commit as
  `wubrg@users.noreply.github.com` (set per repo).
- **Ask before** writing a reconciliation entry, merging a PR or releasing edgectl.
- **Back up before** any step that rewrites the ledger, the betlog or the vault.
