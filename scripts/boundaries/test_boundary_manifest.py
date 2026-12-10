#!/usr/bin/env python3
"""Offline tests for boundary_manifest.py's pure helpers (no network).

    python -I scripts/boundaries/test_boundary_manifest.py
"""

import io
import json
import sys
import unittest
import zipfile
from pathlib import Path

# -I drops the script directory from sys.path; add it back explicitly (it is
# the repository, not a download directory).
sys.path.insert(0, str(Path(__file__).resolve().parent))

import boundary_manifest as bm  # noqa: E402


def _zip(members: dict) -> bytes:
    buf = io.BytesIO()
    with zipfile.ZipFile(buf, "w") as zf:
        for name, data in members.items():
            zf.writestr(name, data)
    return buf.getvalue()


class PaddedBBoxTest(unittest.TestCase):
    def test_nigeria_extent_rounds_outward(self):
        # Extent of nga_admin1.geojson (HDX, vintage 2025-10-30), measured 2026-11-26.
        ext = (2.66853356300004, 4.273007390000146, 14.67881623400018, 13.894419133000099)
        self.assertEqual(bm.padded_bbox(ext), [2.56, 4.17, 14.78, 14.0])

    def test_ghana_extent_rounds_outward(self):
        ext = (-3.262084960999971, 4.740722656000059, 1.200317383000083, 11.174682616999974)
        self.assertEqual(bm.padded_bbox(ext), [-3.37, 4.64, 1.31, 11.28])

    def test_box_always_contains_extent_plus_pad(self):
        ext = (10.0, -5.0, 11.0, -4.0)
        box = bm.padded_bbox(ext)
        self.assertLessEqual(box[0], 9.9)
        self.assertLessEqual(box[1], -5.1)
        self.assertGreaterEqual(box[2], 11.1)
        self.assertGreaterEqual(box[3], -3.9)


class HDXMetadataTest(unittest.TestCase):
    def test_vintage_is_end_of_reference_period(self):
        self.assertEqual(bm.vintage_from_dataset_date("[2019-04-17T00:00:00 TO 2025-10-30T23:59:59]"), "2025-10-30")

    def test_vintage_single_date(self):
        self.assertEqual(bm.vintage_from_dataset_date("2024-01-02T00:00:00"), "2024-01-02")

    def test_pick_geojson_zip(self):
        resources = [
            {"name": "nga_admin_boundaries.shp.zip", "url": "https://x/download/nga_admin_boundaries.shp.zip"},
            {"name": "nga_admin_boundaries.geojson.zip", "url": "https://x/download/nga_admin_boundaries.geojson.zip"},
        ]
        self.assertEqual(bm.pick_geojson_zip(resources, "NGA"), "https://x/download/nga_admin_boundaries.geojson.zip")

    def test_pick_geojson_zip_refuses_shapefile_only(self):
        with self.assertRaises(bm.ManifestError):
            bm.pick_geojson_zip([{"name": "a.shp.zip", "url": "https://x/a.shp.zip"}], "TZA")

    def test_pick_geojson_zip_refuses_http(self):
        with self.assertRaises(bm.ManifestError):
            bm.pick_geojson_zip([{"name": "nga_admin_boundaries.geojson.zip", "url": "http://x/nga_admin_boundaries.geojson.zip"}], "NGA")

    def test_resource_is_picked_by_exact_name_not_by_link(self):
        # The loader's rule (resolve.go): the name, exactly; the link changes with every refresh.
        resources = [
            {"id": "a", "name": "nga_admin_boundaries.geojson.zip.bak", "url": "https://x/1/nga_admin_boundaries.geojson.zip"},
            {"id": "b", "name": "nga_admin_boundaries.geojson.zip", "url": "https://x/2/download/whatever.zip"},
        ]
        self.assertEqual(bm.pick_hdx_resource(resources, "nga_admin_boundaries.geojson.zip")["id"], "b")

    def test_two_resources_of_the_same_name_are_refused(self):
        r = {"name": "n.zip", "url": "https://x/n.zip"}
        with self.assertRaises(bm.ManifestError):
            bm.pick_hdx_resource([r, dict(r)], "n.zip")


class MemberTest(unittest.TestCase):
    def test_pick_adm1_member_skips_em(self):
        names = ["nga_admin0.geojson", "nga_admin1_em.geojson", "nga_admin1.geojson", "nga_admin2.geojson"]
        self.assertEqual(bm.pick_adm1_member(names, "nga"), "nga_admin1.geojson")

    def test_pick_adm1_member_refuses_only_em(self):
        with self.assertRaises(bm.ManifestError):
            bm.pick_adm1_member(["xyz_admin1_em.geojson"], "xyz")

    def test_extract_member_refuses_em(self):
        with self.assertRaises(bm.ManifestError):
            bm.extract_member(_zip({"a_admin1_em.geojson": "{}"}), "a_admin1_em.geojson")

    def test_extract_member_size_cap(self):
        with self.assertRaises(bm.ManifestError):
            bm.extract_member(_zip({"a_admin1.geojson": "x" * 100}), "a_admin1.geojson", max_bytes=10)


class BuildEntryTest(unittest.TestCase):
    FC = {
        "type": "FeatureCollection",
        "crs": {"type": "name", "properties": {"name": "urn:ogc:def:crs:OGC:1.3:CRS84"}},
        "features": [
            {"type": "Feature", "properties": {"adm1_name": "A", "adm1_pcode": "XX01", "name": ""},
             "geometry": {"type": "Polygon", "coordinates": [[[1, 1], [2, 1], [2, 2], [1, 1]]]}},
            {"type": "Feature", "properties": {"adm1_name": "B", "adm1_pcode": "XX02", "name": "b"},
             "geometry": {"type": "Polygon", "coordinates": [[[2, 1], [3, 1], [3, 2], [2, 1]]]}},
        ],
    }

    def test_fields_and_kept_settings(self):
        data = json.dumps(self.FC).encode()
        existing = {"levels": "adm1", "enabled": False, "name_overrides": {"A": "Aa"}}
        entry, n = bm.build_entry(code="XX", name="Exland", hdx_dataset="cod-ab-xx", hdx_resource="xx_admin_boundaries.geojson.zip", member="xx_admin1.geojson",
                                  member_bytes=data, vintage="2025-01-01", existing=existing)
        self.assertEqual(n, 2)
        self.assertEqual(entry["name_field"], "adm1_name")  # `name` is empty on one feature
        self.assertEqual(entry["pcode_field"], "adm1_pcode")
        self.assertEqual(entry["bbox"], [0.9, 0.9, 3.1, 2.1])
        self.assertIs(entry["enabled"], False)
        self.assertEqual(entry["name_overrides"], {"A": "Aa"})

    def test_writes_dataset_and_resource_not_a_link(self):
        entry, _ = bm.build_entry(code="XX", name="Exland", hdx_dataset="cod-ab-xx", hdx_resource="xx_admin_boundaries.geojson.zip",
                                  member="xx_admin1.geojson", member_bytes=json.dumps(self.FC).encode(),
                                  vintage="2025-01-01", existing=None)
        self.assertEqual((entry["hdx_dataset"], entry["hdx_resource"]), ("cod-ab-xx", "xx_admin_boundaries.geojson.zip"))
        self.assertNotIn("archive_url", entry)
        self.assertEqual(list(entry)[:7], ["code", "name", "levels", "source", "enabled", "hdx_dataset", "hdx_resource"])

    def test_an_override_whose_key_is_gone_is_refused(self):
        existing = {"levels": "adm1", "enabled": True, "name_overrides": {"Nothern A": "A"}}
        with self.assertRaisesRegex(bm.ManifestError, "Nothern A"):
            bm.build_entry(code="XX", name="Exland", hdx_dataset="cod-ab-xx", hdx_resource="r.zip", member="xx_admin1.geojson",
                           member_bytes=json.dumps(self.FC).encode(), vintage="2025-01-01", existing=existing)

    def test_verify_checks_overrides_against_the_member(self):
        data = json.dumps(self.FC).encode()
        entry = {"levels": "adm1", "member": "m", "name_field": "adm1_name",
                 "member_sha256": bm.hashlib.sha256(data).hexdigest(), "name_overrides": {"A": "Aa"}}
        bm.check_entry_member(entry, data)  # A exists
        with self.assertRaisesRegex(bm.ManifestError, "name no unit"):
            bm.check_entry_member(dict(entry, name_overrides={"Gone": "G"}), data)
        with self.assertRaisesRegex(bm.ManifestError, "checksum"):
            bm.check_entry_member(dict(entry, member_sha256="0" * 64), data)

    def test_promoted_outline_does_not_carry_its_disabled_flag(self):
        data = json.dumps(self.FC).encode()
        existing = {"levels": "adm0", "enabled": False}
        entry, _ = bm.build_entry(code="XX", name="Exland", hdx_dataset="cod-ab-xx", hdx_resource="xx_admin_boundaries.geojson.zip", member="xx_admin1.geojson",
                                  member_bytes=data, vintage="2025-01-01", existing=existing)
        self.assertIs(entry["enabled"], True)

    def test_rejects_projected_crs(self):
        fc = dict(self.FC, crs={"type": "name", "properties": {"name": "urn:ogc:def:crs:EPSG::32631"}})
        with self.assertRaises(bm.ManifestError):
            bm.build_entry(code="XX", name="X", hdx_dataset="cod-ab-xx", hdx_resource="r.zip", member="m", member_bytes=json.dumps(fc).encode(),
                           vintage="2025-01-01", existing=None)

    def test_format_is_one_line_per_country_sorted(self):
        doc = {"schema_version": 1, "countries": [{"code": "NG", "name": "N"}, {"code": "GH", "name": "G"}]}
        text = bm.format_manifest(doc)
        lines = [l for l in text.splitlines() if l.strip().startswith('{"code"')]
        self.assertEqual(len(lines), 2)
        self.assertIn('"GH"', lines[0])
        self.assertEqual(json.loads(text)["countries"][1]["code"], "NG")


class Adm0EntryTest(unittest.TestCase):
    FC = {
        "type": "FeatureCollection",
        "features": [{"type": "Feature", "properties": {"shapeName": "Exland"},
                      "geometry": {"type": "MultiPolygon", "coordinates": [[[[20, -20], [21, -20], [21, -19], [20, -20]]]]}}],
    }

    def test_vintage_is_end_of_year_represented(self):
        self.assertEqual(bm.geoboundaries_vintage("2015"), "2015")
        self.assertEqual(bm.geoboundaries_vintage("2015 to 2020"), "2020")
        with self.assertRaises(bm.ManifestError):
            bm.geoboundaries_vintage("")

    def test_pick_url_refuses_simplified_and_http(self):
        self.assertEqual(bm.pick_geoboundaries_url({"gjDownloadURL": "https://g/x/geoBoundaries-BWA-ADM0.geojson"}),
                         "https://g/x/geoBoundaries-BWA-ADM0.geojson")
        with self.assertRaises(bm.ManifestError):
            bm.pick_geoboundaries_url({"gjDownloadURL": "https://g/x/geoBoundaries-BWA-ADM0_simplified.geojson"})
        with self.assertRaises(bm.ManifestError):
            bm.pick_geoboundaries_url({"gjDownloadURL": "http://g/x/geoBoundaries-BWA-ADM0.geojson"})

    def test_entry_is_a_disabled_plain_file_outline(self):
        data = json.dumps(self.FC).encode()
        entry, n = bm.build_adm0_entry(code="XA", name="Exland", archive_url="https://g/x.geojson", file_bytes=data,
                                       vintage="2015", existing=None)
        self.assertEqual(n, 1)
        self.assertEqual((entry["levels"], entry["source"], entry["enabled"]), ("adm0", "geoboundaries", False))
        self.assertNotIn("member", entry)
        self.assertNotIn("name_field", entry)
        self.assertEqual(entry["member_sha256"], bm.hashlib.sha256(data).hexdigest())
        self.assertEqual(entry["bbox"], [19.9, -20.1, 21.1, -18.9])

    def test_entry_refuses_points(self):
        fc = {"type": "FeatureCollection", "features": [{"geometry": {"type": "Point", "coordinates": [1, 2]}}]}
        with self.assertRaises(bm.ManifestError):
            bm.build_adm0_entry(code="XA", name="X", archive_url="https://g", file_bytes=json.dumps(fc).encode(),
                                vintage="2015", existing=None)


class ManifestWriteTest(unittest.TestCase):
    def test_write_is_atomic_and_leaves_no_temp_file(self):
        import tempfile
        with tempfile.TemporaryDirectory() as d:
            path = Path(d) / "manifest.json"
            path.write_text("old", encoding="utf-8")
            bm.write_manifest(path, {"schema_version": 1, "countries": [{"code": "GH", "name": "G"}]})
            self.assertEqual(json.loads(path.read_text(encoding="utf-8"))["countries"][0]["code"], "GH")
            self.assertEqual(sorted(p.name for p in Path(d).iterdir()), ["manifest.json"])

    def test_survey_with_a_failure_does_not_write_the_manifest(self):
        import argparse
        import tempfile
        with tempfile.TemporaryDirectory() as d:
            path = Path(d) / "manifest.json"
            before = bm.format_manifest({"schema_version": 1, "countries": [{"code": "NG", "name": "Old"}]})
            path.write_text(before, encoding="utf-8")

            def fake(iso3, code, name, cache, existing):
                if iso3 == "GHA":
                    raise bm.ManifestError("HDX unreachable")
                row = {k: "" for k in bm.SURVEY_COLUMNS}
                row.update(iso3=iso3, code=code, name=name, planned="adm1", features=1, archive_bytes=1)
                return row, {"code": code, "name": "New"}, None

            real = bm.survey_country
            bm.survey_country = fake
            try:
                args = argparse.Namespace(cache_dir=str(Path(d) / "cache"), iso_3166_2=None, only="NGA,GHA",
                                          manifest=str(path), write_manifest=True, pause=0,
                                          out_csv=str(Path(d) / "s.csv"), out_md=str(Path(d) / "s.md"))
                rc = bm.cmd_survey(args)
            finally:
                bm.survey_country = real
            self.assertEqual(rc, 1)
            self.assertEqual(path.read_text(encoding="utf-8"), before)


class CompareTest(unittest.TestCase):
    @staticmethod
    def _fc(rings):
        return [{"type": "Feature", "properties": {"name": f"U{i}", "pcode": f"P{i}"},
                 "geometry": {"type": "Polygon", "coordinates": [r]}} for i, r in enumerate(rings)]

    def test_geometry_stats_counts_vertices_and_length(self):
        # A 1-degree square on the equator: 5 positions, about 4 x 111.2 km.
        st = bm.geometry_stats(self._fc([[[0, 0], [1, 0], [1, 1], [0, 1], [0, 0]]]))
        self.assertEqual(st["vertices"], 5)
        self.assertAlmostEqual(st["perimeter_km"], 444.8, delta=1.0)

    def test_a_simplification_shows_as_a_subset_with_distant_old_vertices(self):
        dense = [[i / 10, 0] for i in range(11)] + [[1, 0.5], [0.5, 0.2], [0, 0]]
        simple = [[0, 0], [1, 0], [1, 0.5], [0, 0]]
        d = bm.vertex_displacement(self._fc([dense]), self._fc([simple]))
        self.assertEqual(d["new_in_old_share"], 1.0)  # every kept vertex is an old one
        self.assertGreater(d["old_to_new"]["max_m"], 10000)  # dropped vertices are far from any new one
        self.assertEqual(d["new_to_old"]["max_m"], 0)
        same = bm.vertex_displacement(self._fc([dense]), self._fc([dense]))
        self.assertEqual((same["old_to_new"]["max_m"], same["new_to_old"]["max_m"]), (0, 0))

    def test_old_vertices_are_estimated_from_measured_bytes_per_vertex_and_labelled(self):
        def row(code, old_bytes, new_vertices, old_vertices=""):
            r = {k: "" for k in bm.COMPARE_COLUMNS}
            r.update(code=code, old_member_bytes=str(old_bytes), new_vertices=new_vertices, old_vertices=old_vertices)
            if old_vertices:
                r["vertex_ratio"] = round(new_vertices / old_vertices, 3)
            return r
        rows = [row("NG", 4000, 120, 100),       # measured: 40 bytes per vertex, more vertices now
                row("XA", 40000, 300),           # est. 1000 old vertices -> 0.3: strong
                row("XB", 40000, 800),           # 0.8: some
                row("XC", 4000, 100)]            # 1.0: none
        self.assertEqual(bm.estimate_old_vertices(rows), 40.0)
        self.assertEqual([r["simplification_signal"] for r in rows], ["none", "strong", "some", "none"])
        self.assertEqual((rows[1]["est_old_vertices"], rows[1]["est_vertex_ratio"]), (1000, 0.3))
        self.assertEqual(rows[0]["est_old_vertices"], "")  # measured, not estimated
        self.assertIsNone(bm.estimate_old_vertices([row("XA", 40000, 300)]))  # nothing measured: no estimate

    def test_cached_member_is_found_by_checksum_not_by_link(self):
        import tempfile
        with tempfile.TemporaryDirectory() as d:
            good, other = b'{"type":"FeatureCollection","features":[]}', b'{"x":1}'
            (Path(d) / "xxa-1111.bin").write_bytes(_zip({"xxa_admin1.geojson": other}))
            (Path(d) / "xxa-2222.bin").write_bytes(_zip({"xxa_admin1.geojson": good}))
            (Path(d) / "xxa-3333.bin").write_bytes(b"not a zip")
            found = bm.cached_member(Path(d), "XXA", "xxa_admin1.geojson", bm.hashlib.sha256(good).hexdigest())
            self.assertIsNotNone(found)
            self.assertEqual(found[0], good)
            self.assertIsNone(bm.cached_member(Path(d), "XXA", "xxa_admin1.geojson", "0" * 64))


class CreditTest(unittest.TestCase):
    def test_hdx_credit_names_dataset_source_publisher_and_licence(self):
        pkg = {"license_id": "cc-by-igo", "license_title": "CC BY-IGO", "title": "Kenya - Subnational Administrative Boundaries",
               "dataset_source": "IEBC", "organization": {"title": "OCHA FISS"}}
        c = bm.hdx_credit(pkg)
        self.assertEqual(c["license"], "cc-by-igo")
        for part in ("Kenya - Subnational Administrative Boundaries", "Source: IEBC", "OCHA FISS",
                     "Humanitarian Data Exchange", "CC BY-IGO 3.0"):
            self.assertIn(part, c["attribution"])

    def test_osm_sourced_entry_credits_openstreetmap_whatever_its_label(self):
        # P21: Algeria's HDX file is OpenStreetMap data labelled CC BY-IGO. The
        # OSM credit follows the stated source, not only the licence id.
        pkg = {"license_id": "cc-by-igo", "license_title": "CC BY-IGO", "title": "Xland - Subnational Administrative Boundaries",
               "dataset_source": "OpenStreetMap", "organization": {"title": "OCHA FISS"}}
        c = bm.hdx_credit(pkg)
        self.assertEqual(c["license"], "cc-by-igo")
        self.assertIn("© OpenStreetMap contributors", c["attribution"])
        self.assertIn("Open Database License 1.0", c["attribution"])
        for source in ("OpenStreetMap contributors and WFP", "openstreetmap", "OSM via HOT"):
            self.assertTrue(bm.osm_sourced(source), source)
        for source in ("IEBC", "GOSM Agency", "www.gadm.org"):
            self.assertFalse(bm.osm_sourced(source), source)
        plain = bm.hdx_credit({**pkg, "dataset_source": "IEBC"})
        self.assertNotIn("OpenStreetMap", plain["attribution"])
        gb = bm.geoboundaries_credit({"boundaryLicense": "Public Domain", "boundarySource": "OpenStreetMap"})
        self.assertIn("© OpenStreetMap contributors", gb["attribution"])

    def test_unknown_licences_are_refused(self):
        with self.assertRaises(bm.ManifestError):
            bm.hdx_license_id({"license_id": "cc-by-nc"})
        with self.assertRaises(bm.ManifestError):
            bm.geoboundaries_license_id("Some Custom Licence")

    def test_geoboundaries_licences_map_to_the_vocabulary(self):
        self.assertEqual(bm.geoboundaries_license_id("Public Domain"), "public-domain")
        self.assertEqual(bm.geoboundaries_license_id("Creative Commons Attribution 4.0 (CC BY 4.0)"), "cc-by-4.0")
        self.assertEqual(bm.geoboundaries_license_id("Open Data Commons Open Database License 1.0"), "odbl-1.0")
        self.assertEqual(bm.geoboundaries_license_id("Creative Commons Attribution-ShareAlike 3.0 Unported"), "cc-by-sa-3.0")

    def test_odbl_outline_credits_openstreetmap(self):
        c = bm.geoboundaries_credit({"boundaryLicense": "Open Data Commons Open Database License 1.0",
                                     "boundarySource": "OpenStreetMap, Wambacher"})
        self.assertEqual(c["license"], "odbl-1.0")
        self.assertIn("© OpenStreetMap contributors", c["attribution"])
        self.assertIn("PLoS ONE 15(4): e0231866", c["attribution"])
        pd = bm.geoboundaries_credit({"boundaryLicense": "Public Domain", "boundarySource": "Natural Earth"})
        self.assertNotIn("OpenStreetMap", pd["attribution"])


class NamesAuditTest(unittest.TestCase):
    SUBDIVISIONS = [{"code": "ZA-NC", "name": "Northern Cape", "type": "Province"},
                    {"code": "ZA-KZN", "name": "Kwazulu-Natal", "type": "Province"},
                    {"code": "DZ-16", "name": "Alger", "type": "Province"}]

    def test_normalise_ignores_accents_case_punctuation_and_kind_words(self):
        self.assertEqual(bm.normalise_name("KwaZulu Natal"), bm.normalise_name("Kwazulu-Natal"))
        self.assertEqual(bm.normalise_name("Région de l'Atlantique"), "atlantique")

    def test_typo_is_reported_as_close_match(self):
        rows = bm.audit_names(["Nothern Cape", "KwaZulu-Natal", "Alger"], self.SUBDIVISIONS)
        self.assertEqual(len(rows), 1)
        self.assertEqual(rows[0]["closest_iso_code"], "ZA-NC")
        self.assertGreater(rows[0]["similarity"], 0.9)


if __name__ == "__main__":
    unittest.main()
