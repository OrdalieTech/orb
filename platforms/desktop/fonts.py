#!/usr/bin/env python3
"""Regenerate the clients' fonts: Iosevka 27.3.5's hinted ttf-iosevka-term-curly release for the
machine voice, and Orb Sans for the human voice (docs/DESIGN.md).

Orb Sans is a custom Iosevka 27.3.5 build: copy orb-sans.toml next to Iosevka's build-plans.toml as
private-build-plans.toml and run `npm run build -- ttf-unhinted::orb-sans`. Iosevka's
quasi-proportional spacing ignores side-bearing overrides, so this script tightens every advance by
TRACK units and spaces by WORD more, splitting the cut evenly around each outline.

Run with fonttools[woff] installed, passing the extracted Term Curly ttf directory, then the Orb Sans
one, then Noto Serif CJK JP Bold (its .otf, or the NotoSerifCJK-Bold.ttc that holds it); `-` skips a
step. Keep the hints and accent positioning, but not programming ligatures or alternate alphabets:
code and terminal output must use the same cells as the editor. WOFF2 is the same subset compressed
for Web.

The kanji the apps write (stamps and title cards) are cut from Noto Serif CJK JP Bold to exactly
KANJI, for Android, the one client that ships its own (SIL OFL: res/raw/kanji_license.txt there).
"""
from pathlib import Path
import sys
from fontTools import subset
from fontTools.ttLib import TTFont

here = Path(__file__).resolve().parent
native = here / 'assets/font'
web = here.parent / 'browser/web/src/fonts'
native.mkdir(parents=True, exist_ok=True)
web.mkdir(parents=True, exist_ok=True)
chars = ('0000-024F,0300-045F,1E00-1EFF,2000-206F,20AC,2100-21FF,2202,2206,220F,2211-2212,'
         '2215,2219-221A,221E,222B,2248,2260,2264-2265,22EF,2300-2328,23CE,23F8,2500-25FF,'
         '2713-2715,2717,FFFD')
# Every kanji the apps write: the stamps (作業中 問 失敗 承認 完了 待機) and the title cards (設定 一般
# 接続 活動限界 端末 拡張 連携 同期 鍵盤 一覧 新規 質問), as docs/DESIGN.md and Android's sources use them.
KANJI = '一中了作動同問失完定張待承拡接携敗新期末業機活界盤端続般規覧設認質連鍵限'
android_kanji = here.parent / 'android/app/src/main/res/font/kanji.otf'


def given(i):
    return len(sys.argv) > i and sys.argv[i] != '-'


for weight in ('thin', 'light', 'regular', 'medium', 'semibold', 'bold') if given(1) else ():
    src = Path(sys.argv[1]) / f'iosevka-term-curly-{weight}.ttf'
    dest = native / f'iosevka_{weight}.ttf'
    subset.main([str(src), '--unicodes=' + chars, '--layout-features=ccmp,locl,mark,mkmk',
                 '--name-IDs=0,1,2,3,4,5,6,13,14,16,17', '--output-file=' + str(dest)])
    font = TTFont(dest, recalcTimestamp=False)
    font.flavor = 'woff2'
    font.save(web / f'iosevka_{weight}.woff2')
TRACK, WORD = 65, 50


def track(path):
    font = TTFont(path, recalcTimestamp=False)
    glyf, hmtx = font['glyf'], font['hmtx']
    space = font.getBestCmap().get(0x20)
    for name in font.getGlyphOrder():
        glyph = glyf[name]
        if glyph.numberOfContours > 0:
            glyph.coordinates.translate((-TRACK // 2, 0))
            # OVERLAP_SIMPLE is only valid on a glyph's first point; recompiling exposes the rest.
            glyph.flags = bytearray(f & ~0x40 if i else f for i, f in enumerate(glyph.flags))
    for name in font.getGlyphOrder():
        width, _ = hmtx[name]
        glyph = glyf[name]
        glyph.recalcBounds(glyf)
        cut = 0 if width == 0 else TRACK + (WORD if name == space else 0)
        hmtx[name] = (width - cut, getattr(glyph, 'xMin', 0))
    font['maxp'].maxZones = max(font['maxp'].maxZones, 1)
    font.save(path)


for weight in ('regular', 'medium', 'semibold') if given(2) else ():
    src = Path(sys.argv[2]) / f'orb-sans-{weight}.ttf'
    dest = native / f'orb_sans_{weight}.ttf'
    subset.main([str(src), '--unicodes=' + chars, '--layout-features=ccmp,locl,mark,mkmk',
                 '--name-IDs=0,1,2,3,4,5,6,13,14,16,17', '--output-file=' + str(dest)])
    track(dest)
    font = TTFont(dest, recalcTimestamp=False)
    font.flavor = 'woff2'
    font.save(web / f'orb_sans_{weight}.woff2')


if given(3):
    cjk = Path(sys.argv[3])
    number = 0
    if cjk.suffix.lower() in ('.ttc', '.otc'):
        from fontTools.ttLib import TTCollection
        number = next(i for i, f in enumerate(TTCollection(cjk).fonts) if 'CJK JP' in f['name'].getDebugName(1))
    subset.main([str(cjk), f'--font-number={number}', '--unicodes=' + ','.join(f'{ord(c):04X}' for c in KANJI),
                 '--layout-features=', '--name-IDs=*', '--notdef-outline', '--output-file=' + str(android_kanji)])
    missing = set(KANJI) - set(map(chr, TTFont(android_kanji).getBestCmap()))
    if missing:
        sys.exit(f'{android_kanji} lacks {"".join(sorted(missing))}')
