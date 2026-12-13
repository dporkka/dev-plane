import json
import os
import pathlib
import subprocess
import tempfile
import unittest

from pr_queue_advisory import build_advisory_plan

REPO = 'acme/example'
STAMP = '2026-12-04T12:00:00+00:00'


class AdvisoryPlanTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = pathlib.Path(tmp.name)
        self.checkout = self.root / 'git'
        self.checkout.mkdir()
        env = {k:v for k,v in os.environ.items() if not k.startswith('GIT_')}
        def git(*args, stdin=None):
            return subprocess.check_output(
                ['git','-C',str(self.checkout),*args], input=stdin, text=True,
                env=env).strip()
        git('init','-q')
        git('config','user.name','Fixture')
        git('config','user.email','fixture@example.invalid')
        git('remote','add','origin','https://github.com/acme/example.git')
        tree=git('mktree',stdin='')
        base=git('commit-tree',tree,'-m','base')
        ancestor=git('commit-tree',tree,'-p',base,'-m','ancestor')
        child=git('commit-tree',tree,'-p',ancestor,'-m','child')
        self.inv=self.root/'inventory'
        self.inv.mkdir()
        self.row=dict(repo=REPO,count=3)
        self.nodes=[dict(number=n,head=h,head_repo=REPO,head_branch='topic-'+str(n),
                         base='main',base_sha=base,base_repo=REPO,draft=True,
                         parents=[]) for n,h in enumerate((ancestor,child,child),1)]
        self.write_inventory()
        self.out=self.root/'plan'

    def write_inventory(self):
        (self.inv/'summary.json').write_text(json.dumps(dict(timestamp=STAMP,repositories=[self.row])))
        (self.inv/'acme__example.json').write_text(json.dumps(dict(summary=self.row,nodes=self.nodes)))
        (self.inv/'priority-ancestry.json').write_text('[]')

    def test_advisory_plan_never_modifies_existing_schedule_authority(self):
        original={p.name:p.read_bytes() for p in self.inv.iterdir()}
        summary=build_advisory_plan(self.inv,[(REPO,self.checkout)],self.out)
        self.assertEqual(summary['capturedAt'],STAMP)
        self.assertFalse(summary['mutation_authorized'])
        self.assertEqual(summary['repositories'][0]['contained'],1)
        self.assertEqual(summary['repositories'][0]['same_head_groups'],1)
        plan=json.loads((self.out/'integration-plan.json').read_text())
        self.assertTrue(all(row['action']=='qualify-draft' for row in plan['repositories'][0]['ordered']))
        report=json.loads((self.out/'acme__example.duplicates.json').read_text())
        self.assertEqual(len(report['proofs']),2)
        self.assertEqual({p.name:p.read_bytes() for p in self.inv.iterdir()},original)

    def test_real_ancestry_never_overrides_negative_or_stale_dependency_evidence(self):
        from pr_queue_schedule import main as schedule_main

        parent, child = self.nodes[:2]
        parent['draft'] = child['draft'] = False
        child.update(base=parent['head_branch'], base_sha=parent['head'],
                     parents=[parent['number']])
        self.write_inventory()
        for label, parent_sha, verified, expected in (
            ('negative', parent['head'], False, 'reconcile-divergence'),
            ('stale', 'f'*40, True, 'verify-ancestry'),
        ):
            with self.subTest(evidence=label):
                evidence = dict(repo=REPO, parent=parent['number'],
                                child=child['number'], parent_sha=parent_sha,
                                child_sha=child['head'], verified_ancestor=verified)
                (self.inv/'priority-ancestry.json').write_text(json.dumps([evidence]))
                original = {p.name:p.read_bytes() for p in self.inv.iterdir()}
                baseline = self.root/('baseline-'+label)
                baseline.mkdir()
                schedule_main(self.inv, baseline)
                out = self.root/('advisory-'+label)
                summary = build_advisory_plan(self.inv, [(REPO, self.checkout)], out)
                self.assertFalse(summary['mutation_authorized'])
                self.assertEqual((out/'integration-plan.json').read_bytes(),
                                 (baseline/'integration-plan.json').read_bytes())
                plan = json.loads((out/'integration-plan.json').read_text())
                ordered = {row['number']:row for row in plan['repositories'][0]['ordered']}
                self.assertEqual(ordered[child['number']]['action'], expected)
                report = json.loads((out/'acme__example.duplicates.json').read_text())
                self.assertIn(dict(repo=REPO, parent=parent['number'],
                                   child=child['number'], parent_sha=parent['head'],
                                   child_sha=child['head'], verified_ancestor=True),
                              report['proofs'])
                self.assertEqual({p.name:p.read_bytes() for p in self.inv.iterdir()},
                                 original)

    def test_missing_objects_no_completed_plan_or_summary(self):
        self.nodes[1]['head']='f'*40
        self.write_inventory()
        with self.assertRaises(ValueError):
            build_advisory_plan(self.inv,[(REPO,self.checkout)],self.out)
        self.assertFalse((self.out/'advisory-summary.json').exists())
        self.assertFalse((self.out/'integration-plan.json').exists())

    def test_duplicate_or_incomplete_mapping_fails_before_writes(self):
        for mapping in ([],[(REPO,self.checkout),(REPO.upper(),self.checkout)],
                        [('acme/other',self.checkout)]):
            with self.subTest(mapping=mapping):
                with self.assertRaises(ValueError):
                    build_advisory_plan(self.inv,mapping,self.out)
                self.assertFalse(self.out.exists())

    def test_existing_output_is_not_overwritten(self):
        self.out.mkdir()
        marker=self.out/'marker'
        marker.write_text('preserve')
        with self.assertRaises(FileExistsError):
            build_advisory_plan(self.inv,[(REPO,self.checkout)],self.out)
        self.assertEqual(marker.read_text(),'preserve')


if __name__=='__main__':
    unittest.main()
