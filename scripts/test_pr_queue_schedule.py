import unittest
from pr_queue_schedule import schedule
def node(n,parents=(),base='main',sha=None,draft=False):
    return dict(number=n,parents=list(parents),base=base,head=sha or str(n),draft=draft)
def proof(p,c,ok=True,ps=None,cs=None):
    return dict(parent=p,child=c,parent_sha=ps or str(p),child_sha=cs or str(c),verified_ancestor=ok)
class ScheduleTests(unittest.TestCase):
    def test_root_before_child(self):
        s=schedule([node(2,[1],'a'),node(1)],[proof(1,2)])
        self.assertEqual([x['number'] for x in s['ordered']],[1,2])
        self.assertEqual(s['ordered'][1]['action'],'wait-parent')
    def test_unverified_edge_is_not_ready(self):
        s=schedule([node(1),node(2,[1],'a')],[])
        self.assertEqual(s['ordered'][1]['action'],'verify-ancestry')
    def test_diverged_edge_is_blocked(self):
        s=schedule([node(1),node(2,[1],'a')],[proof(1,2,False)])
        self.assertEqual(s['ordered'][1]['action'],'reconcile-divergence')
    def test_stale_evidence_is_ignored(self):
        s=schedule([node(1,sha='new'),node(2,[1],'a')],[proof(1,2)])
        self.assertEqual(s['ordered'][1]['action'],'verify-ancestry')
    def test_unknown_base_is_not_root(self):
        s=schedule([node(1,base='gone')],[])
        self.assertEqual(s['ordered'][0]['action'],'resolve-base')
    def test_cycles_and_descendants_are_fenced(self):
        s=schedule([node(1,[2],'b'),node(2,[1],'a'),node(3,[2],'b')],[])
        self.assertEqual(s['ordered'],[])
        self.assertEqual(s['cycle_or_blocked'],[1,2,3])
    def test_draft_root_never_merge_ready(self):
        s=schedule([node(1,draft=True)],[])
        self.assertEqual(s['ordered'][0]['action'],'qualify-draft')
    def test_multiple_parents_are_ambiguous(self):
        s=schedule([node(1),node(2),node(3,[1,2],'a')],[proof(1,3),proof(2,3)])
        self.assertEqual(s['ordered'][-1]['action'],'resolve-ambiguous-parent')
    def test_missing_parent_is_rejected(self):
        with self.assertRaises(ValueError):schedule([node(1,[2],'a')],[])
    def test_convergence_holds_earlier_main_candidate(self):
        s=schedule([node(1),node(2)],[proof(1,2)])
        self.assertEqual(s['ordered'][0]['action'],'review-convergence')
        self.assertEqual(s['ordered'][0]['contained_by'],[2])
    def test_divergence_blocks_descendant(self):
        s=schedule([node(1),node(2,[1],'a'),node(3,[2],'b')],[proof(1,2,False),proof(2,3)])
        self.assertEqual(s['ordered'][-1]['action'],'blocked-by-parent')
    def test_unresolved_base_blocks_descendant(self):
        s=schedule([node(1,base='missing'),node(2,[1],'a')],[proof(1,2)])
        self.assertEqual(s['ordered'][-1]['action'],'blocked-by-parent')
    def test_root_not_automatically_ready(self):
        self.assertEqual(schedule([node(1)],[])['ordered'][0]['action'],'verify-release-gates')

class SourceBindingTests(unittest.TestCase):
    def test_preserves_original_capture_time_and_all_exact_identities(self):
        from pr_queue_schedule import bind_source
        n=node(1,sha='a'*40)
        n.update(base_sha='b'*40,base_repo='acme/a',head_repo='acme/a',head_branch='topic')
        result=bind_source('acme/a',[n],schedule([n],[]),'2026-12-02T19:35:03+00:00')
        self.assertEqual(result['generatedAt'],'2026-12-02T19:35:03+00:00')
        row=result['ordered'][0]
        self.assertEqual((row['baseSha'],row['baseRepo'],row['headRepo'],row['headRef']),('b'*40,'acme/a','acme/a','topic'))
    def test_invalid_capture_or_cross_repo_source_rejected(self):
        from pr_queue_schedule import bind_source
        n=node(1,sha='a'*40)
        n.update(base_sha='b'*40,base_repo='acme/b',head_repo='acme/a',head_branch='topic')
        with self.assertRaises(ValueError): bind_source('acme/a',[n],schedule([n],[]),'2026-12-02T19:35:03+00:00')
        n['base_repo']='acme/a'
        with self.assertRaises(ValueError): bind_source('acme/a',[n],schedule([n],[]),'not-a-time')
        with self.assertRaises(ValueError): bind_source('acme/a',[n],schedule([n],[]),'2026-12-02T19:35:03')
    def test_repo_alias_is_case_insensitive_but_preserves_ref_case(self):
        from pr_queue_schedule import bind_source
        n=node(1,sha='a'*40)
        n.update(base_sha='b'*40,base_repo='acme/a',head_repo='acme/a',head_branch='Topic')
        result=bind_source('ACME/A',[n],schedule([n],[]),'2026-12-02T19:35:03+00:00')
        self.assertEqual(result['ordered'][0]['headRef'],'Topic')

if __name__=='__main__':unittest.main()
