# Общие части макета 0.8.7: токены «Игрового лобби» берутся из генераторов 0.8.4
import sys, os
sys.path.insert(0, os.path.join(os.path.dirname(__file__), '..', 'design-0.8.4'))
from kit import *  # INK, outl, panel, btn, page, badge, glyph, coin
OUT = os.environ.get('CANVAS_OUT', '/tmp/canvas/project')
S = {
 '017':'/_blob/f11d42689cae57a92bf7d6755ee6a376','023':'/_blob/c9886185d0813b90e0028ef2f1a2d83d',
 '031':'/_blob/c163ec5a0774d019a53bf15d4b301448','033':'/_blob/af9ffa8a6b16e9ea3173f55f5a557bcf',
 '050':'/_blob/f0fe490065b709e3f51ef232d9710ff9','084':'/_blob/88951edde51d69b6e5038337d907e05b',
 '093':'/_blob/beaa77839cc0caba84afbcd164a4d005','104':'/_blob/9f9b30e0096724eeae6fcaafcd461fe2',
 '112':'/_blob/abe55cbab406cae07c141a2e71d3275a',
}
GOOD, WAIT, BAD = '#9FF0C4', '#FFE066', '#FFB199'
def close():
    return f'<button aria-label="Закрыть" style="position: absolute; right: 12px; top: 12px; width: 34px; height: 34px; border-radius: 10px; border: 3px solid {INK}; background: #22388F; color: #FFFFFF; font-family: Rubik, sans-serif; font-weight: 900; font-size: 16px; line-height: 1">✕</button>'
def sticker(n, s=96):
    return f'<img src="{S[n]}" alt="" style="width: {s}px; height: {s}px; object-fit: contain; flex-shrink: 0">'
def caption(t):
    return f'<div style="font-weight: 700; font-size: 13px; color: #C7D4FF; margin-bottom: 8px">{t}</div>'
def write(name, html):
    import re
    html = re.sub(r'<(path|rect|circle|stop|use)([^<>]*?)/>', r'<\1\2></\1>', html)
    open(os.path.join(OUT, name), 'w', encoding='utf-8').write(html)
