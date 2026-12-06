#!/usr/bin/env python3
# SPDX-License-Identifier: AGPL-3.0-only
"""Rebuild the catalog from the complete, licensed input shipped with this source."""
import argparse, hashlib, json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
EXPECTED = '5af6c01befa0a3cd67b604869671ce05a1caf4df2bf473df644554ce98d559b4'

def generate():
    raw = (ROOT/'third_party/bambustudio/filaments_color_codes.json').read_bytes()
    if hashlib.sha256(raw).hexdigest() != EXPECTED:
        raise ValueError('Catalog input checksum mismatch; review provenance before updating')
    rows = json.loads(raw.decode('utf-8-sig'))['data']
    return [dict(id=r['fila_id'],rgba=r['fila_color'][0].lstrip('#').upper(),zh=r['fila_color_name']['zh'],material=r['fila_type'])
            for r in rows if r.get('fila_color_type')=='单色' and len(r.get('fila_color',[]))==1 and r.get('fila_color_name',{}).get('zh')]

if __name__=='__main__':
    parser=argparse.ArgumentParser(); parser.add_argument('--check',action='store_true'); args=parser.parse_args()
    rows=generate(); target=ROOT/'native/bambu_colors.json'
    if args.check:
        if json.loads(target.read_text(encoding='utf-8-sig'))!=rows: raise SystemExit('Derived catalog mismatch')
    else: target.write_bytes((json.dumps(rows,ensure_ascii=False,separators=(',',':'))+'\n').encode('utf-8'))
    print('Catalog verified:',len(rows),'entries')
