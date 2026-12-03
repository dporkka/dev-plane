import unittest
from placement_contract import rank
class PlacementTests(unittest.TestCase):
 def sample(self,**changes):
  return dict(dict(name='worker-a',admitted=True,cpu=4,ram=8,free=40,locality=1,observed_at=995),**changes)
 def test_stale_or_future_observation_excluded(self):
  self.assertEqual(rank([self.sample(observed_at=900),self.sample(name='future',observed_at=1001)],2,4,10,1000,30),[])
 def test_missing_admission_excluded(self):
  w=self.sample();del w['admitted']
  self.assertEqual(rank([w],2,4,10,1000,30),[])
 def test_duplicate_identity_excluded(self):
  self.assertEqual(rank([self.sample(),self.sample(locality=3)],2,4,10,1000,30),[])
 def test_current_denied_cannot_override_old_allowed(self):
  self.assertEqual(rank([self.sample(observed_at=980),self.sample(admitted=False)],2,4,10,1000,30),[])
 def test_locality_only_after_resource_filter(self):
  self.assertEqual(rank([self.sample(name='low',ram=2,locality=100),self.sample(name='remote',locality=0),self.sample()],2,4,10,1000,30),['worker-a','remote'])
 def test_invalid_metric_is_excluded(self):
  self.assertEqual(rank([self.sample(cpu=float('nan')),self.sample(name='huge',ram=10**1000)],2,4,10,1000,30),[])
 def test_invalid_clock_fails_closed(self):
  self.assertEqual(rank([self.sample()],2,4,10,1000,-1),[])
