---
name: price-week
description: Price an NFL week's player props for the URPS reports with edge, shortlist candidates, build ladders and frontmatter, and log the projections before kickoff. Use when the user asks to prep, price or run a week's reports (or one game's, such as the TNF report), or to log a week's projections.
---

# Price a week's reports

The procedure is `edge/docs/operations.md`, "Pricing the week's reports". Follow it; this is the checklist.

1. **Inputs first.** The week's belief forecast is merged (`beliefs/<season>/weekNN.forecast.json`), and a
   DraftKings snapshot with the O/U pull is saved under `props/<season>/`. If the user has re-pulled O/U, save
   a new snapshot before pricing: `log` refuses results priced on an older one.
2. **Work in a worktree** off `origin/main`, on a branch like `edge/weekNN-<game>-projections`. Link
   `edge/model/data/raw` to the main checkout's; remove that link before committing (it is not ignored).
3. **Price:** `python3 model/analysis/urps_week.py price --week N [--games A_B,…]` from `edge/`. Read the
   status counts per game; a game with no DraftKings match or nearly all rows refused needs a look.
4. **Read it:** `shortlist`, then `hitrate`, `ranks` and `ladders` for the game being written. Distrust props
   resting on base rates, role mismatches (a backup's baseline against a starter-sized line) and thin logs.
   Check inactives and the book's own prices before recommending anything.
5. **Report:** write it to the vault per `URPS-Prompt-v3.md`; `frontmatter` gives the YAML `wagers:` and
   `ladders:` rows. Validate the YAML parses.
6. **Legs for the SGP slip:** `legs --week N` writes `beliefs/<season>/weekN.legs.json` from every priced game.
   Re-run it after any re-price; it goes in the same commit as the projections.
7. **Log before kickoff:** `log --week N --games A_B --dry-run`, then for real. Commit
   `beliefs/projections.jsonl` and the legs file, open a PR and **ask** before merging. It must be on main before kickoff to
   count. If the board reads the user's own branch, offer to merge main into it afterwards.
