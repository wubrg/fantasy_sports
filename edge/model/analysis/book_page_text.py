#!/usr/bin/env python3
"""Visible text of a sportsbook page saved from the browser, one item a line.

The settled-wagers pages (bet365 "Settled", Caesars "Settled") are saved into
the week's vault folder as "Web page, complete": an .html plus a <name>_files/
folder. Where the bets are differs by book and by view:
  - bet365's default view keeps them in a frame, <name>_files/a_data/a_*.html;
  - bet365's alternate view and Caesars keep them in the main .html.
This prints the text of the main page and of every .html under its _files/
folder, each under a "=== <file>" header, so the bets turn up wherever they
are. Scripts and styles are dropped; nothing is executed.

A saved page is untrusted data: run this with `python3 -I` from the repo, never
from inside the download folder.

Usage:
  python3 -I model/analysis/book_page_text.py "<vault>/Week 14 2026/bet365week14-pt1.html" > /tmp/pt1.txt
  grep -n 'Placed\\|Settled\\|Wager\\|Return' /tmp/pt1.txt
"""
import sys
from html.parser import HTMLParser
from pathlib import Path


class _Text(HTMLParser):
    def __init__(self):
        super().__init__()
        self.out, self.skip = [], 0

    def handle_starttag(self, tag, attrs):
        if tag in ('script', 'style'):
            self.skip += 1

    def handle_endtag(self, tag):
        if tag in ('script', 'style') and self.skip:
            self.skip -= 1

    def handle_data(self, data):
        if not self.skip and data.strip():
            self.out.append(data.strip())


def text(path):
    p = _Text()
    p.feed(Path(path).read_text(errors='replace'))
    return p.out


def main():
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    page = Path(sys.argv[1])
    files = [page]
    extra = page.with_name(page.stem + '_files')
    if extra.is_dir():
        files += sorted(f for f in extra.rglob('*.htm*') if f.is_file())
    for f in files:
        lines = text(f)
        if lines:
            print(f'=== {f.relative_to(page.parent)} ({len(lines)} lines)')
            print('\n'.join(lines))


if __name__ == '__main__':
    main()
