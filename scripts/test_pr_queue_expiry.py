import contextlib,hashlib,hmac,pathlib,sys,tempfile,unittest

from pr_queue_evidence import EvidenceQueue,canonical
R='example/repo'; A='a'*40; B='b'*40
K={'intake':b'fixture intake'*4,'observer':b'fixture observer'*4,'reconciler':b'fixture reconciliation'*4}
class Clock:
    now=100
    def __call__(self):return self.now
class ExpiryTests(unittest.TestCase):
    def setUp(self):
        t=tempfile.TemporaryDirectory(); self.addCleanup(t.cleanup)
        self.clock=Clock(); self.q=EvidenceQueue(pathlib.Path(t.name)/'db',{R},K,clock=self.clock)
    def envelope(self):
        return {'issuer':'intake','nonce':'n1','issued':95,'expires':101,'kind':'intake','repo':R,'number':7,'baseSha':A,'head':B,'base':'main','action':'verify-release-gates','draft':False}
    def signature(self,x):return hmac.new(K[x['issuer']],canonical(x),hashlib.sha256).hexdigest()
    def advance_on_lock(self):
        original=self.q.tx
        @contextlib.contextmanager
        def delayed():
            with original() as db:
                self.clock.now=102
                yield db
        self.q.tx=delayed
    def test_expired_before_transactional_admission_rejected(self):
        x=self.envelope(); self.advance_on_lock()
        with self.assertRaises(ValueError): self.q.admit(x,self.signature(x))
        self.assertEqual(self.q.count(),0)
    def test_expired_before_completion_rejected(self):
        x=self.envelope(); self.q.admit(x,self.signature(x)); j=self.q.claim(R)
        x={'issuer':'observer','nonce':'o1','issued':95,'expires':101,'kind':'observe','repo':R,'number':7,'baseSha':A,'head':B,'job':j['id'],'claim':hashlib.sha256(j['token'].encode()).hexdigest(),'observedBase':A,'observedHead':B}
        self.advance_on_lock()
        with self.assertRaises(ValueError): self.q.observe(x,self.signature(x))
        self.assertEqual(self.q.state(j['id']),'running')
    def test_expired_before_recovery_rejected(self):
        x=self.envelope(); self.q.admit(x,self.signature(x)); j=self.q.claim(R)
        x={'issuer':'reconciler','nonce':'r1','issued':95,'expires':101,'kind':'recover','repo':R,'number':7,'baseSha':A,'head':B,'job':j['id'],'claim':hashlib.sha256(j['token'].encode()).hexdigest(),'observedBase':A,'observedHead':B,'noMutation':True}
        self.advance_on_lock()
        with self.assertRaises(ValueError): self.q.recover(x,self.signature(x))
        self.assertEqual(self.q.state(j['id']),'running')
if __name__=='__main__':unittest.main(verbosity=2)
