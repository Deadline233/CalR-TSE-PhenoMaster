"""Refresh built-in dynamic messages from application source. Runtime DOM discovery covers other states.

Run from the source directory: python -B qa/generate_interface_catalog.py
"""
import html
import json
import re
import subprocess
from html.parser import HTMLParser
from pathlib import Path

MARK = "\ue000"


class Fragment(HTMLParser):
    def __init__(self):
        super().__init__(convert_charrefs=True)
        self.text = []

    def handle_data(self, value):
        self.text.append(value)

    def handle_starttag(self, tag, attrs):
        self.text.extend(value for key, value in attrs if key in {"title", "placeholder", "aria-label", "alt"} and value)


def strings_from_go():
    basic = re.compile(r'"(?:[^"\\\n]|\\.)*"')
    fmt = re.compile(r'%%|%[-+# 0]*(?:\d+|\*)?(?:\.(?:\d+|\*))?(?:\[\d+\])?[vTtbcdoOqxXUeEfFgGspw]')
    for path in sorted(Path('.').glob('*.go')):
        if path.name.endswith('_test.go'):
            continue
        for match in basic.finditer(path.read_text(encoding='utf-8')):
            try:
                value = json.loads(match.group())
            except ValueError:
                continue
            is_chinese = re.search('[\u3400-\u9fff]', value)
            is_plot_label = path.name in {'render.go', 'boxplots.go', 'mass_regression.go', 'qc_render.go', 'run_timeline.go', 'quality_control.go', 'model.go'} and re.fullmatch(r"[a-zA-Z0-9 .:/=()[\]→×Δ₂₀₁,±_%*+<>–-]+",value or '') and (' ' in value or value in {'RER','VO₂','VCO₂','Heat','Mean','Overall','Light','Dark','Period'})
            if is_chinese or is_plot_label:
                yield fmt.sub(lambda field: '%' if field[0] == '%%' else MARK, value)


def entries(values):
    for value in values:
        if re.search(r'<\/?[a-z][^>]*>', value, re.I):
            parser = Fragment()
            try:
                parser.feed(value)
                yield from parser.text
            except ValueError:
                pass
        else:
            yield html.unescape(value)


js = subprocess.check_output(['node', '--expose-internals', 'qa/extract_interface_strings.cjs'], encoding='utf-8')
seen = set()
for candidate in entries([*json.loads(js), *strings_from_go()]):
    value = re.sub(MARK + '+', MARK, candidate).strip()
    literal = value.replace(MARK, '').strip()
    count = value.count(MARK)
    if (not re.search(r'[^\W\d_]', literal) or not 2 <= len(literal) <= 12000 or count > 24 or
            '<' in literal and re.search(r'</?[a-z][^>]*>', literal, re.I) or '\x00' in literal):
        continue
    n = iter(range(1, count + 1))
    value = re.sub(MARK, lambda _: '{%s}' % next(n), value)
    seen.add((value, bool(count)))
Path('interface_text_catalog.json').write_text(json.dumps([
    dict(scope='all', source=source, template=template) for source, template in sorted(seen)
], ensure_ascii=False, indent=1)+'\n', encoding='utf-8')
print(f'{len(seen)} built-in messages and dynamic patterns')
