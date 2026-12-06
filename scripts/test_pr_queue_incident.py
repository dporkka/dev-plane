import hashlib
import json
import unittest

from pr_queue_incident import propose

TEST = "TestRecoverCommittedEpisode"
PKG = "example.org/project/knowledge"
RED = f"=== RUN   {TEST}\n    recovery_test.go:9: expected one candidate\n--- FAIL: {TEST} (0.01s)\nFAIL\nFAIL\t{PKG}\t0.012s\nFAIL\n".encode()
GREEN = f"=== RUN   {TEST}\n--- PASS: {TEST} (0.01s)\nPASS\nok  \t{PKG}\t0.012s\n".encode()

def sha(data):
    return hashlib.sha256(data).hexdigest()

def receipt(red=RED, green=GREEN):
    return {"schema":"factory-incident-receipt/v1","repository":"example/project",
            "baseline":{"commit":"a"*40,"tree":"b"*40},
            "candidate":{"commit":"c"*40,"tree":"d"*40},
            "red":{"sha256":sha(red),"expected_failure":"expected one candidate"},
            "green":{"sha256":sha(green),"passing_records":1},
            "review":{"independent":True,"merge_authorized":True}}

class IncidentTests(unittest.TestCase):
    def proposal(self, red=RED, green=GREEN, manifest=None):
        return propose(json.dumps(manifest or receipt(red,green)).encode(), red, green, PKG, TEST)

    def test_proposal_is_deterministic_and_never_authorizes_landing(self):
        p=self.proposal()
        self.assertEqual(p,self.proposal())
        self.assertEqual(p["status"],"proposed")
        self.assertFalse(p["independentReview"])
        self.assertFalse(p["mergeAuthorized"])
        self.assertFalse(p["sourceIdentityVerified"])
        self.assertEqual(p["check"]["test"],TEST)
        self.assertEqual(p["baseline"]["commit"],"a"*40)
        self.assertEqual(p["candidate"]["tree"],"d"*40)
        self.assertNotIn("command",p["check"])

    def test_tampered_logs_rejected(self):
        with self.assertRaises(ValueError):
            self.proposal(green=GREEN+b"extra",manifest=receipt())

    def test_other_test_failure_does_not_qualify_target(self):
        bad=RED.replace(TEST.encode(),b"TestUnrelated")
        with self.assertRaises(ValueError):
            self.proposal(red=bad)

    def test_setup_failure_timeout_and_missing_summary_rejected(self):
        for bad in (b"FAIL [setup failed]",RED.split(b"\nFAIL\t")[0], RED+b"signal: killed\n"):
            with self.subTest(bad=bad):
                with self.assertRaises(ValueError):
                    self.proposal(red=bad)

    def test_mixed_results_and_wrong_package_rejected(self):
        for bad in (GREEN+RED,GREEN.replace(PKG.encode(),b"other.org/pkg"),GREEN.replace(b"--- PASS:",b"--- SKIP:")):
            with self.assertRaises(ValueError):
                self.proposal(green=bad)

    def test_failure_marker_must_be_inside_target_block(self):
        bad=RED.replace(b"    recovery_test.go:9: expected one candidate\n",b"")+b"expected one candidate\n"
        with self.assertRaises(ValueError):
            self.proposal(red=bad)

    def test_duplicate_keys_and_invalid_identity_rejected(self):
        raw=json.dumps(receipt()).encode()
        with self.assertRaises(ValueError):
            propose(b'{"schema":"wrong",'+raw[1:],RED,GREEN,PKG,TEST)
        bad=receipt();bad["baseline"]["commit"]="main"
        with self.assertRaises(ValueError):
            self.proposal(manifest=bad)

    def test_same_revision_and_wrong_pass_count_rejected(self):
        bad=receipt();bad["candidate"]["commit"]=bad["baseline"]["commit"]
        with self.assertRaises(ValueError): self.proposal(manifest=bad)
        bad=receipt();bad["green"]["passing_records"]=2
        with self.assertRaises(ValueError): self.proposal(manifest=bad)
