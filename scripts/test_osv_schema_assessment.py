"""Offline diagnostic assessment receipts; no production admission."""
import hashlib
import json
import tempfile
import unittest
import zipfile
from pathlib import Path

try:
    import jsonschema  # noqa: F401
except ImportError:
    jsonschema = None


@unittest.skipIf(jsonschema is None, "optional research dependency jsonschema unavailable")
class AssessmentTests(unittest.TestCase):
    def test_exact_partition_resume_and_receipt_binding(self):
        from osv_schema_assessment import assess, digest

        with tempfile.TemporaryDirectory() as td:
            p = Path(td)
            schema = p / "schema.json"
            schema.write_text(json.dumps({"$schema": "https://json-schema.org/draft/2020-12/schema", "type": "object", "required": ["id"], "properties": {"id": {"type": "string"}}}))
            archive = p / "records.zip"
            with zipfile.ZipFile(archive, "w") as z:
                for i, value in enumerate(['{"id":"a"}', '{"id":1}', '{"id":"b","id":"c"}', '{"id":"d"}', '{"id":"e"}']):
                    z.writestr(f"{i}.json", value)
            out = p / "receipts"
            args = (archive, schema, digest(archive), digest(schema), out)
            partial = assess(*args, shard_size=2, workers=1, max_shards=1)
            self.assertFalse(partial["complete"])
            self.assertEqual(partial["counts"]["records"], 2)
            final = assess(*args, shard_size=2, workers=1)
            self.assertTrue(final["complete"])
            self.assertEqual(final["counts"], {"records": 5, "schema_valid": 3, "schema_invalid": 1, "invalid_json": 1})
            self.assertEqual(final, assess(*args, shard_size=2, workers=1))
            receipt = next(out.glob("shard-*.json"))
            value = json.loads(receipt.read_text())
            from osv_schema_assessment import hash_value
            for mutation in ("end", "coverage_sha256", "first_error_categories"):
                changed = dict(value)
                changed.pop("receipt_sha256")
                if mutation == "end":
                    changed["end"] += 1
                else:
                    changed.pop(mutation)
                changed["receipt_sha256"] = hash_value(changed)
                receipt.write_text(json.dumps(changed))
                with self.assertRaises(ValueError):
                    assess(*args, shard_size=2, workers=1)
            receipt.write_text(json.dumps(value))

    def test_reject_nonlocal_schema_reference_and_wrong_pin(self):
        from osv_schema_assessment import assess, digest

        with tempfile.TemporaryDirectory() as td:
            p = Path(td)
            archive = p / "records.zip"
            with zipfile.ZipFile(archive, "w") as z:
                z.writestr("a.json", '{}')
            schema = p / "schema.json"
            schema.write_text('{"$schema":"https://json-schema.org/draft/2020-12/schema","$ref":"https://example.invalid/schema"}')
            with self.assertRaisesRegex(ValueError,"nonlocal schema reference"):
                assess(archive, schema, digest(archive), digest(schema), p / "out", workers=1)
            with self.assertRaises(ValueError):
                assess(archive, schema, "0" * 64, digest(schema), p / "out", workers=1)

    def test_required_format_checker_cannot_be_silently_omitted(self):
        from osv_schema_assessment import load_schema
        with tempfile.TemporaryDirectory() as td:
            schema = Path(td) / "schema.json"
            schema.write_text(json.dumps({"$schema": "https://json-schema.org/draft/2020-12/schema", "format": "devplane-unavailable-test-format"}))
            with self.assertRaisesRegex(ValueError, "required format checker"):
                load_schema(schema)
