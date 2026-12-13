#!/usr/bin/env python3
# SPDX-License-Identifier: AGPL-3.0-only
"""Source-only review scan/manifest/archive. No uploads, account access, or device I/O."""
import argparse, hashlib, json, re, zipfile
from pathlib import Path

ROOT=Path(__file__).resolve().parents[1]
SKIP={'.git','.local','dist','__pycache__'}
ALLOWED={'.md','.go','.mod','.sum','.s','.tmpl','.json','.ps1','.py','.sh','.txt','.sha256'}
SPECIAL={'.gitignore','.gitattributes','LICENSE','PATENTS','AUTHORS','CONTRIBUTORS'}
MANIFEST='SOURCE_MANIFEST.sha256'
PUBLIC_ASSETS={'examples/demo-pack/assets/fish.png':'05636316b39479105ecd03257c60b971a6e9af1cf07d5b36f9e5e1e7c7e060f3'}

def files():
    return sorted((p for p in ROOT.rglob('*') if p.is_file() and not (set(p.relative_to(ROOT).parts)&SKIP)),key=lambda p:p.relative_to(ROOT).as_posix())

def unsafe_path(p):
    current=p
    while current!=ROOT:
        info=current.lstat()
        if current.is_symlink() or getattr(info,'st_file_attributes',0)&0x400:return True
        if current.parent==current:return True
        current=current.parent
    return False

def inspect(paths,payloads=None):
    issues=[]
    for p in paths:
        rel=p.relative_to(ROOT).as_posix()
        if unsafe_path(p):issues.append((rel,'symlink/reparse path'));continue
        raw=payloads[rel] if payloads is not None else p.read_bytes()
        if rel in PUBLIC_ASSETS:
            if hashlib.sha256(raw).hexdigest()!=PUBLIC_ASSETS[rel]:issues.append((rel,'unreviewed public asset change'))
            continue
        if p.name not in SPECIAL and p.suffix not in ALLOWED:
            issues.append((rel,'unexpected file type'))
        if p.name in {'identity.json','bambu-import.json','last-run.json','screen-status.json','weather-cache.json','.env','.bambu_token'} or p.name.endswith('.private.json'):
            issues.append((rel,'private/runtime filename'))
        try:text=raw.decode('utf-8-sig')
        except UnicodeError:issues.append((rel,'non-text/binary'));continue
        if re.search(r'-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----',text):issues.append((rel,'private key'))
        if re.search(r'\b(?:gh[pousr]_[A-Za-z0-9]{24,}|github_pat_[A-Za-z0-9_]{30,}|sk-[A-Za-z0-9_-]{24,})\b',text):issues.append((rel,'credential-shaped value'))
        if re.search(r'\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b',text):issues.append((rel,'JWT-shaped value'))
        if re.search(r'[A-Za-z]:\\(?:Users|Codex workspace|TRAE workspace)\\',text):issues.append((rel,'private machine path'))
        for value in re.findall(r'"(?:token|accessToken|serial|username)"\s*:\s*"([^"\n]+)"',text):
            if not value.startswith(('REPLACE_','SECRET_TEST_','PRIVATE_SENTINEL','TEST_')):
                issues.append((rel,'non-placeholder credential field'))
    return issues

def digest(p):return hashlib.sha256(p.read_bytes()).hexdigest()

def run(write=False,archive=False):
    paths=files()
    if any(unsafe_path(p) for p in paths):raise SystemExit('Symlink/reparse path in source; refusing export')
    # Review, manifest and ZIP use the same bytes; later filesystem changes
    # cannot insert unreviewed files or swap a checked payload.
    payloads={p.relative_to(ROOT).as_posix():p.read_bytes() for p in paths}
    issues=inspect(paths,payloads)
    if issues:
        for path,reason in issues:print(path+': '+reason)
        raise SystemExit('Source review failed; secret values are never printed')
    rows={name:hashlib.sha256(raw).hexdigest() for name,raw in payloads.items() if name!=MANIFEST}
    manifest=ROOT/MANIFEST
    if write:
        payloads[MANIFEST]=''.join(h+'  '+n+'\n' for n,h in rows.items()).encode('utf-8')
        manifest.write_bytes(payloads[MANIFEST])
    else:
        if not manifest.exists():raise SystemExit('Missing manifest; inspect changes then --write-manifest')
        expected={line.split('  ',1)[1]:line.split('  ',1)[0] for line in payloads[MANIFEST].decode('utf-8').splitlines()}
        if rows!=expected:raise SystemExit('Source manifest mismatch (changed, missing, or added file)')
    if archive:
        dest=ROOT/'.local/export/printpet-kindle-0.7.0-rc1-source.zip';dest.parent.mkdir(parents=True,exist_ok=True)
        with zipfile.ZipFile(dest,'w',zipfile.ZIP_DEFLATED) as z:
            for name,raw in sorted(payloads.items()):
                info=zipfile.ZipInfo('printpet-kindle-0.7.0-rc1/'+name,(2026,12,13,0,0,0))
                info.compress_type=zipfile.ZIP_DEFLATED;info.external_attr=0o100644<<16
                z.writestr(info,raw)
        print('Source-only archive SHA256:',digest(dest))
    print(json.dumps({'source_files':len(payloads),'privacy_pattern_findings':0,'manifest':'verified','scope':'working source only; not a guarantee of absence of all private data'},ensure_ascii=False))

if __name__=='__main__':
    parser=argparse.ArgumentParser();parser.add_argument('--write-manifest',action='store_true');parser.add_argument('--archive',action='store_true');args=parser.parse_args()
    run(args.write_manifest,args.archive)
