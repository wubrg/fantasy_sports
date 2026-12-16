#!/usr/bin/env python3
"""Win probability for a wager slip, leg by leg, for logging it with -predicted.

A slip settled at a sportsbook gets logged after the fact (`edge bet place
-at ... -predicted P`). P is what we believed then, so it must come from what
we had then: our own projection for the leg where one was logged, else the
DraftKings capture of that week. It never comes from the result.

Each leg is priced, in order:
  1. model      -- beliefs/projections.jsonl, same season/week/player/outcome,
                   market_line == N - 0.5, side over: the mean of `predicted`
                   over every scenario logged for it.
  2. DK fair    -- the capture's de-vigged probability, where both sides are
                   listed (an over/under line).
  3. DK raw     -- the capture's raw implied probability: an alt-ladder rung
                   "Player N+", an anytime TD, a moneyline.
  4. DK interp  -- linear interpolation between the two nearest ladder rungs,
                   when DK had no rung at exactly N.
  5. unpriced   -- none of the above. The slip then falls back to the raw
                   implied probability of its own price, and says so.

The slip's P is the product of its legs' P. That assumes the legs are
independent, which understates a same-game parlay whose legs move together;
the narrative this prints says so rather than hiding it.

Input (JSON list; `line` is the threshold N of "N+"):
  [{"name": "Goff 250+ & ARSB 6+", "game": "DET@ATL", "price": 150,
    "legs": [{"player": "Jared Goff", "stat": "pass_yds", "line": 250},
             {"player": "Amon-Ra St. Brown", "stat": "rec", "line": 6}]}]
stat is one of: rec, rec_yds, rush_yds, rush_rec_yds, pass_yds, pass_tds, atd,
ml (player = team abbreviation), over (player = "GAME", line = the total).

Usage:
  python3 model/analysis/slip_predict.py --season 2026 --week 13 \\
      --snapshot props/2026/week13-slate-20261204-0931.json slips.json
Prints one JSON object per slip: predicted, legs (P and source), narrative.
"""
import argparse
import json
import re
import sys
from pathlib import Path

EDGE = Path(__file__).resolve().parent.parent.parent

TEAMS = {
    'ARI': 'ARI Cardinals', 'ATL': 'ATL Falcons', 'BAL': 'BAL Ravens', 'BUF': 'BUF Bills',
    'CAR': 'CAR Panthers', 'CHI': 'CHI Bears', 'CIN': 'CIN Bengals', 'CLE': 'CLE Browns',
    'DAL': 'DAL Cowboys', 'DEN': 'DEN Broncos', 'DET': 'DET Lions', 'GB': 'GB Packers',
    'HOU': 'HOU Texans', 'IND': 'IND Colts', 'JAX': 'JAX Jaguars', 'KC': 'KC Chiefs',
    'LA': 'LA Rams', 'LAC': 'LA Chargers', 'LV': 'LV Raiders', 'MIA': 'MIA Dolphins',
    'MIN': 'MIN Vikings', 'NE': 'NE Patriots', 'NO': 'NO Saints', 'NYG': 'NY Giants',
    'NYJ': 'NY Jets', 'PHI': 'PHI Eagles', 'PIT': 'PIT Steelers', 'SEA': 'SEA Seahawks',
    'SF': 'SF 49ers', 'TB': 'TB Buccaneers', 'TEN': 'TEN Titans', 'WAS': 'WAS Commanders',
}
# stat -> (DK market suffix, projections.jsonl outcome)
STATS = {
    'rec': ('Receptions', 'receptions'),
    'rec_yds': ('Receiving Yards', 'receiving_yards'),
    'rush_yds': ('Rushing Yards', 'rushing_yards'),
    'rush_rec_yds': ('Rushing + Receiving Yards', None),
    'pass_yds': ('Passing Yards', 'passing_yards'),
    'pass_tds': ('Passing Touchdowns', 'passing_tds'),
    'atd': ('Anytime TD Scorer', 'anytime_td'),
}
LABEL = {'rec': 'rec', 'rec_yds': 'rec yds', 'rush_yds': 'rush yds', 'rush_rec_yds': 'rush+rec yds',
         'pass_yds': 'pass yds', 'pass_tds': 'pass TD'}


def norm(s):
    s = re.sub(r'\b(jr|sr|ii|iii|iv)\b\.?', '', s.lower())
    return re.sub(r'[^a-z]', '', s)


def implied(american):
    a = float(american)
    return 100 / (a + 100) if a > 0 else -a / (-a + 100)


def game_name(g):
    away, home = g.split('@')
    return f'{TEAMS[away]} @ {TEAMS[home]}'


def leg_text(leg):
    s = leg['stat']
    if s == 'atd':
        return f"{leg['player']} ATD"
    if s == 'ml':
        return f"{leg['player']} ML"
    if s == 'over':
        return f"Over {leg['line']:g}"
    return f"{leg['player']} {leg['line']:g}+ {LABEL[s]}"


class Pricer:
    def __init__(self, season, week, snapshot, projections):
        self.dk = json.load(open(snapshot)) if snapshot else []
        self.proj = []
        if projections and Path(projections).exists():
            for line in open(projections):
                r = json.loads(line)
                if r.get('kind') != 'projection':
                    continue
                p = r['projection']
                if p['season'] == season and p['week'] == week and p.get('side') == 'over':
                    self.proj.append(p)

    def model(self, leg):
        outcome = STATS.get(leg['stat'], (None, None))[1]
        if not outcome or leg['stat'] == 'atd':
            return None
        rows = [p for p in self.proj if p['outcome'] == outcome and norm(p['player']) == norm(leg['player'])
                and abs(p['market_line'] - (leg['line'] - 0.5)) < 1e-6]
        if not rows:
            return None
        scen = '/'.join(sorted({p['scenario'] for p in rows}))
        return sum(p['predicted'] for p in rows) / len(rows), f'model ({scen})'

    def dk_leg(self, leg, game):
        G = [r for r in self.dk if r['game'] == game]
        s = leg['stat']
        if s == 'ml':
            c = [r for r in G if r['market'] == 'Moneyline' and r['selection'] == TEAMS[leg['player']]]
            return (implied(c[0]['american']), 'DK raw', c[0]['american']) if c else None
        if s == 'over':
            c = [r for r in G if r['market'] in ('Total', 'Total Alternate') and r['selection'].startswith('Over')
                 and abs((r.get('line') or 0) - leg['line']) < 1e-6]
            if not c:
                return None
            r = c[0]
            return (r['fair_devig'], 'DK fair', r['american']) if r.get('fair_devig') else (implied(r['american']), 'DK raw', r['american'])
        if s == 'atd':
            c = [r for r in G if r['market'] == 'Anytime TD Scorer' and norm(r['selection']) == norm(leg['player'])]
            return (implied(c[0]['american']), 'DK raw', c[0]['american']) if c else None
        suffix = STATS[s][0]
        M = [r for r in G if r['market'].endswith(suffix) and norm(r['market'][:-len(suffix)]) == norm(leg['player'])]
        n = leg['line']
        for r in M:  # an over/under line at N - 0.5
            if r.get('line') is not None and abs(r['line'] - (n - 0.5)) < 1e-6 and r['selection'].split()[-1].lower().startswith('o'):
                return (r['fair_devig'], 'DK fair', r['american']) if r.get('fair_devig') else (implied(r['american']), 'DK raw', r['american'])
        rungs = {}
        for r in M:
            m = re.search(r'(\d+)\+$', r['selection'])
            if m:
                rungs[int(m.group(1))] = r['american']
        if n in rungs:
            return implied(rungs[n]), 'DK raw', rungs[n]
        lo = max((k for k in rungs if k < n), default=None)
        hi = min((k for k in rungs if k > n), default=None)
        if lo is not None and hi is not None:
            plo, phi = implied(rungs[lo]), implied(rungs[hi])
            p = plo + (phi - plo) * (n - lo) / (hi - lo)
            return p, f'DK raw interp {lo}+/{hi}+', None
        return None

    def price(self, slip):
        game = game_name(slip['game']) if slip.get('game') else None
        legs, probs = [], []
        for leg in slip['legs']:
            g = game_name(leg['game']) if leg.get('game') else game
            got = self.model(leg)
            dk = self.dk_leg(leg, g) if g else None
            if got:
                p, src = got
            elif dk:
                p, src = dk[0], dk[1]
            else:
                p, src = None, 'unpriced'
            legs.append({'leg': leg_text(leg), 'p': None if p is None else round(p, 4), 'source': src,
                         'dk_price': dk[2] if dk else None})
            probs.append(p)
        if all(p is not None for p in probs):
            pred = 1.0
            for p in probs:
                pred *= p
            how = 'predicted = product of leg P (independence assumed; correlation between legs ignored)'
        else:
            pred = implied(slip['price'])
            how = f"predicted = raw implied of the slip's own {slip['price']:+d} (a leg is unpriced)"
        parts = [f"{l['leg']} P={l['p']:.3f} [{l['source']}]" if l['p'] is not None else f"{l['leg']} UNPRICED"
                 for l in legs]
        return {'name': slip.get('name'), 'predicted': round(pred, 6), 'legs': legs,
                'narrative': '; '.join(parts) + '. ' + how + '.'}


def main():
    ap = argparse.ArgumentParser(description=__doc__.split('\n')[0])
    ap.add_argument('--season', type=int, required=True)
    ap.add_argument('--week', type=int, required=True)
    ap.add_argument('--snapshot', help='DK capture, props/<season>/weekNN-slate-*.json (latest before the bet)')
    ap.add_argument('--projections', default=str(EDGE / 'beliefs' / 'projections.jsonl'))
    ap.add_argument('slips', help='JSON list of slips, or - for stdin')
    a = ap.parse_args()
    slips = json.load(sys.stdin if a.slips == '-' else open(a.slips))
    pr = Pricer(a.season, a.week, a.snapshot, a.projections)
    json.dump([pr.price(s) for s in slips], sys.stdout, indent=1)
    print()


if __name__ == '__main__':
    main()
