#!/usr/bin/env python3
"""Regenerate the clients' fonts from Iosevka 27.3.5's hinted ttf-iosevka-term-curly release.

Run with fonttools[woff] installed, passing the extracted ttf directory. Keep the hints and
accent positioning, but not programming ligatures or alternate alphabets: code and terminal
output must use the same cells as the editor. WOFF2 is the same subset compressed for Web.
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
for weight in ('regular', 'medium', 'semibold', 'bold'):
    src = Path(sys.argv[1]) / f'iosevka-term-curly-{weight}.ttf'
    dest = native / f'iosevka_{weight}.ttf'
    subset.main([str(src), '--unicodes=' + chars, '--layout-features=ccmp,locl,mark,mkmk',
                 '--name-IDs=0,1,2,3,4,5,6,13,14,16,17', '--output-file=' + str(dest)])
    font = TTFont(dest, recalcTimestamp=False)
    font.flavor = 'woff2'
    font.save(web / f'iosevka_{weight}.woff2')
