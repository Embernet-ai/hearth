#!/usr/bin/env python3
"""Builds the pinyin table of internal/web/static/inputtools.js from the Unicode Han database (Unihan.zip, Unicode License).
usage: gen-pinyin.py DIR_WITH_UNIHAN_TXT   prints the JS object body: toneless syllable -> characters, most used first.
Only characters of the General Standard Chinese Characters table (kTGHZ2013, the simplified set) are used. Order: kHanyuPinlu use count,
then kFrequency (1 most common), then code point."""
import re, sys, unicodedata
D = sys.argv[1].rstrip('/') + '/'
tg, pin, fr = {}, {}, {}
for l in open(D + 'Unihan_Readings.txt', encoding='utf8'):
    if l.startswith('#') or not l.strip():
        continue
    u, k, v = l.rstrip('\n').split('\t', 2)
    ch = chr(int(u[2:], 16))
    if k == 'kTGHZ2013':
        tg[ch] = [x.split(':')[1] for x in v.split(' ')]
    elif k == 'kHanyuPinlu':
        for p in v.split(' '):
            m = re.match(r'(\w+)\((\d+)\)', p)
            if m:
                pin[ch] = max(pin.get(ch, 0), int(m.group(2)))
for l in open(D + 'Unihan_DictionaryLikeData.txt', encoding='utf8'):
    if l.startswith('#') or not l.strip():
        continue
    u, k, v = l.rstrip('\n').split('\t', 2)
    if k == 'kFrequency':
        fr[chr(int(u[2:], 16))] = int(v)
def plain(s):
    s = unicodedata.normalize('NFD', s).replace('u\u0308', 'v')
    return ''.join(c for c in s if not unicodedata.combining(c))
rank = lambda c: (-pin.get(c, 0), fr.get(c, 9), ord(c))
tab = {}
for ch, rs in tg.items():
    for r in rs:
        s = plain(unicodedata.normalize('NFC', r))
        tab.setdefault(s, []).append(ch)
out = []
for s in sorted(tab):
    cs = sorted(set(tab[s]), key=rank)
    out.append('%s:"%s"' % (s, ''.join(cs)))
print(',\n'.join(out))
