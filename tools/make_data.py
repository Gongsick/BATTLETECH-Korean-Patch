#!/usr/bin/env python3
"""배포 데이터 만들기 (관리자용).

원본 프랑스어 언어 파일과 완성된 한글 csv를 비교해, 바뀐 줄만
'키의 sha256 앞 16자리 → 한국어' 형태로 담는다. 원본 게임 텍스트와 키는 담지 않는다
(게임에 없는 콜사인 추가 줄만 키를 그대로 담는다).

사용: python3 make_data.py <원본 strings_fr-FR.csv> <한글 csv> <subtitles 폴더> <버전> <출력 .json.gz>
"""
import csv, gzip, hashlib, json, os, sys

csv.field_size_limit(10**9)
orig_p, ko_p, sub_dir, version, out_p = sys.argv[1:6]
load = lambda p: list(csv.reader(open(p, encoding='utf-8', newline='')))
orig = {r[0]: r[1] for r in load(orig_p)[1:] if len(r) > 1}
H = lambda k: hashlib.sha256(k.encode('utf-8')).hexdigest()[:16]
entries, add = {}, []
for r in load(ko_p)[1:]:
    k, v = r[0], r[1]
    if k in orig:
        if v != orig[k]:
            entries[H(k)] = v
    else:
        add.append([k, v])
subs = {}
for n in sorted(os.listdir(sub_dir)):
    if n.endswith('-French.srt'):
        subs[n] = open(os.path.join(sub_dir, n), encoding='utf-8', newline='').read()
d = {'format': 1, 'version': version, 'game': 'BATTLETECH 1.9.1', 'hash': 'sha256-16',
     'entries': entries, 'add': add, 'subtitles': subs}
raw = json.dumps(d, ensure_ascii=False, separators=(',', ':')).encode('utf-8')
open(out_p, 'wb').write(gzip.compress(raw, 9, mtime=0))
print(f'entries={len(entries)} add={len(add)} subtitles={len(subs)} '
      f'sha256={hashlib.sha256(open(out_p, "rb").read()).hexdigest()}')
