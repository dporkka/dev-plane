import json
import os
import pathlib
import subprocess
import tempfile
import unittest
from unittest.mock import patch

from pr_queue_duplicates import analyze, load_inventory

REPO = 'acme/example'


class DuplicateTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = pathlib.Path(self.tmp.name)
        self.repo = self.root / 'repo'
        self.repo.mkdir()
        self.git('init', '-q')
        self.git('config', 'user.name', 'Fixture')
        self.git('config', 'user.email', 'fixture@example.invalid')
        self.git('remote', 'add', 'origin', 'https://github.com/acme/example.git')
        self.tree = self.git('mktree', stdin='')
        self.base = self.commit('base')
        self.a = self.commit('a', self.base)
        self.b = self.commit('b', self.base)
        self.merge = self.commit('merge', self.a, self.b)
        self.other = self.commit('other', self.base)

    def git(self, *args, stdin=None):
        env = {k: v for k, v in os.environ.items() if not k.startswith('GIT_')}
        return subprocess.check_output(['git', '-C', str(self.repo), *args],
                                       input=stdin, text=True, env=env).strip()

    def commit(self, msg, *parents):
        return self.git('commit-tree', self.tree,
                        *(part for p in parents for part in ('-p', p)), '-m', msg)

    def node(self, n, head, base='main'):
        return dict(number=n, head=head, head_repo=REPO, head_branch='topic-'+str(n),
                    base=base, base_repo=REPO, base_sha=self.base)

    def test_fixture_git_ignores_inherited_repository_location(self):
        victim = self.root / 'unrelated'
        victim.mkdir()
        clean_env = {k: v for k, v in os.environ.items() if not k.startswith('GIT_')}
        def victim_git(*args):
            return subprocess.check_output(['git', '-C', str(victim), *args],
                                           env=clean_env, text=True).strip()
        victim_git('init', '-q')
        victim_git('config', 'user.name', 'Unrelated sentinel')
        with patch.dict(os.environ, {'GIT_DIR': str(victim / '.git'),
                                     'GIT_WORK_TREE': str(victim)}):
            self.git('config', 'user.name', 'Fixture only')
        self.assertEqual(victim_git('config', 'user.name'), 'Unrelated sentinel')
        self.assertEqual(self.git('config', 'user.name'), 'Fixture only')

    def test_real_merge_ancestry_exact_head_duplicates_and_unrelated_tip(self):
        nodes = [self.node(1,self.a), self.node(2,self.b,'topic-1'),
                 self.node(3,self.merge), self.node(4,self.merge),
                 self.node(5,self.other)]
        report = analyze(REPO, nodes, self.repo)
        self.assertEqual(report['same_head_groups'], [
            {'head': self.merge, 'numbers':[3,4]}])
        self.assertEqual(report['maximal_head_groups'], sorted([
            {'head':self.merge,'numbers':[3,4]},
            {'head':self.other,'numbers':[5]}], key=lambda x:x['numbers']))
        self.assertEqual(report['contained_by'], [
            {'number':1,'head':self.a,'descendants':[3,4]},
            {'number':2,'head':self.b,'descendants':[3,4]}])
        self.assertEqual(len(report['proofs']),4)
        self.assertTrue(all(p['verified_ancestor'] is True for p in report['proofs']))
        self.assertFalse(report['mutation_authorized'])

    def test_missing_commit_and_cross_repo_fail_closed(self):
        with self.assertRaises(ValueError):
            analyze(REPO,[self.node(1,'f'*40)],self.repo)
        wrong = self.node(1,self.a)
        wrong['base_repo'] = 'acme/other'
        with self.assertRaises(ValueError):
            analyze(REPO,[wrong],self.repo)
        self.git('remote','set-url','origin','https://github.com/acme/other.git')
        with self.assertRaises(ValueError):
            analyze(REPO,[self.node(1,self.a)],self.repo)

    def test_duplicate_number_and_graph_limit_fail_closed(self):
        with self.assertRaises(ValueError):
            analyze(REPO,[self.node(1,self.a),self.node(1,self.b)],self.repo)
        with self.assertRaises(ValueError):
            analyze(REPO,[self.node(1,self.merge)],self.repo,max_commits=2)

    def test_shallow_and_grafted_graph_rejected(self):
        shallow=self.repo/'.git'/'shallow'
        shallow.write_text(self.merge+'\n')
        with self.assertRaises(ValueError):
            analyze(REPO,[self.node(1,self.merge)],self.repo)
        shallow.unlink()
        grafts=self.repo/'.git'/'info'/'grafts'
        grafts.parent.mkdir(parents=True, exist_ok=True)
        grafts.write_text(self.merge+'\n')
        with self.assertRaises(ValueError):
            analyze(REPO,[self.node(1,self.merge)],self.repo)

    def test_capture_identity_and_count_must_match(self):
        inventory=self.root/'inventory'
        inventory.mkdir()
        row=dict(repo=REPO,count=1)
        (inventory/'summary.json').write_text(json.dumps(dict(
            timestamp='2026-12-04T12:00:00+00:00',repositories=[row])))
        path=inventory/'acme__example.json'
        path.write_text(json.dumps(dict(summary=row,nodes=[self.node(1,self.a)])))
        nodes, stamp=load_inventory(inventory,REPO)
        self.assertEqual(nodes[0]['head'],self.a)
        self.assertEqual(stamp,'2026-12-04T12:00:00+00:00')
        path.write_text(json.dumps(dict(summary=row,nodes=[])))
        with self.assertRaises(ValueError):
            load_inventory(inventory,REPO)


if __name__=='__main__':
    unittest.main()
