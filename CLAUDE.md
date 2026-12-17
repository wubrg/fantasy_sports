# fantasy_sports

**This repo is public.** Never commit an email address or phone number, in code, data or docs; a core test
fails on `@` in `league_members.md`. Commit as `wubrg@users.noreply.github.com`, which is set in this repo's
git config.

Work on a branch and merge by PR. The main checkout is often on the user's own branch with uncommitted work,
so use a worktree. Ask before merging.

## edge (`edge/`)

- edge's code lives in `~/waltr-home/github/edgectl` (released as `~/bin/edge`). This folder is its data: the
  board, props, beliefs and the model fit. Never build Go code here.
- `edge/docs/operations.md` says where everything lives on waltr and gives the weekly procedures.
- Skills: `price-week` covers pricing a week's props for the URPS reports and logging the projections
  (`model/analysis/urps_week.py`). `log-settled-wagers` covers a book's settled page, through to reconciling
  the bankroll. `close-out-week` covers settling and scoring a finished week.
- The bankroll and betlog are in `/srv/apps/edge/home`, and the reports are in the Obsidian vault. Neither is
  in git. Back them up before any step that rewrites them.
