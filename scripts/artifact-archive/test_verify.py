import hashlib,json,pathlib,subprocess,sys,tempfile,unittest
from verify import verify
class VerifyTests(unittest.TestCase):
 def setUp(self):
  self.tmp=tempfile.TemporaryDirectory();self.addCleanup(self.tmp.cleanup)
  self.root=pathlib.Path(self.tmp.name);self.restored=self.root/"restore";self.restored.mkdir()
  self.archive=self.root/"archive";self.archive.write_bytes(b"fixture")
  self.file=self.restored/"artifact";self.file.write_bytes(b"evidence")
  self.receipt=self.root/"source.jsonl"
  self.receipt.write_bytes(subprocess.check_output([sys.executable,"manifest.py",str(self.restored)]))
  self.ah=hashlib.sha256(self.archive.read_bytes()).hexdigest()
  self.mh=hashlib.sha256(self.receipt.read_bytes()).hexdigest()
 def call(self):return verify(self.archive,self.receipt,self.restored,self.ah,self.mh)
 def test_valid(self):self.assertEqual(self.call()["members"],2)
 def test_changed_archive(self):
  self.archive.write_bytes(b"altered")
  with self.assertRaises(ValueError):self.call()
 def test_changed_receipt(self):
  self.receipt.write_bytes(b"altered")
  with self.assertRaises(ValueError):self.call()
 def test_changed_file(self):
  self.file.write_bytes(b"different")
  with self.assertRaises(ValueError):self.call()
 def test_added_file(self):
  (self.restored/"extra").write_text("extra")
  with self.assertRaises(ValueError):self.call()
 def test_mode(self):
  self.file.chmod(0o700)
  with self.assertRaises(ValueError):self.call()
if __name__=="__main__":unittest.main()
