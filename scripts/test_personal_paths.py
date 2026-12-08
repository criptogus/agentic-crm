#!/usr/bin/env python3
import subprocess
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).with_name('check_personal_paths.py')

class PersonalPathsTest(unittest.TestCase):
    def test_tracked_text_and_exceptions(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            subprocess.run(['git', 'init', '-q', tmp], check=True)
            tracked = root / 'tracked.txt'
            tracked.write_text('https://example.test/home/alice\n' + '/home/' + '<name>/file\n' + '/Users/' + 'you/file\n')
            (root / 'binary').write_bytes(b'\x00' + b'/home/' + b'alice/file')
            (root / 'untracked').write_text('/home/' + 'alice/file')
            subprocess.run(['git', '-C', tmp, 'add', 'tracked.txt', 'binary'], check=True)
            run = lambda: subprocess.run(['python3', str(SCRIPT), '--root', tmp], capture_output=True, text=True)
            self.assertEqual(run().returncode, 0)
            for path in ['/home/' + 'alice/file', '/Users/' + 'alice', 'C:\\Users\\' + 'alice\\file']:
                tracked.write_text(path + '\n')
                self.assertNotEqual(run().returncode, 0, path)

if __name__ == '__main__': unittest.main()
