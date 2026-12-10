#!/usr/bin/env python3
"""Offline tests for verify_spot_check.py (no network, synthetic data).

    python -I scripts/boundaries/test_verify_spot_check.py
"""

import json
import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

import verify_spot_check as v  # noqa: E402

ISO = {"3166-2": [{"code": "XA-01", "name": "Alpha Region", "type": "Region"},
                  {"code": "XB-01", "name": "Beta", "type": "Region"}]}
SQUARE = {"type": "Polygon", "coordinates": [[[0, 0], [1, 0], [1, 1], [0, 1], [0, 0]]]}
MEMBER = json.dumps({"type": "FeatureCollection", "features": [
    {"properties": {"adm1_name": "Alfa"}, "geometry": SQUARE}]}).encode()
MANIFEST = {"countries": [
    {"code": "XA", "levels": "adm1", "enabled": True, "name_field": "adm1_name", "name_overrides": {}},
    {"code": "XO", "levels": "adm0", "enabled": False}]}


def row(**kw):
    r = {"code": "XA", "kind": "adm1", "place": "P", "lon": "0.5", "lat": "0.5", "iso_3166_2": "XA-01",
         "expected_name": "Alpha Region", "aliases": ["Alfa"]}
    r.update(kw)
    return r


class VerifierTest(unittest.TestCase):
    def test_a_valid_row_passes_every_check(self):
        rows = [row()]
        self.assertEqual(v.check_iso_claims(rows, ISO), [])
        self.assertEqual(v.check_coverage(rows, MANIFEST), [])
        self.assertEqual(v.check_points(rows, MANIFEST, lambda e: MEMBER), [])

    def test_expected_name_must_be_isos(self):
        self.assertTrue(v.check_iso_claims([row(expected_name="Alpha")], ISO))

    def test_iso_code_must_exist_and_be_the_countrys(self):
        self.assertTrue(v.check_iso_claims([row(iso_3166_2="XA-99")], ISO))
        self.assertTrue(v.check_iso_claims([row(iso_3166_2="XB-01", expected_name="Beta")], ISO))

    def test_every_enabled_country_needs_exactly_one_row(self):
        self.assertTrue(v.check_coverage([], MANIFEST))
        self.assertTrue(v.check_coverage([row(), row()], MANIFEST))
        self.assertTrue(v.check_coverage([row(), row(code="XO")], MANIFEST))

    def test_alias_must_be_a_unit_and_contain_the_point(self):
        self.assertTrue(v.check_points([row(aliases=["Gamma"])], MANIFEST, lambda e: MEMBER))
        self.assertTrue(v.check_points([row(lon="5", lat="5")], MANIFEST, lambda e: MEMBER))

    def test_coverage_row_passes_only_through_an_alias(self):
        self.assertEqual(v.check_points([row(kind="coverage")], MANIFEST, lambda e: MEMBER), [])
        # The ISO name never satisfies a coverage row, even if a unit had it.
        member = MEMBER.replace(b"Alfa", b"Alpha Region")
        self.assertTrue(v.check_points([row(kind="coverage", aliases=[])], MANIFEST, lambda e: member))

    def test_override_rows_are_checked_but_not_counted(self):
        # An override row is a second row for a country: it does not break
        # "exactly one", and it is checked like an adm1 row.
        self.assertEqual(v.check_coverage([row(), row(kind="override")], MANIFEST), [])
        self.assertTrue(v.check_coverage([row(kind="override")], MANIFEST))
        self.assertEqual(v.check_points([row(kind="override")], MANIFEST, lambda e: MEMBER), [])
        self.assertTrue(v.check_points([row(kind="override", lon="5", lat="5")], MANIFEST, lambda e: MEMBER))
        self.assertTrue(v.check_iso_claims([row(kind="override", expected_name="Alpha")], ISO))
        manifest = {"countries": [{**MANIFEST["countries"][0], "name_overrides": {"Alfa": "Alpha Fixed"}}]}
        self.assertEqual(v.check_points([row(kind="override", aliases=["Alpha Fixed"])], manifest, lambda e: MEMBER), [])
        self.assertTrue(v.check_points([row(kind="override", aliases=["Alpha Fixed"])], MANIFEST, lambda e: MEMBER))

    def test_iso_file_checksum(self):
        self.assertTrue(v.check_iso_file(b"{}"))


if __name__ == "__main__":
    unittest.main()
