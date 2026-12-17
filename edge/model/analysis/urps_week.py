"""Price a week's player props for the URPS reports, and the report steps around it.

Every number comes from the tools (player.py, `edge scenario`, `edge hitrate`, `edge ladder`); this only
drives them and collects what they print. Everything is found from --week: the newest DraftKings slate
snapshot `props/<season>/weekNN-slate-*.json`, the forecast `beliefs/<season>/weekNN.forecast.json` and the
belief pack `beliefs/<season>/weekNN.input.json`. Results go to a work folder outside the repo
(default ~/.cache/edge/urps/<season>-wNN), one `<game>.json` and `<game>.jsonl` per game.

  price      price every prop on each game's DraftKings menu under every scenario the grid can price
  shortlist  each game's props that are positive in every priced scenario, with their hit rate
  hitrate    one prop's hit rate and per-scenario rows
  ladders    free-roll ladders for a game's main players
  ranks      Method P pass/run EPA, success and explosive ranks for two teams
  frontmatter the report's YAML `wagers:` and `ladders:` rows for a game
  log        append a game's projection rows to beliefs/projections.jsonl (before its kickoff)

A game is named by its game id (2026_15_SF_LAC) or just AWAY_HOME (SF_LAC). Run from anywhere; paths resolve
from this file's checkout, so a worktree prices with its own data.
"""
import argparse
import collections
import concurrent.futures as cf
import csv
import datetime as dt
import gzip
import json
import os
import re
import subprocess
import sys
from pathlib import Path

EDGE = Path(__file__).resolve().parents[2]
PLAYER_PY = EDGE / "model" / "analysis" / "player.py"
SCENARIOS = ["shootout", "blowout_loss", "pass_heavy", "efficient_offense"]
STAT = {"Passing Yards": "passing_yards", "Passing Touchdowns": "passing_tds", "Rushing Yards": "rushing_yards",
        "Receiving Yards": "receiving_yards", "Receptions": "receptions"}
MARKET = {v: k for k, v in STAT.items()}
# DraftKings names two-team cities by a short prefix instead of the abbreviation.
DK_PREFIX = {"NYJ": "NY Jets", "NYG": "NY Giants", "LA": "LA Rams", "LAC": "LA Chargers"}


def die(msg):
    sys.exit(f"urps_week: {msg}")


# ---- the week's inputs ---------------------------------------------------------------------------------------

class Week:
    def __init__(self, week, season, snapshot=None, workdir=None):
        self.week, self.season = week, season
        bdir = EDGE / "beliefs" / str(season)
        self.forecast_path = bdir / f"week{week}.forecast.json"
        self.pack_path = bdir / f"week{week}.input.json"
        for p in (self.forecast_path, self.pack_path):
            if not p.exists():
                die(f"{p} is missing: build the week's belief pack and forecast first (operations.md)")
        stats = EDGE / "model" / "data" / "raw" / f"stats_player_week_{season}.csv"
        if not stats.exists():
            die(f"{stats} is missing. It is the gitignored nflverse cache: run `make data` in edge/, or in a "
                f"worktree link model/data/raw to the main checkout's")
        if snapshot:
            self.snapshot_path = Path(snapshot).resolve()
        else:
            snaps = sorted((EDGE / "props" / str(season)).glob(f"week{week}-slate-[0-9]*.json"))
            if not snaps:
                die(f"no props/{season}/week{week}-slate-*.json: save the week's DraftKings snapshot first")
            self.snapshot_path = snaps[-1]
        base = Path(os.environ.get("XDG_CACHE_HOME", Path.home() / ".cache"))
        self.dir = Path(workdir).resolve() if workdir else base / "edge" / "urps" / f"{season}-w{week:02d}"
        self.pack = json.load(open(self.pack_path))
        if self.pack.get("week") != week:
            die(f"{self.pack_path} is for week {self.pack.get('week')}, not {week}")
        self.games = sorted(self.pack["games"], key=lambda g: g["kickoff"])
        self._snap = None

    @property
    def snap(self):
        if self._snap is None:
            self._snap = json.load(open(self.snapshot_path))
        return self._snap

    def game(self, name):
        """The pack game for a game id or AWAY_HOME."""
        n = name.upper()
        for g in self.games:
            if n in (g["game_id"].upper(), f"{g['away']}_{g['home']}"):
                return g
        die(f"no week {self.week} game {name!r}; games: {', '.join(g['away'] + '_' + g['home'] for g in self.games)}")

    def select(self, names):
        return [self.game(n) for n in names] if names else list(self.games)

    def dk_name(self, g):
        """The snapshot's name for a game ("SF 49ers @ LA Chargers")."""
        def side(name, team):
            return name.startswith(DK_PREFIX[team]) if team in DK_PREFIX else name.startswith(team + " ")
        names = {r["game"] for r in self.snap if r.get("game")}
        hit = [n for n in names if " @ " in n and side(n.split(" @ ")[0], g["away"]) and side(n.split(" @ ")[1], g["home"])]
        return hit[0] if len(hit) == 1 else None

    def slug(self, g):
        return f"{g['away']}_{g['home']}".lower()

    def out(self, g, ext):
        return self.dir / f"{self.slug(g)}.{ext}"

    def results(self, g):
        p = self.out(g, "json")
        if not p.exists():
            die(f"{p} is missing: run `urps_week.py price --week {self.week} --games {g['away']}_{g['home']}` first")
        return json.load(open(p))


def run_edge(argv):
    p = subprocess.run(["edge"] + argv, capture_output=True, text=True, cwd=EDGE)
    return p.returncode, p.stdout + p.stderr


# ---- price ---------------------------------------------------------------------------------------------------

def menu(rows, game):
    """{(player, outcome): [{line, side, price, kind}]}: ladder rungs, O/U lines (both sides) and anytime TD."""
    out = {}
    for r in rows:
        if r.get("game") != game:
            continue
        m, sel, price = r["market"], r["selection"], r["american"]
        if m == "Anytime TD Scorer":
            out.setdefault((sel, "anytime_td"), []).append({"line": 0.5, "side": "over", "price": price, "kind": "atd"})
            continue
        ou = m.endswith(" O/U")
        base = m[:-4] if ou else m
        if "Rushing + Receiving" in base:
            continue  # a combo the grid does not price
        for label, outcome in STAT.items():
            if base.endswith(" " + label):
                player = base[: -len(label) - 1]
                break
        else:
            continue
        if ou:
            side = "over" if sel.endswith(" Over") else "under" if sel.endswith(" Under") else None
            if side and r.get("line") is not None:
                out.setdefault((player, outcome), []).append(
                    {"line": float(r["line"]), "side": side, "price": price, "kind": "ou"})
        else:
            mo = re.search(r" (\d+)\+$", sel)
            if mo:
                out.setdefault((player, outcome), []).append(
                    {"line": int(mo.group(1)) - 0.5, "side": "over", "price": price, "kind": "ladder"})
    return out


def player_template(player, outcome, scenario, wk, total):
    p = subprocess.run([sys.executable, str(PLAYER_PY), "--player", player, "--season", str(wk.season),
                        "--week", str(wk.week), "--outcome", outcome, "--total", str(total), "--scenario", scenario],
                       capture_output=True, text=True, cwd=EDGE, timeout=300)
    txt = p.stdout + p.stderr
    # The first line names the player as nflverse has them ("Deebo Samuel Sr. (SF)  2026 week 15"); that name
    # labels the projections, because close-out matches on it.
    head = re.search(rf"^(\S.*?) \((\w{{2,3}})\)\s+{wk.season} week", txt, re.M)
    res = {"team": head.group(2) if head else None, "nflverse": head.group(1) if head else None}
    cmd = re.search(r"^edgectl scenario .*?(?=\n\n|\Z)", txt, re.M | re.S)
    if "PRICEABLE" in txt and cmd:
        res["status"] = "priceable"
        res["cmd"] = " ".join(l.strip().rstrip("\\").strip() for l in cmd.group(0).splitlines())
        cav = re.search(r"PRICEABLE\s+(.*)", txt)
        res["note"] = cav.group(1).strip() if cav else ""
    else:
        why = re.search(r"(REFUSED|NO CELL|ERROR|error)[: ]+(.*)", txt)
        res["status"] = "refused"
        res["note"] = (why.group(0).strip() if why else txt.strip().splitlines()[-1] if txt.strip() else "no output")[:200]
    return res


def fill(cmd, rung, belief, prior, own_spread):
    """Turn player.py's printed command into an argv for edge scenario."""
    c = cmd.replace("edgectl scenario", "").replace("[-side under]", "")
    c = c.replace("<LINE>", f"{rung['line']}").replace("<PRICE>", str(rung["price"]))
    c = c.replace("<YOUR P(scenario)>", f"{belief}").replace("<FAV SPREAD>", f"{own_spread}")
    c = re.sub(r"-smarket <MARKET P\(scenario\)>", f"-prior {prior}" if prior is not None else "", c)
    if "<" in c:
        return None, f"unfilled placeholder in: {c}"
    argv = c.split()
    if rung["side"] == "under":
        argv += ["-side", "under"]
    return argv, None


def grid_args(cmd):
    """What the grid lookup needs from player.py's printed command; the rest only feeds edge's printout."""
    def num(flag):
        m = re.search(rf"-{flag} (-?[\d.]+)", cmd)
        return float(m.group(1)) if m else None
    m = re.search(r"-basis (\w+)", cmd)
    return {"basis": m.group(1) if m else "total", "threshold": num("threshold"), "total": num("total"),
            "baseline": num("baseline"), "trend": num("trend")}


def parse(txt):
    g = lambda pat: (lambda m: m.group(1) if m else None)(re.search(pat, txt))
    num = lambda s: float(s) if s is not None else None
    return {"q": num(g(r"q = ([\d.]+)%")), "r": num(g(r"r = ([\d.]+)%")),
            "s": num(g(r"p=([\d.]+) \[")), "blended": num(g(r"blended P\(hit\) \.\.\. ([\d.]+)%")),
            "ev": num(g(r"EV \(real money, stake 1\.00\) \.\.\. ([+-]?[\d.]+)")),
            "hurdle": num(g(r"hurdle ([\d.]+)%")),
            # edge >= v1.10 prints "median 2.5 rec for him, 3 cohort"; older builds print the cohort's alone.
            "median": g(r"median [\d.]+ \w+ for him, ([\d.]+) cohort\s+\(scenario occurred\)")
                      or g(r"median ([\d.]+) \w+\s+\(scenario occurred\)"),
            "player_median": g(r"median ([\d.]+) \w+ for him, [\d.]+ cohort\s+\(scenario occurred\)"),
            "verdict": g(r"VERDICT\s+(\S+)"), "caveat": "CAVEAT" in txt}


def price_game(wk, g, beliefs_all, want):
    dk = wk.dk_name(g)
    if not dk:
        return None, f"no DraftKings game for {g['away']}@{g['home']} in {wk.snapshot_path.name}"
    m = menu(wk.snap, dk)
    gid, total = g["game_id"], g["total_line"]
    beliefs = {(r["scenario"], r["team"]): r for r in beliefs_all if r["game_id"] == gid}
    keys = sorted(k for k in m if not want or k[0] in want)
    with cf.ThreadPoolExecutor(max_workers=8) as ex:
        jobs = {(k, s): ex.submit(player_template, k[0], k[1], s, wk, total) for k in keys for s in SCENARIOS}
        tmpl = {key: f.result() for key, f in jobs.items()}

    log = wk.out(g, "jsonl")
    if log.exists():
        log.unlink()  # a re-price replaces the game's projections; nothing here is the repo's log
    results, market_s, inputs = [], {}, []
    for (player, outcome) in keys:
        rungs = sorted(m[(player, outcome)], key=lambda x: (x["side"], x["line"]))
        for s in SCENARIOS:
            t = tmpl[((player, outcome), s)]
            team = t["team"]
            row_team = None if s == "shootout" else team
            b = beliefs.get((s, row_team))
            base = {"player": player, "nflverse": t["nflverse"], "outcome": outcome, "team": team, "scenario": s}
            if t["status"] != "priceable":
                results.append({**base, "status": "refused", "note": t["note"]})
                inputs.append({**base, "status": "refused", "note": t["note"]})
                continue
            if b is None:
                results.append({**base, "status": "no-belief-row", "note": f"no forecast row for {s}/{row_team}"})
                continue
            tf = g["teams"].get(team, {}).get("prior_form", {}) if team else {}
            # edge's -spread is the player's own team's spread (favourite negative); nflverse spread_line is
            # home-positive, so the away side keeps its sign.
            own_spread = g["spread_line"] if team == g["away"] else -g["spread_line"]
            prior = None
            if "offense_proe" in t["cmd"]:
                prior = tf.get("offense_prior")
            elif "success_rate" in t["cmd"]:
                prior = tf.get("success_rate_prior")
            # URPS-Prompt-v3: an abstained shootout/blowout row prices at the market's own s; the other two
            # scenarios fall back to the pack's base rate, which the forecast row already carries.
            belief, bsrc = b["belief"], "forecast"
            if b["abstained"] and s in ("shootout", "blowout_loss"):
                key = (s, row_team)
                if key not in market_s:
                    a0, _ = fill(t["cmd"], rungs[0], 0.5, prior, own_spread)
                    _, txt0 = run_edge(["scenario"] + a0)
                    mm = re.search(r"market says ([\d.]+)%", txt0)
                    market_s[key] = round(float(mm.group(1)) / 100, 3) if mm else None
                if market_s[key] is not None:
                    belief, bsrc = market_s[key], "market-s"
            elif b["abstained"]:
                bsrc = "base-rate"
            inputs.append({**base, "status": "priceable", **grid_args(t["cmd"]), "event_team": row_team,
                           "belief": belief, "belief_source": bsrc, "abstained": b["abstained"], "grid_note": t["note"]})
            for rung in rungs:
                argv, err = fill(t["cmd"], rung, belief, prior, own_spread)
                rec = {**base, **{k: rung[k] for k in ("line", "side", "price", "kind")},
                       "belief": belief, "belief_source": bsrc, "abstained": b["abstained"], "grid_note": t["note"]}
                if err:
                    results.append({**rec, "status": "error", "note": err})
                    continue
                argv += ["-label", t["nflverse"] or player]
                if rung["side"] == "over":  # projections are logged for overs, as week 14 did
                    argv += ["-projections", str(log), "-season", str(wk.season), "-week", str(wk.week),
                             "-kickoff", g["kickoff"]]
                rc, txt = run_edge(["scenario"] + argv)
                if rc != 0:
                    results.append({**rec, "status": "edge-refused",
                                    "note": txt.strip().splitlines()[-1][:200] if txt.strip() else "?"})
                    continue
                results.append({**rec, "status": "priced", "logged": rung["side"] == "over", **parse(txt)})
    doc = {"game": dk, "game_id": gid, "kickoff": g["kickoff"], "total": total, "spread": g["spread_line"],
           "snapshot": wk.snapshot_path.name, "priced_at": dt.datetime.now().astimezone().isoformat(timespec="seconds"),
           "beliefs": list(beliefs.values()), "inputs": inputs, "results": results}
    json.dump(doc, open(wk.out(g, "json"), "w"), indent=1)
    c = collections.Counter(r["status"] for r in results)
    src = collections.Counter(r["belief_source"] for r in results if r["status"] == "priced")
    n = sum(1 for _ in open(log)) if log.exists() else 0
    return f"{dict(c)} beliefs {dict(src)} | {n} projection rows | {len(keys)} player/stat pairs", None


def cmd_price(wk, a):
    wk.dir.mkdir(parents=True, exist_ok=True)
    fc = json.load(open(wk.forecast_path))
    want = {p.strip() for p in a.players.split(",") if p.strip()}
    print(f"snapshot {wk.snapshot_path.name} -> {wk.dir}")
    bad = 0
    for g in wk.select(a.games):
        msg, err = price_game(wk, g, fc["predictions"], want)
        print(f"{g['game_id']:18} {err or msg}")
        bad += bool(err)
    sys.exit(1 if bad else 0)


# ---- shortlist and hitrate -----------------------------------------------------------------------------------

class Logs:
    """Each player's game log before the week, newest first, by nflverse display name."""
    def __init__(self, wk):
        f = EDGE / "model" / "data" / "raw" / f"stats_player_week_{wk.season}.csv"
        self.by = collections.defaultdict(list)
        for r in csv.DictReader(open(f)):
            if r["season_type"] == "REG" and int(r["week"]) < wk.week:
                self.by[r["player_display_name"]].append(r)
        for v in self.by.values():
            v.sort(key=lambda r: -int(r["week"]))

    def values(self, name, outcome):
        rs = self.by.get(name, [])
        if outcome == "anytime_td":
            return [int(float(r["rushing_tds"] or 0) + float(r["receiving_tds"] or 0) > 0) for r in rs]
        return [float(r[outcome] or 0) for r in rs]


def hitrate(line, side, price, v):
    if not v:
        return "no log"
    _, t = run_edge(["hitrate", "-line", str(line), "-side", side, "-price", str(price),
                     "-values", ",".join(f"{x:g}" for x in v)])
    m = re.search(r"(\d+) of (\d+)", t)
    vd = re.search(r"VERDICT\s+(\S+)", t) or re.search(r"\b(SUPPORTED|UNPROVEN|REJECT\w*)\b", t)
    return f"{m.group(0) if m else '?'} {vd.group(1) if vd else '?'}"


def cmd_shortlist(wk, a):
    logs, out = Logs(wk), {}
    for g in wk.select(a.games):
        if not wk.out(g, "json").exists():
            print(f"== {g['game_id']}: not priced yet")
            continue
        d = wk.results(g)
        by = collections.defaultdict(list)
        for r in d["results"]:
            if r["status"] == "priced":
                by[(r["player"], r["outcome"], r["side"], r["line"], r["price"])].append(r)
        cands = []
        for k, rows in by.items():
            sc = {r["scenario"]: r for r in rows}
            if len(sc) < 2 or not all(r["ev"] > 0 for r in sc.values()) or not -250 <= k[4] <= 250:
                continue
            if all(r["belief_source"] == "base-rate" for r in sc.values()):
                continue  # resting only on base rates: the spec says to distrust it
            cands.append((min(r["ev"] for r in sc.values()), k, sc))
        cands.sort(key=lambda c: -c[0])
        rows, seen = [], set()
        for mn, k, sc in cands:
            if k[:3] in seen:
                continue  # best rung per player/stat/side
            seen.add(k[:3])
            player, outcome, side, line, price = k
            nm = next(iter(sc.values())).get("nflverse") or player
            rows.append(dict(player=player, outcome=outcome, side=side, line=line, price=price, min_ev=round(mn, 4),
                             scen={s: (round(r["ev"], 4), r["belief"], r["belief_source"]) for s, r in sc.items()},
                             hitrate=hitrate(line, side, price, logs.values(nm, outcome)),
                             caveat=any(r["caveat"] for r in sc.values())))
            if len(rows) >= a.top:
                break
        out[d["game_id"]] = dict(game=d["game"], kickoff=d.get("kickoff"), total=d["total"], spread=d["spread"], rows=rows)
        print(f"== {d['game_id']}  total {d['total']} spread {d['spread']}")
        for r in rows:
            sc = ", ".join(f"{s[:5]} {e:+.3f}({b:.2f} {src[:4]})" for s, (e, b, src) in r["scen"].items())
            print(f"   {r['player'][:22]:22} {r['outcome'][:15]:15} {r['side'][:5]:5} {r['line']:>6} {r['price']:>+5d} "
                  f"minEV {r['min_ev']:+.3f} [{sc}] {r['hitrate']}{' CAVEAT' if r['caveat'] else ''}")
    json.dump(out, open(wk.dir / "shortlist.json", "w"), indent=1)


def cmd_hitrate(wk, a):
    d, logs = wk.results(wk.game(a.game)), Logs(wk)
    R = [r for r in d["results"] if r["status"] == "priced"]
    for spec in a.props:
        try:
            player, outcome, line, side = spec.split("|")
            line = float(line)
        except ValueError:
            die(f"{spec!r}: write props as 'Player|outcome|line|side', e.g. 'David Njoku|receptions|2.5|under'")
        rows = [r for r in R if r["player"] == player and r["outcome"] == outcome and r["line"] == line and r["side"] == side]
        if not rows:
            print("NO ROWS", player, outcome, line, side)
            continue
        v = logs.values(rows[0].get("nflverse") or player, outcome)
        print(f"{player} {outcome} {side} {line} @{rows[0]['price']}: hitrate {hitrate(line, side, rows[0]['price'], v)}"
              f" | log {','.join(f'{x:g}' for x in v[:13])}")
        for r in sorted(rows, key=lambda r: r["scenario"]):
            print(f"    {r['scenario']:18} belief {r['belief']:.2f} ({r['belief_source']})  q {r['q']} r {r['r']}  "
                  f"blended {r['blended']}  hurdle {r['hurdle']}  EV {r['ev']:+.4f}  {r['verdict']}"
                  f"{' CAVEAT' if r['caveat'] else ''}")


# ---- ladders and frontmatter ---------------------------------------------------------------------------------

def ladder_rungs(snap, dk, player, outcome):
    return sorted({(int(re.search(r"(\d+)\+$", r["selection"]).group(1)), r["american"]) for r in snap
                   if r.get("game") == dk and r["market"] == f"{player} {MARKET[outcome]}"
                   and re.search(r"\d+\+$", r["selection"])})


def cmd_ladders(wk, a):
    g = wk.game(a.game)
    d = wk.results(g)
    dk, res = d["game"], d["results"]
    if a.pick:
        picks = []
        for spec in a.pick:
            player, _, outcome = spec.partition(":")
            if outcome not in MARKET:
                die(f"{spec!r}: write picks as 'Player:outcome', outcome one of {', '.join(MARKET)}")
            team = next((r["team"] for r in res if r["player"] == player and r.get("team")), "?")
            picks.append((team, outcome, player))
    else:
        # Default: per team and stat, the player DraftKings posts the deepest ladder for (its lead player).
        deep = {}
        for r in res:
            if r["outcome"] in ("passing_yards", "rushing_yards", "receiving_yards", "receptions") and r.get("team"):
                n = len(ladder_rungs(wk.snap, dk, r["player"], r["outcome"]))
                k = (r["team"], r["outcome"])
                if n >= 4 and n > deep.get(k, (0, ""))[0]:
                    deep[k] = (n, r["player"])
        order = [g["away"], g["home"]]
        stats = ["passing_yards", "rushing_yards", "receiving_yards", "receptions"]
        picks = [(t, s, deep[(t, s)][1]) for t in order for s in stats if (t, s) in deep]
    dec = lambda x: 1 + x / 100 if x > 0 else 1 + 100 / -x
    out = []
    for team, stat, player in picks:
        rungs = ladder_rungs(wk.snap, dk, player, stat)
        if len(rungs) < 2:
            print(f"{team} {stat} {player}: fewer than two ladder rungs")
            continue
        pick = []
        for t in a.targets:
            left = [x for x in rungs if x not in pick]
            if left:
                pick.append(min(left, key=lambda x: abs(dec(x[1]) - dec(t))))
        pick = sorted(set(pick))
        rc, txt = run_edge(["ladder", "-stake", str(a.stake), "-rungs", ",".join(f"{p:+d}:{n}+" for n, p in pick)])
        floor = re.search(r"free-roll: ([\d.]+) on rung 1", txt)
        net = re.search(r"^\s*all\s+[\d.]+\s+([+-][\d.]+)", txt, re.M)
        if rc != 0 or not floor or not net:
            print(f"{team} {stat} {player}: edge ladder did not price it: {txt.strip()[-200:]}")
            continue
        st = collections.defaultdict(set)
        for r in res:
            if r["player"] == player and r["outcome"] == stat and r.get("side", "over") == "over" and r.get("kind") != "ou":
                if r["status"] == "priced":
                    if any(r["line"] == n - 0.5 for n, _ in pick):
                        st[r["scenario"]].add(r["verdict"])
                else:
                    st[r["scenario"]].add("refused" if r["status"] == "refused" else r["status"])
        status = "; ".join(f"{s}: {'/'.join(sorted(v))}" for s, v in sorted(st.items()))
        ou = [r for r in wk.snap if r.get("game") == dk and r["market"] == f"{player} {MARKET[stat]} O/U"
              and r["selection"].endswith("Over")]
        line = f"O/U {ou[0]['line']} ({ou[0]['american']:+d})" if ou else "no O/U"
        out.append(dict(team=team, stat=stat, player=player, rungs=pick, floor=floor.group(1), net=net.group(1),
                        status=status, ou=line))
        print(team, stat, player, "|", " / ".join(f"{n}+ {p:+d}" for n, p in pick), "|", line,
              "| floor", floor.group(1), "net", net.group(1), "|", status)
    json.dump(out, open(wk.out(g, "ladders.json"), "w"), indent=1)


def cmd_frontmatter(wk, a):
    g = wk.game(a.game)
    R = wk.results(g)["results"]
    lp = wk.out(g, "ladders.json")
    lad = json.load(open(lp)) if lp.exists() else []
    rec = set()
    for spec in a.recommend:
        try:
            player, outcome, side, line = spec.split("|")
            rec.add((player, outcome, side, float(line)))
        except ValueError:
            die(f"{spec!r}: write --recommend as 'Player|outcome|side|line'")
    robust = dict(x.rsplit("=", 1) for x in a.robust)  # 'Player|outcome|side|line=fade'
    robust = {tuple(k.split("|")[:3]) + (float(k.split("|")[3]),): v for k, v in robust.items()}
    out = ["wagers:"]
    priced = sorted([r for r in R if r["status"] == "priced"], key=lambda r: -r["ev"])
    for r in priced:
        line = int(r["line"] + 0.5) if r["kind"] == "ladder" else r["line"]
        k = (r["player"], r["outcome"], r["side"], r["line"])
        out.append(f'  - {{player: "{r["player"]}", outcome: {r["outcome"]}, scenario: {r["scenario"]}, side: {r["side"]}, '
                   f'line: {line}, price: {r["price"]}, predicted: {r["blended"] / 100:.3f}, ev: {r["ev"]:.4f}, '
                   f'verdict: {r["verdict"].lower()}, recommended: {"true" if k in rec else "false"}, '
                   f'robust_candidate: {robust.get(k, "null")}, actual: null, result: null}}')
    priced_pairs = {(r["player"], r["outcome"]) for r in priced}
    seen = set()
    for r in R:
        k = (r["player"], r["outcome"])
        if k in priced_pairs or k in seen:
            continue
        seen.add(k)
        out.append(f'  - {{player: "{r["player"]}", outcome: {r["outcome"]}, scenario: null, side: null, line: null, '
                   f'price: null, predicted: null, ev: null, verdict: grid-refused, recommended: false, '
                   f'robust_candidate: null, actual: null, result: refused}}')
    out.append("ladders:")
    for l in lad:
        n, p = l["rungs"][0]
        four = all(f"{s}: refused" in l["status"] for s in SCENARIOS)
        gs = "refused-all-four" if four else "beyond-your-read-where-priced"
        out.append(f'  - {{team: {l["team"]}, stat: {l["stat"]}, player: "{l["player"]}", line: {n}, price: {p}, '
                   f'grid_status: {gs}, floor_stake_per_10: {float(l["floor"]):.2f}, '
                   f'all_clear_net_per_10: {float(l["net"]):.2f}}}')
    print("\n".join(out))
    if not lad:
        print(f"# no ladders: run `urps_week.py ladders --week {wk.week} --game {g['away']}_{g['home']}` first",
              file=sys.stderr)


# ---- ranks ---------------------------------------------------------------------------------------------------

def cmd_ranks(wk, a):
    f = EDGE / "model" / "data" / "raw" / f"play_by_play_{wk.season}.csv.gz"
    teams = [t.strip().upper() for t in a.teams.split(",")] if a.teams else None
    if not teams:
        g = wk.game(a.game)
        teams = [g["away"], g["home"]]
    S = collections.defaultdict(lambda: collections.defaultdict(lambda: [0, 0.0]))
    fl = lambda x: float(x) if x not in ("", "NA") else None
    last, rows = 0, []
    for row in csv.DictReader(gzip.open(f, "rt")):
        if row["season_type"] != "REG" or int(row["week"]) >= wk.week:
            continue
        if fl(row["epa"]) is None:
            continue
        rows.append(row)
        last = max(last, int(row["week"]))
    l4 = last - 3  # the last four weeks played
    for row in rows:
        w, epa = int(row["week"]), float(row["epa"])
        sack = row["sack"] in ("1", "1.0")
        scr = row["qb_scramble"] in ("1", "1.0")
        pt = row["play_type"]
        if (pt == "pass" and not scr) or sack:
            kind = "pass"
        elif pt == "run" or scr:
            kind = "run"
        else:
            continue
        yg = fl(row["yards_gained"]) or 0
        xpl = (yg >= 20 and not sack) if kind == "pass" else yg >= 10
        for win in ("full", "L4"):
            if win == "L4" and w < l4:
                continue
            for side, team in (("O", row["posteam"]), ("D", row["defteam"])):
                d = S[(win, kind, side, team)]
                mets = [("epa", epa), ("sr", fl(row["success"]) or 0), ("xpl", 1.0 if xpl else 0.0)]
                if kind == "pass":
                    mets.append(("sack", 1.0 if sack else 0.0))
                for m, v in mets:
                    d[m][0] += 1
                    d[m][1] += v
    allt = sorted({k[3] for k in S})
    for t in teams:
        if t not in allt:
            die(f"no plays for {t} before week {wk.week}")
    print(f"through week {last}; L4 = weeks {l4}-{last}; rank 1 = best for that side (fewest sacks = best)")
    for win in ("full", "L4"):
        for kind in ("pass", "run"):
            for side in ("O", "D"):
                cells = []
                for m in ["epa", "sr", "xpl"] + (["sack"] if kind == "pass" else []):
                    vals = {t: S[(win, kind, side, t)][m][1] / S[(win, kind, side, t)][m][0]
                            for t in allt if S[(win, kind, side, t)][m][0]}
                    good_high = (side == "O") != (m == "sack")
                    order = sorted(vals, key=lambda t: -vals[t] if good_high else vals[t])
                    cells.append(f"{m} " + " ".join(f"{t} #{order.index(t) + 1}" for t in teams))
                print(f"{win:4} {kind:4} {side}  " + " | ".join(cells))


# ---- log -----------------------------------------------------------------------------------------------------

def proj_key(row):
    """What makes two projection rows the same projection. Every pricing run mints new ids, so a re-price
    (after an O/U re-pull, say) must not log a projection already in the log a second time."""
    p = row.get("projection") or {}
    return (p.get("season"), p.get("week"), p.get("player"), p.get("outcome"), p.get("scenario"),
            p.get("market_line"), p.get("side"))


def cmd_legs(wk, a):
    """Write each priced game's grid inputs to beliefs/<season>/weekN.legs.json, for the board's SGP slip.

    The slip prices any line and side a book offers, not only the DraftKings rungs logged as projections, so it
    needs what produced them: per player, stat and scenario, the baseline, trend, total, the scenario's basis
    and threshold, and the belief. Nothing here is scored; re-running replaces the games it covers.
    """
    path = EDGE / "beliefs" / str(wk.season) / f"week{wk.week}.legs.json"
    doc = json.load(open(path)) if path.exists() else {"season": wk.season, "week": wk.week, "games": []}
    games = {g["game_id"]: g for g in doc["games"]}
    for g in wk.select(a.games):
        p = wk.out(g, "json")
        if not p.exists():
            print(f"{g['game_id']:18} not priced: skipped")
            continue
        res = json.load(open(p))
        if "inputs" not in res:
            print(f"{g['game_id']:18} priced before inputs were kept: re-price it")
            continue
        # One entry per player and stat; per scenario either the grid inputs or why the grid refuses.
        players = {}
        for i in res["inputs"]:
            e = players.setdefault((i["player"], i["outcome"]), {
                "player": i["nflverse"] or i["player"], "dk": i["player"], "team": i["team"], "outcome": i["outcome"],
                "scenarios": {}})
            if i["status"] == "priceable":
                e["baseline"], e["trend"] = i["baseline"], i["trend"]
                e["scenarios"][i["scenario"]] = {k: i[k] for k in (
                    "basis", "threshold", "event_team", "belief", "belief_source", "abstained")}
            else:
                e["scenarios"][i["scenario"]] = {"refused": (i.get("note") or "")[:120]}
        # A pair the grid refuses in every scenario has nothing for the slip to price: left out, and the board
        # treats a missing pair as "no read".
        rows = sorted((e for e in players.values() if "baseline" in e),
                      key=lambda e: (e["team"] or "", e["player"], e["outcome"]))
        games[g["game_id"]] = {"game_id": g["game_id"], "away": g["away"], "home": g["home"],
                               "kickoff": g["kickoff"], "total": res["total"], "spread": res["spread"],
                               "snapshot": res["snapshot"], "priced_at": res["priced_at"], "players": rows}
        print(f"{g['game_id']:18} {len(rows)} of {len(players)} player/stat pairs priceable in some scenario")
    doc["games"] = sorted(games.values(), key=lambda g: (g["kickoff"], g["game_id"]))
    doc["generated_at"] = dt.datetime.now().astimezone().isoformat(timespec="seconds")
    with open(path, "w") as f:
        # One player/stat per line: small enough to diff, and a re-price shows as changed lines.
        f.write('{"season": %d, "week": %d, "generated_at": %s, "games": [\n' % (
            doc["season"], doc["week"], json.dumps(doc["generated_at"])))
        for gi, g in enumerate(doc["games"]):
            head = {k: v for k, v in g.items() if k != "players"}
            f.write(json.dumps(head)[:-1] + ', "players": [\n')
            f.write(",\n".join(json.dumps(e) for e in g["players"]))
            f.write("\n]}" + ("," if gi < len(doc["games"]) - 1 else "") + "\n")
        f.write("]}\n")
    json.load(open(path))  # it must still parse
    print(f"wrote {path.relative_to(EDGE.parent)} ({len(doc['games'])} games)")


def cmd_log(wk, a):
    log = EDGE / "beliefs" / "projections.jsonl"
    have = set()
    for line in open(log):
        line = line.strip()
        if line:
            r = json.loads(line)
            if r.get("kind") == "projection":
                have.add(proj_key(r))
    now = dt.datetime.now().astimezone()
    total = 0
    for g in wk.select(a.games):
        src = wk.out(g, "jsonl")
        if not src.exists():
            print(f"{g['game_id']:18} nothing to log (not priced, or no overs priced)")
            continue
        if dt.datetime.fromisoformat(g["kickoff"]) <= now and not a.after_kickoff:
            print(f"{g['game_id']:18} kicked off {g['kickoff']}: not logged (a projection made after kickoff isn't one)")
            continue
        snap = wk.results(g).get("snapshot")
        if snap != wk.snapshot_path.name:
            print(f"{g['game_id']:18} priced on {snap}, but the newest snapshot is {wk.snapshot_path.name}: re-price first"
                  if not a.stale_ok else f"{g['game_id']:18} priced on {snap} (stale accepted)")
            if not a.stale_ok:
                continue
        # Skip what the log already has. Rows within one pricing run that share a key (a ladder rung and an
        # O/U at the same line, priced differently) are kept, as every week before this tool logged them.
        rows = [l for l in open(src) if l.strip()]
        new = [l for l in rows if proj_key(json.loads(l)) not in have]
        if a.dry_run:
            print(f"{g['game_id']:18} would append {len(new)} rows ({len(rows) - len(new)} already logged)")
            continue
        with open(log, "a") as f:
            for l in new:
                f.write(l if l.endswith("\n") else l + "\n")
        have.update(proj_key(json.loads(l)) for l in new)
        total += len(new)
        print(f"{g['game_id']:18} appended {len(new)} rows ({len(rows) - len(new)} already logged)")
    if not a.dry_run and total:
        print(f"{total} rows appended to {log.relative_to(EDGE.parent)}; commit it before the first kickoff")


# ---- main ----------------------------------------------------------------------------------------------------

def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    common = argparse.ArgumentParser(add_help=False)
    common.add_argument("--week", type=int, required=True)
    common.add_argument("--season", type=int, default=dt.date.today().year if dt.date.today().month >= 8
                        else dt.date.today().year - 1)
    common.add_argument("--snapshot", help="a DraftKings slate snapshot (default: the week's newest)")
    common.add_argument("--dir", help="work folder (default ~/.cache/edge/urps/<season>-wNN)")
    sub = ap.add_subparsers(dest="cmd", required=True)
    games = lambda p: p.add_argument("--games", type=lambda s: [x for x in s.split(",") if x], default=[],
                                     help="comma list of games (default: every game of the week)")

    p = sub.add_parser("price", parents=[common], help="price every prop on each game's menu")
    games(p)
    p.add_argument("--players", default="", help="comma list of DraftKings player names to restrict to")
    p = sub.add_parser("shortlist", parents=[common], help="positive-in-every-scenario props with hit rates")
    games(p)
    p.add_argument("--top", type=int, default=8)
    p = sub.add_parser("hitrate", parents=[common], help="one prop's hit rate and scenario rows")
    p.add_argument("--game", required=True)
    p.add_argument("props", nargs="+", help="'Player|outcome|line|side'")
    p = sub.add_parser("ladders", parents=[common], help="free-roll ladders for a game")
    p.add_argument("--game", required=True)
    p.add_argument("--pick", action="append", default=[], help="'Player:outcome' (repeat; default: each team's lead players)")
    p.add_argument("--stake", type=float, default=10)
    p.add_argument("--targets", type=lambda s: [int(x) for x in s.split(",")], default=[-250, -150, 100, 175],
                   help="the prices to pick rungs nearest to (default -250,-150,100,175)")
    p = sub.add_parser("frontmatter", parents=[common], help="the report's YAML wagers/ladders rows")
    p.add_argument("--game", required=True)
    p.add_argument("--recommend", action="append", default=[], help="'Player|outcome|side|line' (repeat)")
    p.add_argument("--robust", action="append", default=[], help="'Player|outcome|side|line=label' (repeat)")
    p = sub.add_parser("ranks", parents=[common], help="Method P EPA ranks for a game's two teams")
    p.add_argument("--game")
    p.add_argument("--teams", help="comma list of teams instead of --game")
    p = sub.add_parser("legs", parents=[common], help="write games' grid inputs to beliefs/<season>/weekN.legs.json")
    games(p)
    p = sub.add_parser("log", parents=[common], help="append games' projections to beliefs/projections.jsonl")
    games(p)
    p.add_argument("--dry-run", action="store_true")
    p.add_argument("--after-kickoff", action="store_true", help="log a game that has already kicked off")
    p.add_argument("--stale-ok", action="store_true", help="log a game priced on an older snapshot")
    a = ap.parse_args()
    if a.cmd == "ranks" and not (a.game or a.teams):
        die("ranks needs --game or --teams")
    wk = Week(a.week, a.season, a.snapshot, a.dir)
    {"price": cmd_price, "shortlist": cmd_shortlist, "hitrate": cmd_hitrate, "ladders": cmd_ladders,
     "frontmatter": cmd_frontmatter, "ranks": cmd_ranks, "legs": cmd_legs, "log": cmd_log}[a.cmd](wk, a)


if __name__ == "__main__":
    main()
