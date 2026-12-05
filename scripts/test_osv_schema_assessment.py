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

    def test_schema_keywords_are_not_instance_data(self):
        from osv_schema_assessment import load_schema
        with tempfile.TemporaryDirectory() as td:
            schema = Path(td) / "schema.json"
            schema.write_text(json.dumps({"$schema": "https://json-schema.org/draft/2020-12/schema", "const": {"format": "application-specific", "$ref": "literal value"}}))
            self.assertTrue(load_schema(schema).is_valid({"format": "application-specific", "$ref": "literal value"}))
            schema.write_text(json.dumps({"$schema": "https://json-schema.org/draft/2020-12/schema", "$defs": {"nested": {"format": "unavailable-test-format"}}, "$ref": "#/$defs/nested"}))
            with self.assertRaisesRegex(ValueError, "required format checker"):
                load_schema(schema)

    def test_strict_receipt_types_and_replay(self):
        from osv_schema_assessment import assess, digest, hash_value
        with tempfile.TemporaryDirectory() as td:
            p = Path(td); schema = p / "schema.json"; archive = p / "records.zip"
            schema.write_text(json.dumps({"$schema": "https://json-schema.org/draft/2020-12/schema", "type": "object"}))
            with zipfile.ZipFile(archive, "w") as z:
                z.writestr("a.json", "{}")
            args = (archive, schema, digest(archive), digest(schema), p / "out")
            assess(*args, workers=1)
            receipt = next((p / "out").glob("shard-*.json")); original = json.loads(receipt.read_text())
            for key, value in [("start", False), ("end", 1.0)]:
                changed = dict(original); changed.pop("receipt_sha256"); changed[key] = value
                changed["receipt_sha256"] = hash_value(changed); receipt.write_text(json.dumps(changed))
                with self.assertRaisesRegex(ValueError, "invalid receipt"):
                    assess(*args, workers=1)
            changed = dict(original); changed.pop("receipt_sha256"); changed["coverage_sha256"] = "0" * 64
            changed["receipt_sha256"] = hash_value(changed); receipt.write_text(json.dumps(changed))
            with self.assertRaisesRegex(ValueError, "replay mismatch"):
                assess(*args, workers=1, replay=True)
            receipt.write_text(json.dumps(original)); self.assertTrue(assess(*args, workers=1, replay=True)["replayed"])

    def test_resume_durability_and_environment(self):
        from unittest.mock import patch
        from osv_schema_assessment import assess, digest, sync_directory, format_environment
        with tempfile.TemporaryDirectory() as td:
            p = Path(td); schema = p / "schema.json"; archive = p / "records.zip"; out = p / "out"
            schema.write_text(json.dumps({"$schema": "https://json-schema.org/draft/2020-12/schema"}))
            with zipfile.ZipFile(archive, "w") as z:
                z.writestr("a.json", "{}")
            args = (archive, schema, digest(archive), digest(schema), out)
            assess(*args, workers=1)
            def failing_sync(path):
                if path == out:
                    raise OSError("fixture output fsync failure")
                sync_directory(path)
            with patch("osv_schema_assessment.sync_directory", side_effect=failing_sync):
                with self.assertRaisesRegex(OSError, "fixture output fsync failure"):
                    assess(*args, workers=1)
            def changed_env(validator):
                value = format_environment(validator); value["python"] += " changed"; return value
            with patch("osv_schema_assessment.format_environment", side_effect=changed_env):
                with self.assertRaisesRegex(ValueError, "invalid receipt"):
                    assess(*args, workers=1)

    def test_real_required_uri_and_datetime_formats(self):
        from jsonschema import FormatChecker
        from osv_schema_assessment import load_schema
        if not {"uri", "date-time"} <= set(FormatChecker().checkers):
            self.skipTest("requires isolated strict-format research environment")
        with tempfile.TemporaryDirectory() as td:
            schema = Path(td) / "schema.json"
            schema.write_text(json.dumps({"$schema": "https://json-schema.org/draft/2020-12/schema", "type": "object", "properties": {"url": {"format": "uri"}, "timestamp": {"format": "date-time"}}}))
            validator = load_schema(schema)
            self.assertTrue(validator.is_valid({"url": "https://example.invalid/path", "timestamp": "2026-12-05T00:00:00Z"}))
            self.assertFalse(validator.is_valid({"url": "example.invalid/path", "timestamp": "2026-12-05T00:00:00Z"}))
            self.assertFalse(validator.is_valid({"url": "https://example.invalid/path", "timestamp": "2026-02-30T00:00:00Z"}))

    def test_replay_verifies_the_aggregated_receipt_not_a_replacement(self):
        from unittest.mock import patch
        from osv_schema_assessment import assess, digest, hash_value, read_receipt
        with tempfile.TemporaryDirectory() as td:
            p = Path(td); schema = p / 'schema.json'; archive = p / 'records.zip'; out = p / 'out'
            schema.write_text(json.dumps({'$schema': 'https://json-schema.org/draft/2020-12/schema'}))
            with zipfile.ZipFile(archive, 'w') as z:
                z.writestr('a.json', '{}')
            args = (archive, schema, digest(archive), digest(schema), out)
            assess(*args, workers=1)
            path = next(out.glob('shard-*.json')); original = path.read_bytes()
            changed = json.loads(original); changed.pop('receipt_sha256'); changed['coverage_sha256'] = '0' * 64; changed['receipt_sha256'] = hash_value(changed)
            path.write_text(json.dumps(changed)); calls = 0
            def read_and_replace(*args):
                nonlocal calls
                value = read_receipt(*args); calls += 1
                if calls == 2:
                    path.write_bytes(original)
                return value
            with patch('osv_schema_assessment.read_receipt', side_effect=read_and_replace):
                with self.assertRaisesRegex(ValueError, 'replay mismatch'):
                    assess(*args, workers=1, replay=True)

    def test_reference_outside_schema_nodes_rejected(self):
        from osv_schema_assessment import load_schema
        with tempfile.TemporaryDirectory() as td:
            schema = Path(td) / 'schema.json'
            schema.write_text(json.dumps({'$schema': 'https://json-schema.org/draft/2020-12/schema', 'examples': [{'format': 'unavailable-test-format'}], '$ref': '#/examples/0'}))
            with self.assertRaisesRegex(ValueError, 'reference outside schema'):
                load_schema(schema)

    def test_boolean_reference_outside_schema_rejected(self):
        from osv_schema_assessment import load_schema
        with tempfile.TemporaryDirectory() as td:
            schema = Path(td) / 'schema.json'
            schema.write_text(json.dumps({'$schema': 'https://json-schema.org/draft/2020-12/schema', 'examples': [False], '$ref': '#/examples/0'}))
            with self.assertRaisesRegex(ValueError, 'reference outside schema'):
                load_schema(schema)
            schema.write_text(json.dumps({'$schema': 'https://json-schema.org/draft/2020-12/schema', '$defs': {'deny': False}, '$ref': '#/$defs/deny'}))
            self.assertFalse(load_schema(schema).is_valid(123))

    def test_receipt_disappearance_before_aggregation_rejected(self):
        from unittest.mock import patch
        from osv_schema_assessment import assess, digest, read_receipt
        with tempfile.TemporaryDirectory() as td:
            p = Path(td); schema = p / 'schema.json'; archive = p / 'records.zip'; out = p / 'out'
            schema.write_text(json.dumps({'$schema': 'https://json-schema.org/draft/2020-12/schema'}))
            with zipfile.ZipFile(archive, 'w') as z:
                z.writestr('a.json', '{}')
            args = (archive, schema, digest(archive), digest(schema), out)
            assess(*args, workers=1)
            def read_and_remove(*args):
                value = read_receipt(*args)
                args[0].unlink()
                return value
            with patch('osv_schema_assessment.read_receipt', side_effect=read_and_remove):
                with self.assertRaisesRegex(ValueError, 'receipt disappeared'):
                    assess(*args, workers=1, replay=True)

    def test_receipt_replacement_after_initial_validation_rejected(self):
        from unittest.mock import patch
        from osv_schema_assessment import assess, digest, hash_value, read_receipt
        with tempfile.TemporaryDirectory() as td:
            p = Path(td); schema = p / 'schema.json'; archive = p / 'records.zip'; out = p / 'out'
            schema.write_text(json.dumps({'$schema': 'https://json-schema.org/draft/2020-12/schema'}))
            with zipfile.ZipFile(archive, 'w') as z:
                z.writestr('a.json', '{}')
            args = (archive, schema, digest(archive), digest(schema), out)
            assess(*args, workers=1)
            def read_and_replace(*args):
                value = read_receipt(*args)
                changed = dict(value); changed.pop('receipt_sha256'); changed['coverage_sha256'] = '0' * 64
                changed['receipt_sha256'] = hash_value(changed)
                args[0].write_text(json.dumps(changed))
                return value
            with patch('osv_schema_assessment.read_receipt', side_effect=read_and_replace):
                with self.assertRaisesRegex(ValueError, 'receipt changed after initial validation'):
                    assess(*args, workers=1)
