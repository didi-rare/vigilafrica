#!/usr/bin/env python3
"""Offline tests for report.py. Run: python -I scripts/bench-continental-ingest/test_report.py"""

from __future__ import annotations

import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import report  # noqa: E402

HEADER = "id,country_code,started_at,completed_at,status,events_fetched,events_stored,eonet_requests,gdacs_requests,scheduler_run_started_at,error\n"


def row(i, code, start, end, status, fetched=1, stored=1, eonet=2, gdacs=0, batch="", error=""):
    return f"{i},{code},{start},{end},{status},{fetched},{stored},{eonet},{gdacs},{batch},{error}\n"


# Two scheduler runs of three countries, one legacy row, one row still running.
B1 = "2026-11-30 10:00:00+00"
B2 = "2026-11-30 11:00:00.123456789+00"
FIXTURE = HEADER + "".join([
    row(1, "NG", "2026-11-30 09:00:00+00", "2026-11-30 09:00:02+00", "success"),  # before 000020
    row(2, "AO", "2026-11-30 10:00:00+00", "2026-11-30 10:00:03+00", "success", eonet=2, gdacs=0, batch=B1),
    row(3, "BF", "2026-11-30 10:00:04+00", "2026-11-30 10:00:10+00", "degraded", eonet=2, gdacs=5, batch=B1),
    row(4, "BJ", "2026-11-30 10:00:11+00", "2026-11-30 10:00:12+00", "failure", eonet=4, gdacs=0, batch=B1,
        error='"unexpected EONET status: 404"'),
    row(5, "BF", "2026-11-30 11:00:00.2+00", "2026-11-30 11:06:00.2+00", "success", eonet=2, gdacs=1, batch=B2),
    row(6, "BJ", "2026-11-30 11:06:01+00", "", "running", eonet=0, gdacs=0, batch=B2),
])


class ReportTest(unittest.TestCase):
    def setUp(self):
        self.s = report.summarise(report.read_runs(FIXTURE))

    def test_groups_country_runs_into_scheduler_runs(self):
        pr = self.s["per_run"]
        self.assertEqual(len(pr), 2)
        self.assertEqual(self.s["unrecorded"], 1)
        r1 = pr[0]
        self.assertEqual((r1["countries"], r1["first_country"]), (3, "AO"))
        self.assertEqual((r1["eonet_requests"], r1["gdacs_requests"]), (8, 5))
        self.assertEqual((r1["success"], r1["degraded"], r1["failure"]), (1, 1, 1))
        self.assertEqual(r1["wall_s"], 12.0)
        # run 1 ended 10:00:12, run 2 started 11:00:00.123
        self.assertAlmostEqual(r1["gap_to_next_s"], 3588.1, places=1)
        self.assertEqual(pr[1]["running"], 1)

    def test_degraded_share_counts_completed_country_runs_only(self):
        # 5 completed (the running row is not counted), 1 degraded
        self.assertEqual((self.s["completed"], self.s["degraded"], self.s["failed"]), (5, 1, 1))
        self.assertAlmostEqual(self.s["degraded_share"], 0.2)

    def test_per_country(self):
        bf = next(c for c in self.s["per_country"] if c["country"] == "BF")
        self.assertEqual((bf["runs"], bf["degraded"], bf["success"]), (2, 1, 1))
        self.assertEqual((bf["gdacs_max"], bf["gdacs_total"], bf["max_s"]), (5, 6, 360.0))

    def test_check_flags_degraded_share_lease_and_overlap(self):
        failures = report.check_failures(self.s)
        self.assertTrue(any("degraded share 20.0%" in f for f in failures), failures)
        self.assertTrue(any("longer than 300 s" in f for f in failures), failures)
        self.assertFalse(any("started before" in f for f in failures), failures)

    def test_overlap_is_detected(self):
        overlapping = HEADER + row(1, "AO", "2026-11-30 10:00:00+00", "2026-11-30 10:02:00+00", "success",
                                   batch="2026-11-30 10:00:00+00") + \
            row(2, "AO", "2026-11-30 10:01:00+00", "2026-11-30 10:01:30+00", "success", batch="2026-11-30 10:01:00+00")
        s = report.summarise(report.read_runs(overlapping))
        self.assertEqual(len(s["overlaps"]), 1)

    def test_timestamps_keep_their_offset_with_nanoseconds(self):
        # A regression: the fraction once swallowed the offset's digits, so a
        # non-UTC timestamp was read as UTC.
        dt = report.parse_ts("2026-11-30 11:00:00.123456789+01")
        self.assertEqual(dt.utcoffset().total_seconds(), 3600)
        self.assertEqual(dt.microsecond, 123456)
        self.assertEqual(report.parse_ts("2026-11-30T17:28:19.471973815Z").timestamp(), 1796059699.471973)

    def test_missing_columns_are_refused(self):
        with self.assertRaises(SystemExit):
            report.read_runs("id,country_code,started_at\n1,NG,2026-11-30 10:00:00+00\n")

    def test_window_is_validated_before_it_reaches_sql(self):
        with self.assertRaises(SystemExit):
            report.validate_window("2026-11-30'; DROP TABLE events; --", "2026-12-01T00:00:00Z")
        report.validate_window("2026-11-30T00:00:00+00:00", "2026-12-01T00:00:00Z")

    def test_main_writes_reports_from_a_csv_and_check_exits_1(self):
        with tempfile.TemporaryDirectory() as d:
            src = Path(d) / "runs.csv"
            src.write_text(FIXTURE, encoding="utf-8")
            out = Path(d) / "out"
            self.assertEqual(report.main(["--csv", str(src), "--out", str(out), "--check"]), 1)
            for name in ("summary.md", "per-run.csv", "per-country.csv"):
                self.assertTrue((out / name).is_file(), name)
            md = (out / "summary.md").read_text(encoding="utf-8")
            self.assertIn("Degraded country-runs: 1 of 5 = 20.0%", md)

    def test_base_url_mode_counts_distinct_country_runs(self):
        bodies = [
            {"last_ingestion_by_country": {"NG": {"status": "success", "completed_at": "t1"},
                                           "GH": {"status": "degraded", "completed_at": "t1"}}},
            {"last_ingestion_by_country": {"NG": {"status": "success", "completed_at": "t1"},  # same run again
                                           "GH": {"status": "success", "completed_at": "t2"}}},
        ]
        it = iter(bodies)
        seen = report.poll("http://x", hours=0.1, every_min=6, sleep=lambda s: None, fetch=lambda u: next(it))
        self.assertEqual(len(seen), 3)
        md = report.render_polled(seen, "http://x", 0.1, 6)
        self.assertIn("Degraded: 1 of 3 = 33.3%", md)


    def test_check_fails_when_a_row_after_000020_lacks_metrics(self):
        healthy = HEADER + "".join([
            row(1, "NG", "2026-11-30 09:00:00+00", "2026-11-30 09:00:02+00", "success", eonet="", gdacs=""),  # before
            row(2, "AO", "2026-11-30 10:00:00+00", "2026-11-30 10:00:03+00", "success", batch=B1),
            row(3, "BF", "2026-11-30 10:00:04+00", "2026-11-30 10:00:10+00", "success", batch=B1),
        ])
        gap = healthy + row(4, "BJ", "2026-11-30 10:00:11+00", "2026-11-30 10:00:12+00", "success", eonet="", gdacs="")
        self.assertEqual(report.check_failures(report.summarise(report.read_runs(healthy))), [])
        failures = report.check_failures(report.summarise(report.read_runs(gap)))
        self.assertEqual(len(failures), 1)
        self.assertIn("1 completed country-run(s) written after migration 000020 lack metrics (ids 4)", failures[0])
        # An explicit start covers the legacy row too.
        since = report.parse_ts("2026-11-30 08:00:00+00")
        self.assertEqual(len(report.summarise(report.read_runs(healthy), since)["missing_metrics"]), 1)
        with tempfile.TemporaryDirectory() as d:
            src = Path(d) / "runs.csv"
            src.write_text(gap, encoding="utf-8")
            self.assertEqual(report.main(["--csv", str(src), "--out", str(Path(d) / "o"), "--check"]), 1)
            src.write_text(healthy, encoding="utf-8")
            self.assertEqual(report.main(["--csv", str(src), "--out", str(Path(d) / "p"), "--check"]), 0)

    def test_check_fails_when_no_row_has_metrics(self):
        # Total loss: with no row carrying metrics there is no "first recorded
        # row" to start from, and the check must not pass by default (review
        # round 2: one blank row passed).
        blank = HEADER + row(1, "NG", "2026-11-30 10:00:00+00", "2026-11-30 10:00:02+00", "success", eonet="", gdacs="")
        s = report.summarise(report.read_runs(blank))
        self.assertEqual([r["id"] for r in s["missing_metrics"]], [1])
        self.assertIn("lack metrics (ids 1)", report.check_failures(s)[0])
        # A row still running has nothing to record yet.
        running = HEADER + row(1, "NG", "2026-11-30 10:00:00+00", "", "running", eonet="", gdacs="")
        self.assertEqual(report.summarise(report.read_runs(running))["missing_metrics"], [])
        with tempfile.TemporaryDirectory() as d:
            src = Path(d) / "runs.csv"
            src.write_text(blank, encoding="utf-8")
            self.assertEqual(report.main(["--csv", str(src), "--out", str(Path(d) / "o"), "--check"]), 1)


if __name__ == "__main__":
    unittest.main(verbosity=1)
