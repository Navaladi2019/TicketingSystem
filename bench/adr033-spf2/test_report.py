"""python bench/adr033-spf2/test_report.py: the report's verdicts on made-up numbers."""
import contextlib
import io
import json
import os
import random
import tempfile
import unittest

import report
from report import LARGE, ONE, SMALL, TODAY, TWO


def pair(combo):
    rng = random.Random(7)
    return {"combo": combo, "state": TODAY, "block_ms": 5000, "errors": 0,
            "blocks": [{"arm": "ABBA"[i % 4], "at": "", "us": [int(1000 * rng.gauss(30, 3)) for _ in range(100)]} for i in range(16)]}


def round_(combo, state, n, p95, **more):
    load = [] if state == TODAY else [{"s": i, "running": 32, "active": 31, "up": i, "down": i, "hashed": 25 * i, "checked": 25 * i} for i in (1, 2, 3)]
    return {"combo": combo, "state": state, "round": n, "saves": 1000, "p50_ms": p95 / 2, "p95_ms": p95, "p99_ms": p95 + 5, "errors": 0,
            "cores": {"core": 1.5}, "peak_rss_mib": {"core": 200.0}, "pool_waits": {"core": 3}, "wal_sync_ms": 1.0, "cpu_busy_percent": 50.0,
            "files_up": 3, "files_down": 3, "blocks_hashed": 75, "blocks_checked": 75, "mb_s_up": 100.0, "mb_s_down": 110.0, "load": load, **more}


class Report(unittest.TestCase):
    def test_verdict(self):
        v = report.verdict
        self.assertEqual(v(47, 50.0, 0.5), "pass")
        self.assertEqual(v(47, 50.1, 0.5), "**fail**")
        self.assertEqual(v(47, None, 0.5), "not measured")
        self.assertEqual(v(52, 49, 0.5), "pass")
        self.assertIn("adds less", v(52, 54, 0.5))
        self.assertIn("adds more", v(52, 56, 0.5))
        self.assertIn("not resolved", v(52, 54.5, 0.5))
        self.assertIn("not resolved", v(52, 54, None))
        for p95 in (51, 54, 60):  # never a pass by itself on a slow day
            self.assertIn("Technical Architect", v(52, p95, 0.1))

    def test_both_tables_must_pass(self):
        slow = report.verdict(52, 54, 0.5)
        self.assertEqual(report.overall({LARGE: "pass", SMALL: "pass"}), "PASS")
        self.assertEqual(report.overall({LARGE: "pass", SMALL: "**fail**"}), "FAIL")
        self.assertEqual(report.overall({LARGE: slow, SMALL: "**fail**"}), "FAIL")
        self.assertEqual(report.overall({LARGE: "pass", SMALL: slow}), "THE TECHNICAL ARCHITECT RULES")
        self.assertEqual(report.overall({LARGE: "pass"}), "NOT COMPLETE")

    def test_noise_is_the_larger_of_pair_and_rounds(self):
        self.assertEqual(report.noise_of(0.4, [14.0, 14.1, 13.9]), 0.4)
        self.assertAlmostEqual(report.noise_of(0.1, [14.0, 14.0, 13.0, 14.2]), 1.0)
        self.assertIsNone(report.noise_of(None, [14.0]))

    def test_p95_is_the_plain_one(self):
        self.assertEqual(report.p95(sorted(((float(v), 0) for v in range(1, 101)), reverse=True), [100], [1]), 95.0)

    def render(self, rounds, pairs):
        with tempfile.TemporaryDirectory() as d:
            for name, rows in (("rounds-x.jsonl", rounds), ("pair-x.jsonl", pairs)):
                with open(os.path.join(d, name), "w", encoding="utf-8") as f:
                    f.writelines(json.dumps(r) + "\n" for r in rows)
            out = io.StringIO()
            with contextlib.redirect_stdout(out):
                report.main(d)
            return out.getvalue()

    def rounds(self, one, two, **more):
        """Round 0 is thrown away, so it gets times that would change every verdict."""
        return [round_(c, s, n, 900 if n == 0 else p + n / 10, **more) for c in (LARGE, SMALL) for n in range(5) for s, p in ((TODAY, 40), (ONE, one), (TWO, two))]

    def test_first_line(self):
        pairs = [pair(LARGE), pair(SMALL)]
        self.assertIn("one process: FAIL. In two processes: PASS", self.render(self.rounds(60, 45), pairs).splitlines()[0])
        self.assertIn("one process: PASS. In two processes: PASS", self.render(self.rounds(45, 45), pairs).splitlines()[0])

    def test_a_trial_shows_no_time_and_no_verdict(self):
        text = self.render(self.rounds(60, 45, trial=True), [dict(pair(LARGE), trial=True)])
        self.assertIn("TRIAL", text)
        for word in ("PASS", "FAIL", "Line: 50 ms", "60."):
            self.assertNotIn(word, text)

    def test_thin_load_and_flags_are_shown(self):
        rows = self.rounds(45, 45)
        bad = next(r for r in rows if r["state"] == ONE and r["round"] == 2)
        bad["load"][1].update(running=12, hashed=25, checked=25)  # no block moved in this second
        bad["flags"] = ["slow host probe"]
        text = self.render(rows, [pair(LARGE), pair(SMALL)])
        self.assertIn("| 12 / 32 | 1 of 12 |", text)
        self.assertIn("| 300 / 300 | 1 |", text)
        self.assertIn(f"Flagged: {ONE}, round 2: slow host probe", text)


if __name__ == "__main__":
    unittest.main()
