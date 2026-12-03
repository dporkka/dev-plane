import pathlib
import unittest
from unittest.mock import patch

from worker_capacity import collect_volumes

class WorkerCapacityTests(unittest.TestCase):
    def test_distinct_bound_filesystems(self):
        with patch("worker_capacity.sample_volume", side_effect=[("root-id", 2, 26000), ("fast-id", 3, 40000)]):
            self.assertEqual(collect_volumes("/","/mnt/fast-storage","root-id","fast-id"),
                {"primary":{"filesystem_uuid":"root-id","available_mib":26000},
                 "fast":{"filesystem_uuid":"fast-id","available_mib":40000}})
    def test_reject_same_device(self):
        with patch("worker_capacity.sample_volume", side_effect=[("root-id", 2, 26000), ("fast-id", 2, 40000)]):
            with self.assertRaises(ValueError):
                collect_volumes("/","/mnt/fast-storage","root-id","fast-id")
    def test_reject_mount_identity_mismatch(self):
        with patch("worker_capacity.sample_volume", side_effect=[("root-id", 2, 26000), ("unexpected", 3, 40000)]):
            with self.assertRaises(ValueError):
                collect_volumes("/","/mnt/fast-storage","root-id","fast-id")
    def test_refuse_missing_mount(self):
        with patch("worker_capacity.sample_volume", side_effect=ValueError("missing mount")):
            with self.assertRaises(ValueError):
                collect_volumes("/","/mnt/fast-storage","root-id","fast-id")
    def test_reject_equal_enrollment(self):
        with self.assertRaises(ValueError):
            collect_volumes("/","/mnt/fast-storage","same","same")

if __name__ == "__main__":
    unittest.main()
