import hashlib,hmac,json,tempfile,unittest,subprocess,sys
from pathlib import Path
from pr_queue_evidence import EvidenceQueue, canonical
from pr_queue_schedule import schedule,bind_source
A,B,C="a"*40,"b"*40,"c"*40
R="example/repo"
K={"intake":b"fixture intake key"*4,"reconciler":b"fixture reconcile key"*4,"observer":b"fixture observer key"*4}
class EvidenceTests(unittest.TestCase):
    def setUp(self):
        t=tempfile.TemporaryDirectory()
        self.addCleanup(t.cleanup)
        self.path=Path(t.name)/"queue.db"
        self.q=EvidenceQueue(self.path,{R},K,clock=lambda:100)
    def sign(self,x):
        return hmac.new(K[x["issuer"]],canonical(x),hashlib.sha256).hexdigest()
    def envelope(self,**kw):
        return dict({"issuer":"intake","nonce":"n1","issued":90,"expires":110,
         "kind":"intake","repo":R,"number":7,"baseSha":A,"head":B,
         "base":"main","action":"verify-release-gates","draft":False},**kw)
    def admit(self,x=None):
        x=x or self.envelope()
        return self.q.admit(x,self.sign(x))
    def recovery(self,j,**kw):
        return dict({"issuer":"reconciler","nonce":"recovery1","issued":95,"expires":110,
        "kind":"recover","repo":R,"number":7,"baseSha":A,"head":B,
        "job":j["id"],"claim":hashlib.sha256(j["token"].encode()).hexdigest(),
        "observedBase":A,"observedHead":B,"noMutation":True},**kw)
    def test_actual_scheduler_row_admitted(self):
        n={"number":7,"head":B,"base":"main","draft":False,"parents":[],
            "base_sha":A,"base_repo":R,"head_repo":R,"head_branch":"work"}
        row=bind_source(R,[n],schedule([n],[]),"2026-12-05T12:00:00Z")["ordered"][0]
        x=self.envelope(**{k:row[k] for k in ("number","head","base","draft","baseSha","action")})
        self.assertEqual(self.admit(x),self.admit(x))
    def test_bad_signature_and_tamper_fail(self):
        x=self.envelope()
        sig=self.sign(x); x["head"]=C
        with self.assertRaises(ValueError): self.q.admit(x,sig)
        self.assertEqual(self.q.count(),0)
    def test_expired_or_future_evidence_rejected(self):
        for x in [self.envelope(expires=99), self.envelope(issued=101)]:
            with self.assertRaises(ValueError): self.admit(x)
    def test_draft_stacked_or_noneligible_plan_rejected(self):
        for x in [self.envelope(draft=True),self.envelope(base="other"),self.envelope(action="wait-parent")]:
            with self.assertRaises(ValueError): self.admit(x)
    def test_role_confusion_rejected(self):
        with self.assertRaises(ValueError): self.admit(self.envelope(issuer="reconciler"))
    def test_nonce_equivocation_rejected(self):
        self.admit()
        with self.assertRaises(ValueError): self.admit(self.envelope(head=C))
    def test_recovery_fences_old_claim(self):
        self.admit(); j=self.q.claim(R)
        x=self.recovery(j); self.assertEqual(self.q.recover(x,self.sign(x)),"queued")
        j2=self.q.claim(R); self.assertNotEqual(j["token"],j2["token"])
        with self.assertRaises(ValueError): self.q.finish(j["id"],j["token"],A,B)
        self.assertEqual(self.q.recover(x,self.sign(x)),"queued")
        self.assertEqual(self.q.state(j2["id"]),"running")
    def test_recovery_observed_drift_stales(self):
        self.admit(); j=self.q.claim(R); x=self.recovery(j,observedHead=C)
        self.assertEqual(self.q.recover(x,self.sign(x)),"stale")
        self.assertIsNone(self.q.claim(R))
    def test_unverified_mutation_never_releases(self):
        self.admit(); j=self.q.claim(R); x=self.recovery(j,noMutation=False)
        with self.assertRaises(ValueError): self.q.recover(x,self.sign(x))
        self.assertEqual(self.q.state(j["id"]),"running")
    def test_recovery_wrong_claim_rejected(self):
        self.admit(); j=self.q.claim(R); x=self.recovery(j,claim="0"*64)
        with self.assertRaises(ValueError): self.q.recover(x,self.sign(x))
        self.assertEqual(self.q.state(j["id"]),"running")
    def test_abrupt_process_exit_leaves_claim_recoverable(self):
        self.admit()
        code="from pr_queue_controller import Queue;import sys,json,os; q=Queue(sys.argv[1],{'example/repo'});print(json.dumps(q.claim('example/repo')),flush=True);os._exit(23)"
        p=subprocess.run([sys.executable,"-c",code,str(self.path)],capture_output=True,text=True,cwd=Path(__file__).resolve().parent)
        self.assertEqual(p.returncode,23); j=json.loads(p.stdout)
        self.assertIsNone(self.q.claim(R))
        x=self.recovery(j)
        self.assertEqual(self.q.recover(x,self.sign(x)),"queued")
        self.assertIsNotNone(self.q.claim(R))
