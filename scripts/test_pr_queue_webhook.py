import hashlib,hmac,tempfile,unittest
from pathlib import Path
from pr_queue_evidence import EvidenceQueue,canonical
A,B,C="a"*40,"b"*40,"c"*40
R="example/repo"
K={"intake":b"fixture intake key"*4,"reconciler":b"fixture reconcile key"*4,"observer":b"fixture observer key"*4}
class WebhookTests(unittest.TestCase):
    def setUp(self):
        t=tempfile.TemporaryDirectory(); self.addCleanup(t.cleanup)
        self.q=EvidenceQueue(Path(t.name)/"queue.db",{R},K,clock=lambda:100)
        self.event={"source":"github","event_type":"pull_request","delivery_id":"delivery-1","repository_id":"repo-uuid",
          "payload":{"action":"synchronize","number":7,"repository":{"full_name":R},"pull_request":{"draft":False,
             "base":{"ref":"main","sha":A,"repo":{"full_name":R}},
             "head":{"ref":"topic","sha":B,"repo":{"full_name":R}}}}}
        self.plan={"number":7,"head":B,"base":"main","draft":False,"action":"verify-release-gates","baseSha":A,
          "baseRepo":R,"headRepo":R,"headRef":"topic"}
    def sign(self,x): return hmac.new(K[x["issuer"]],canonical(x),hashlib.sha256).hexdigest()
    def envelope(self,**kw):
        return dict({"issuer":"intake","nonce":"delivery-1","issued":90,"expires":110,"kind":"webhook","repo":R,
          "number":7,"baseSha":A,"head":B,"base":"main","action":"verify-release-gates","draft":False,
          "eventDigest":hashlib.sha256(canonical(self.event)).hexdigest(),"planDigest":hashlib.sha256(canonical(self.plan)).hexdigest()},**kw)
    def admit(self,x=None):
        x=x or self.envelope()
        return self.q.admit_webhook(self.event,self.plan,x,self.sign(x),{"repo-uuid":R})
    def test_real_shape_and_idempotency(self):
        self.assertEqual(self.admit(),self.admit()); self.assertEqual(self.q.count(),1)
    def test_unsigned_raw_queue_api_rejected(self):
        with self.assertRaises(ValueError): self.q.enqueue("raw",R,7,A,B)
        self.admit(); j=self.q.claim(R)
        with self.assertRaises(ValueError): self.q.finish(j["id"],j["token"],A,B)
        self.assertEqual(self.q.state(j["id"]),"running")
    def test_event_changed_after_signature_rejected(self):
        x=self.envelope(); self.event["payload"]["pull_request"]["head"]["sha"]=C
        with self.assertRaises(ValueError): self.admit(x)
    def test_signed_wrong_repository_mapping_rejected(self):
        x=self.envelope()
        with self.assertRaises(ValueError): self.q.admit_webhook(self.event,self.plan,x,self.sign(x),{"repo-uuid":"other/repo"})
    def test_signed_event_with_different_head_rejected(self):
        self.event["payload"]["pull_request"]["head"]["sha"]=C
        with self.assertRaises(ValueError): self.admit()
    def test_signed_closed_event_rejected(self):
        self.event["payload"]["action"]="closed"
        with self.assertRaises(ValueError): self.admit()
    def test_signed_plan_from_fork_rejected(self):
        self.plan["headRepo"]="other/repo"
        with self.assertRaises(ValueError): self.admit()
    def test_authenticated_completion(self):
        self.admit(); j=self.q.claim(R)
        x={"issuer":"observer","nonce":"obs-1","issued":95,"expires":110,"kind":"observe","repo":R,"number":7,
           "baseSha":A,"head":B,"job":j["id"],"claim":hashlib.sha256(j["token"].encode()).hexdigest(),
           "observedBase":A,"observedHead":B}
        self.assertEqual(self.q.observe(x,self.sign(x)),"observed")
        self.assertEqual(self.q.observe(x,self.sign(x)),"observed")
        self.assertEqual(self.q.state(j["id"]),"observed")
