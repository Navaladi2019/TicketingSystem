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


def round_(combo, state, n, p95, moving=31, **more):
    load = [] if state == TODAY else [{"s": i, "running": 32, "active": moving, "up": i, "down": i, "hashed": 25 * i, "checked": 25 * i} for i in (1, 2, 3)]
    return {"combo": combo, "state": state, "round": n, "saves": 1000, "p50_ms": p95 / 2, "p95_ms": p95, "p99_ms": p95 + 5, "errors": 0, "seconds": 3.0, "failed_transfers": 0, "pool_wait_ms": {"core": 6000.0},
            "cores": {"core": 1.5}, "peak_rss_mib": {"core": 200.0}, "pool_waits": {"core": 3}, "wal_sync_ms": 1.0, "cpu_busy_percent": 50.0,
            "files_up": 3, "files_down": 3, "blocks_hashed": 75, "blocks_checked": 75, "mb_s_up": 100.0, "mb_s_down": 110.0, "load": load, **more}


class Report(unittest.TestCase):
    def judge(self, today, p95, pair=0.5, **more):
        rows = lambda state, v, **m: [round_(LARGE, state, n, v, **m) for n in (1, 2, 3, 4)]
        return report.judge(rows(ONE, p95, **more), rows(TODAY, today), pair)

    def test_one_table(self):
        status = lambda *a, **k: self.judge(*a, **k)["status"]
        self.assertEqual(status(47, 50.0), "PASS")
        self.assertEqual(status(47, 50.1), "FAIL")
        self.assertEqual(status(52, 49), "PASS")
        self.assertEqual(report.judge([], [], 0.5)["status"], "NOT COMPLETE")
        for p95 in (51, 54, 60):  # never a pass by itself on a slow day
            self.assertEqual(status(52, p95), "THE TECHNICAL ARCHITECT RULES")
        self.assertIn("adds less", self.judge(52, 54)["detail"])
        self.assertIn("adds more", self.judge(52, 56)["detail"])
        self.assertIn("not resolved", self.judge(52, 54.5)["detail"])
        self.assertIn("not resolved", self.judge(52, 54, pair=None)["detail"])
        self.assertEqual(status(47, 60, moving=5), "FAIL")  # more load wouldn't make it faster

    def test_what_is_missing(self):
        why = lambda state=ONE, **m: report.missing(round_(LARGE, state, 1, 40, **m))
        self.assertEqual(why(), [])
        self.assertEqual(why(moving=28), [])
        self.assertIn("moving bytes", why(moving=27)[0])
        self.assertIn("moving bytes", why(load=[])[0])
        self.assertIn("one direction", why(files_up=0)[0])
        self.assertEqual(why(files_up=50, files_down=50, failed_transfers=1), [])
        self.assertIn("transfers failed", why(files_up=50, files_down=50, failed_transfers=2)[0])
        self.assertEqual(why(saves=990, errors=10), [])
        self.assertIn("saves failed", why(saves=989, errors=11)[0])
        self.assertEqual(why(TODAY), [])  # no transfers belong there
        self.assertIn("no save", why(TODAY, saves=0, errors=9)[0])

    def test_both_tables_must_pass(self):
        t = lambda status, within=False: {"status": status, "value": 45.0, "noise": 1.0, "missing": [], "flags": [], "detail": "", "within": within}
        first = lambda a, b: report.overall({LARGE: a, SMALL: b}).split(" [")[0]
        slow = t("THE TECHNICAL ARCHITECT RULES")
        self.assertEqual(first(t("PASS"), t("PASS")), "PASS")
        self.assertEqual(first(t("PASS"), t("FAIL")), "FAIL")
        self.assertEqual(first(slow, t("FAIL")), "FAIL")
        self.assertEqual(first(t("PASS"), slow), "THE TECHNICAL ARCHITECT RULES")
        self.assertEqual(report.overall({LARGE: t("PASS")}).split(" [")[0], "NOT COMPLETE")
        self.assertEqual(first(t("PASS"), t("PASS", True)), "PASS, WITHIN THE NOISE")
        self.assertEqual(first(t("FAIL", True), t("PASS", True)), "FAIL, WITHIN THE NOISE")
        self.assertEqual(first(t("FAIL", True), t("FAIL")), "FAIL")  # one fails clearly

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

    def first(self, rows):
        """The first line, split into one process and two processes."""
        line = self.render(rows, [pair(LARGE), pair(SMALL)]).splitlines()[0]
        one, two = line.split(" In two processes: ")
        return one.removeprefix("**In one process: "), two

    def change(self, rows, state, **more):
        for r in rows:
            if r["state"] == state:
                r.update(more)
        return rows

    def test_first_line(self):
        one, two = self.first(self.rounds(60, 40))
        self.assertTrue(one.startswith("FAIL ["), one)
        self.assertTrue(two.startswith("PASS ["), two)
        self.assertIn("large tenant: p95 60.2 ms, 10.2 ms over the line, noise ", one)
        self.assertIn("small tenants: p95 40.2 ms, 9.8 ms below the line, noise ", two)
        rows = self.change(self.rounds(45, 45), TWO, mb_s_up=40.0, mb_s_down=44.0)
        self.assertIn("MB/s compared with one process: large tenant 40%, small tenants 40%", self.first(rows)[1])

    def test_no_pass_when_every_save_failed(self):
        rows = self.rounds(0, 0)
        for r in rows:
            r.update(saves=0, errors=50, p95_ms=0.0)
        for text in self.first(rows):
            self.assertTrue(text.startswith("PASS NOT PROVEN: large tenant: no save succeeded (rounds 1, 2, 3, 4)"), text)

    def test_no_pass_when_no_transfer_ran(self):
        rows = self.rounds(40, 40)
        for s in (ONE, TWO):
            self.change(rows, s, load=[], files_up=0, files_down=0, blocks_hashed=0, blocks_checked=0, mb_s_up=0, mb_s_down=0)
        for text in self.first(rows):
            self.assertTrue(text.startswith("PASS NOT PROVEN: large tenant: fewer than 28 transfers moving bytes"), text)

    def test_no_pass_when_most_transfers_wait(self):
        rows = self.rounds(60, 45)
        for r in rows:
            if r["state"] == TWO:
                r["load"] = [dict(x, active=5) for x in r["load"]]  # 32 stay open
        one, two = self.first(rows)
        self.assertTrue(one.startswith("FAIL ["), one)
        self.assertTrue(two.startswith("PASS NOT PROVEN: large tenant: fewer than 28"), two)

    def test_no_pass_when_saves_of_today_are_missing(self):
        for text in self.first(self.change(self.rounds(40, 40), TODAY, saves=0, errors=9, p95_ms=0.0)):
            self.assertTrue(text.startswith("PASS NOT PROVEN: large tenant: today: no save succeeded"), text)

    def test_one_bad_round_is_enough(self):
        rows = self.rounds(40, 40)
        next(r for r in rows if r["state"] == ONE and r["round"] == 3)["files_up"] = 0
        one, two = self.first(rows)
        self.assertTrue(one.startswith("PASS NOT PROVEN: large tenant: no file finished in one direction (round 3) ["), one)
        self.assertTrue(two.startswith("PASS ["), two)

    def test_other_flags_are_named_for_pass_and_fail(self):
        rows = self.rounds(60, 40)
        for r in rows:
            if r["round"] in (1, 2) and r["state"] != TODAY:
                r["flags"] = ["slow host probe"]
        one, two = self.first(rows)
        self.assertTrue(one.startswith("FAIL, with flagged rounds: large tenant: slow host probe (rounds 1, 2); small"), one)
        self.assertTrue(two.startswith("PASS, with flagged rounds: large tenant: slow host probe (rounds 1, 2); small"), two)

    def test_within_the_noise(self):
        one, two = self.first(self.rounds(49.7, 50.1))
        self.assertTrue(one.startswith("PASS, WITHIN THE NOISE ["), one)
        self.assertTrue(two.startswith("FAIL, WITHIN THE NOISE ["), two)
        # The state's own rounds count too: today is steady here.
        rows = [round_(LARGE, ONE, n, v) for n, v in enumerate((40, 45, 45, 45), 1)]
        todays = [round_(LARGE, TODAY, n, 40) for n in (1, 2, 3, 4)]
        self.assertTrue(report.judge(rows, todays, 0.1)["within"])

    def smoke(self, rows):
        out = io.StringIO()
        with tempfile.TemporaryDirectory() as d, contextlib.redirect_stdout(out):
            with open(os.path.join(d, "rounds-x.jsonl"), "w", encoding="utf-8") as f:
                f.writelines(json.dumps(r) + "\n" for r in rows)
            return report.smoke(d), out.getvalue()

    def smoke_with(self, state=ONE, **more):
        """One round 0 is changed: every round of the smoke run counts."""
        rows = self.rounds(40, 40)
        next(r for r in rows if r["state"] == state and r["round"] == 0).update(more)
        return self.smoke(rows)

    def test_the_smoke_run_stops_for_a_broken_harness(self):
        self.assertEqual(self.smoke([])[0], 1)
        for why, more in {"no block moved": {"blocks_hashed": 0}, "no block moved in": {"blocks_checked": 0}, "transfers failed": {"failed_transfers": 1},
                          "no save succeeded": {"saves": 0, "errors": 9}, "saves failed": {"errors": 11}}.items():
            code, text = self.smoke_with(**more)
            self.assertEqual(code, 1, why)
            self.assertIn("STOP\n- create, gaps, large tenant, 32 transfers, one process, round 0: ", text)
            self.assertIn(why, text)
        self.assertEqual(self.smoke_with(TODAY, saves=0, errors=9)[0], 1)

    def test_the_smoke_run_goes_on_with_thin_load(self):
        code, text = self.smoke(self.rounds(900, 900, trial=True))  # its times don't count
        self.assertEqual(code, 0)
        self.assertNotIn("Note", text)
        for why, more in {"fewer than 28": {"load": [{"active": 5}]}, "no file finished in one direction": {"files_up": 0}}.items():
            code, text = self.smoke_with(**more)
            self.assertEqual(code, 0, why)
            self.assertIn("go on", text)
            self.assertIn("Note, doesn't stop the slot: create, gaps, large tenant, 32 transfers, one process, round 0: " + why, text)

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
        self.assertIn("| core 2.0 |", text)  # 6 s of waiting in a round of 3 s
        self.assertIn(f"Flagged: {ONE}, round 2: slow host probe", text)


if __name__ == "__main__":
    unittest.main()
