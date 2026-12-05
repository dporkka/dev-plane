import tempfile
import unittest
from pathlib import Path
from concurrent.futures import ThreadPoolExecutor
from pr_queue_controller import Queue
A, B, C = "a"*40, "b"*40, "c"*40
R, S = "example/project-a", "example/project-b"

class QueueTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.path = Path(self.tmp.name) / "queue.sqlite"
        self.q = Queue(self.path, {R,S})
    def submit(self, delivery="d1", repo=R, head=B):
        return self.q.enqueue(delivery, repo, 42, A, head)
    def test_duplicate_delivery_is_idempotent(self):
        self.assertEqual(self.submit(), self.submit())
        self.assertEqual(self.q.count(), 1)
    def test_delivery_reuse_with_different_identity_is_rejected(self):
        self.submit()
        with self.assertRaises(ValueError): self.submit(head=C)
    def test_unknown_repo_and_invalid_sha_rejected(self):
        with self.assertRaises(ValueError): self.submit(repo="other/repo")
        with self.assertRaises(ValueError): self.submit(head="main")
    def test_same_repo_serialized_across_connections(self):
        self.submit()
        self.submit("d2", head=C)
        def claim(_): return Queue(self.path,{R,S}).claim(R)
        with ThreadPoolExecutor(max_workers=2) as pool:
            results=list(pool.map(claim,range(2)))
        self.assertEqual(sum(x is not None for x in results),1)
        self.assertIsNone(self.q.claim(R))
    def test_distinct_repos_can_run(self):
        self.submit()
        self.submit("d2", S)
        self.assertIsNotNone(self.q.claim(R))
        self.assertIsNotNone(self.q.claim(S))
    def test_stale_live_head_blocks_receipt(self):
        self.submit()
        job=self.q.claim(R)
        self.assertEqual(self.q.finish(job["id"],job["token"],A,C),"stale")
        self.assertEqual(self.q.state(job["id"]),"stale")
    def test_wrong_token_cannot_release_active_job(self):
        self.submit()
        job=self.q.claim(R)
        with self.assertRaises(ValueError): self.q.finish(job["id"],"wrong",A,B)
        self.assertEqual(self.q.state(job["id"]),"running")
    def test_exact_result_durable_and_releases_next(self):
        self.submit()
        self.submit("d2",head=C)
        job=self.q.claim(R)
        self.assertEqual(self.q.finish(job["id"],job["token"],A,B),"observed")
        self.assertEqual(Queue(self.path,{R,S}).state(job["id"]),"observed")
        self.assertIsNotNone(self.q.claim(R))
    def test_finish_replay_rejected(self):
        self.submit()
        job=self.q.claim(R)
        self.q.finish(job["id"],job["token"],A,B)
        with self.assertRaises(ValueError): self.q.finish(job["id"],job["token"],A,B)
    def test_restart_never_steals_running_job(self):
        self.submit()
        self.submit("d2",head=C)
        self.q.claim(R)
        self.assertIsNone(Queue(self.path,{R,S}).claim(R))

if __name__=="__main__": unittest.main()
