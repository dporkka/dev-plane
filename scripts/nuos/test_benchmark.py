import unittest
from benchmark import summarize, parse_probe

class BenchmarkTests(unittest.TestCase):
    def test_median_and_raw_samples(self):
        result = summarize([30, 10, 20])
        self.assertEqual(result, {"samples_ns": [30, 10, 20], "median_ns": 20, "min_ns": 10, "max_ns": 30})

    def test_reject_invalid_samples(self):
        for samples in ([], [0], [-1], [True], [1.5]):
            with self.subTest(samples=samples), self.assertRaises(ValueError):
                summarize(samples)

    def test_probe_exact_work_and_checksum(self):
        self.assertEqual(parse_probe("operations=100 checksum=42 elapsed_ns=123\n", 100, 42), 123)

    def test_reject_mismatched_or_ambiguous_probe(self):
        for value in ("operations=99 checksum=42 elapsed_ns=123", "operations=100 checksum=43 elapsed_ns=123",
                      "operations=100 checksum=42 elapsed_ns=0", "operations=100 checksum=42 elapsed_ns=123\nextra",
                      "operations=100 checksum=42 elapsed_ns=123 elapsed_ns=456"):
            with self.subTest(value=value), self.assertRaises(ValueError):
                parse_probe(value, 100, 42)


class HostProfileTests(unittest.TestCase):
    def test_intersection_across_allowed_cpus(self):
        from benchmark import common_cpu_flags
        text = "processor : 0\nflags : avx avx2 sse2\n\nprocessor : 1\nflags : avx sse2\n"
        self.assertEqual(common_cpu_flags(text, {0, 1}), ["avx", "sse2"])
        self.assertEqual(common_cpu_flags(text, {0}), ["avx", "avx2", "sse2"])

    def test_missing_duplicate_or_incomplete_cpu_records_fail_closed(self):
        from benchmark import common_cpu_flags
        for text in ("processor : 0\nflags : avx\n", "processor : 0\nflags : avx\n\nprocessor : 0\nflags : avx\n",
                     "processor : 0\nflags : avx\n\nprocessor : 1\n"):
            self.assertEqual(common_cpu_flags(text, {0, 1}), [])

if __name__ == "__main__":
    unittest.main()
