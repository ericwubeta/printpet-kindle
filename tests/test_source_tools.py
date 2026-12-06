# SPDX-License-Identifier: AGPL-3.0-only
import contextlib, importlib.util, io, json, tempfile, unittest, zipfile
from pathlib import Path

ROOT=Path(__file__).resolve().parents[1]
def load(name,file):
    spec=importlib.util.spec_from_file_location(name,ROOT/'scripts'/file);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m);return m

class SourceTools(unittest.TestCase):
    def test_catalog_is_reproducible(self):
        gen=load('colors','Generate-Colors.py')
        self.assertEqual(gen.generate(),json.loads((ROOT/'native/bambu_colors.json').read_text(encoding='utf-8')))
        self.assertEqual(len(gen.generate()),298)
    def test_scanner_rejects_runtime_and_credentials(self):
        scan=load('scan','Check-PublicSource.py')
        with tempfile.TemporaryDirectory() as folder:
            scan.ROOT=Path(folder)
            p=scan.ROOT/'screen-status.json';p.write_text('{}')
            q=scan.ROOT/'bad.json';q.write_text(json.dumps({'token':'example-of-forbidden-actual-value'}))
            self.assertEqual(len(scan.inspect([p,q])),2)
    def test_scanner_allows_only_explicit_placeholders(self):
        scan=load('scan2','Check-PublicSource.py')
        with tempfile.TemporaryDirectory() as folder:
            scan.ROOT=Path(folder);p=scan.ROOT/'credentials.example.json'
            p.write_text(json.dumps({'token':'REPLACE_ACCESS_TOKEN'}))
            self.assertEqual(scan.inspect([p]),[])
    def test_archive_list_excludes_local_but_detects_env(self):
        scan=load('scan3','Check-PublicSource.py')
        with tempfile.TemporaryDirectory() as folder:
            scan.ROOT=Path(folder);(scan.ROOT/'.local').mkdir()
            (scan.ROOT/'.local/private.json').write_text('{}');(scan.ROOT/'.env').write_text('anything')
            paths=scan.files();self.assertEqual([p.name for p in paths],['.env']);self.assertTrue(scan.inspect(paths))

    def test_only_hash_reviewed_demo_binary_is_allowed(self):
        scan=load('scan4','Check-PublicSource.py')
        original=ROOT/'examples/demo-pack/assets/fish.png'
        self.assertEqual(scan.inspect([original]),[])
        with tempfile.TemporaryDirectory() as folder:
            scan.ROOT=Path(folder)
            changed=scan.ROOT/'examples/demo-pack/assets/fish.png';changed.parent.mkdir(parents=True)
            changed.write_bytes(b'not-the-reviewed-image')
            self.assertTrue(scan.inspect([changed]))
            other=scan.ROOT/'another.png';other.write_bytes(original.read_bytes())
            self.assertTrue(scan.inspect([other]))

    def test_archive_uses_reviewed_bytes_when_files_change(self):
        scan=load('scan5','Check-PublicSource.py')
        with tempfile.TemporaryDirectory() as folder:
            scan.ROOT=Path(folder)
            checked=scan.ROOT/'README.md';checked.write_text('Reviewed source')
            original=scan.inspect
            def inspect_then_change(paths,payloads=None):
                result=original(paths,payloads)
                checked.write_text('Later unreviewed content')
                (scan.ROOT/'.env').write_text('Unreviewed secret')
                return result
            scan.inspect=inspect_then_change
            with contextlib.redirect_stdout(io.StringIO()):scan.run(write=True,archive=True)
            with zipfile.ZipFile(scan.ROOT/'.local/export/printpet-kindle-0.6.0-rc1-source.zip') as z:
                prefix='printpet-kindle-0.6.0-rc1/'
                self.assertEqual(z.read(prefix+'README.md'),b'Reviewed source')
                self.assertNotIn(prefix+'.env',z.namelist())

if __name__=='__main__':unittest.main()
