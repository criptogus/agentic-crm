#!/usr/bin/env python3
import subprocess
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).with_name('agent_doc_tools_check.py')

class AgentDocsTest(unittest.TestCase):
    def test_registered_stale_and_history(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            subprocess.run(['git', 'init', '-q', tmp], check=True)
            (root / 'internal/agent').mkdir(parents=True)
            (root / 'internal/agent/roles.go').write_text('Name:        "crm_manager",')
            (root / 'internal/agent/mcp.go').write_text('register[X](server, call, "crm_status", "status")')
            (root / 'docs/releases').mkdir(parents=True)
            (root / 'docs/REFERENCE.md').write_text('`crm_old`')
            (root / 'CHANGELOG.md').write_text('`crm_old`')
            (root / 'docs/releases/old.md').write_text('`crm_old`')
            doc = root / 'docs/current.md'
            doc.write_text('`crm_status` `mcp__agentic-crm__crm_status` role `crm_manager`')
            subprocess.run(['git', '-C', tmp, 'add', '-A'], check=True)
            run = lambda: subprocess.run(['python3', str(SCRIPT), '--root', str(root)], capture_output=True, text=True)
            self.assertEqual(run().returncode, 0)
            doc.write_text('`crm_stale`')
            untracked = root / 'docs/untracked.md'
            untracked.write_text('`crm_untracked_stale`')
            result = run()
            self.assertNotEqual(result.returncode, 0)
            self.assertIn('crm_stale', result.stdout + result.stderr)

if __name__ == '__main__': unittest.main()
