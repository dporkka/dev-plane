import unittest
from policy import placement, retention
class PolicyTests(unittest.TestCase):
    def test_denied_worker_never_selected(self):
        self.assertEqual(placement([dict(name="fast",admitted=False,cpu=64,ram=100,free=100,locality=1)],2,4,10),[])
    def test_unknown_admission_never_selected(self):
        self.assertEqual(placement([dict(name="unknown",cpu=64,ram=100,free=100,locality=1)],2,4,10),[])
    def test_workload_reserve_and_locality(self):
        a=dict(name="a",admitted=True,cpu=4,ram=8,free=40,locality=0)
        b=dict(name="b",admitted=True,cpu=4,ram=8,free=40,locality=1)
        c=dict(name="c",admitted=True,cpu=8,ram=3,free=100,locality=1)
        self.assertEqual(placement([a,b,c],2,4,10),["b","a"])
    def test_retention_only_verified_disposable(self):
        items=[dict(id="safe",bytes=8,age_days=20,verified=True,active=False,protected=False,kind="cargo-incremental"),dict(id="evidence",bytes=80,age_days=99,verified=True,active=False,protected=True,kind="cargo-incremental"),dict(id="active",bytes=90,age_days=99,verified=True,active=True,protected=False,kind="pnpm-dlx"),dict(id="unknown",bytes=90,age_days=99,active=False,protected=False,kind="pnpm-dlx")]
        self.assertEqual(retention(items,10),["safe"])
    def test_no_cleanup_under_budget(self):
        self.assertEqual(retention([dict(id="safe",bytes=8,age_days=20,verified=True,active=False,protected=False,kind="cargo-incremental")],10),[])
    def test_recent_or_shared_never_evicted(self):
        self.assertEqual(retention([dict(id="new",bytes=100,age_days=1,verified=True,active=False,protected=False,kind="pnpm-dlx"),dict(id="shared",bytes=100,age_days=99,verified=True,active=False,protected=False,kind="shared-cache")],10),[])
    def test_oldest_first_until_budget(self):
        a=dict(id="a",bytes=8,age_days=21,verified=True,active=False,protected=False,kind="cargo-incremental")
        b=dict(id="b",bytes=8,age_days=28,verified=True,active=False,protected=False,kind="cargo-incremental")
        self.assertEqual(retention([a,b],8),["b"])
if __name__ == "__main__": unittest.main()
