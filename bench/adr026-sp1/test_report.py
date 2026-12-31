"""python bench/adr026-sp1/test_report.py: the report's verdicts on made-up numbers."""
import random
import unittest

import report


def blocks(added, drift=1.0, saves=150, seed=3):
    """96 blocks A B B A on a machine that drifts; arm B is `added` ms slower."""
    rng, level, out = random.Random(seed), 0.0, []
    for i in range(96):
        arm = "ABBA"[i % 4]
        level = 0.8 * level + rng.gauss(0, drift)
        base = 30 + level + (added if arm == "B" else 0)
        out.append({"arm": arm, "us": [int(1000 * (base + rng.gammavariate(4, 2))) for _ in range(saves)]})
    return out


class Report(unittest.TestCase):
    def pair(self, added):
        diff, _, _, low, high = report.pair_difference(blocks(added))
        self.assertLessEqual(low, diff)
        self.assertLessEqual(diff, high)
        return report.pair_verdict(low, high)

    def test_pairs(self):
        self.assertEqual(self.pair(0), "pass")
        self.assertEqual(self.pair(3), "**miss**")
        self.assertEqual(self.pair(1), "**not resolved**")

    def test_p95_is_the_plain_one(self):
        ranked = sorted(((float(v), 0) for v in range(1, 101)), reverse=True)
        self.assertEqual(report.p95(ranked, [100], [1]), 95.0)

    def test_rounds(self):
        v = lambda today, p95, noise=0.5, combo="create, gaps, large tenant", state="1 each": report.verdict(combo, state, today, p95, noise)
        self.assertEqual(v(47, 50.0), "pass")
        self.assertEqual(v(47, 50.1), "**miss**")
        self.assertEqual(v(52, 54), "pass")
        self.assertEqual(v(52, 56), "**miss**")
        self.assertEqual(v(52, 54.5), "**not resolved**")
        self.assertEqual(v(52, 55.2), "**not resolved**")
        self.assertIn("not resolved", v(52, 53, noise=None))
        self.assertEqual(v(47, 90, combo="create, gapless, large tenant"), "")
        self.assertEqual(v(47, 90, state="0 handlers, no row"), "")

    def test_noise_is_the_larger_of_pair_and_rounds(self):
        self.assertEqual(report.noise_of(0.4, [14.0, 14.1, 13.9, 14.2], True), 0.4)
        self.assertAlmostEqual(report.noise_of(0.1, [14.0, 14.0, 13.0, 14.2], True), 1.0)
        self.assertIsNone(report.noise_of(None, [14.0, 14.1], True))  # a table with pairs needs its pair
        self.assertAlmostEqual(report.noise_of(None, [14.0, 15.0], False), 0.5)  # gapless has none

    def test_against_the_headroom(self):
        self.assertEqual(report.headroom(2.0, 0.5), "less")
        self.assertEqual(report.headroom(3.5, 0.5), "**more**")
        self.assertEqual(report.headroom(2.5, 0.5), "**not resolved against 2.8 ms**")
        self.assertEqual(report.headroom(3.1, 0.5), "**not resolved against 2.8 ms**")
        self.assertIn("not resolved", report.headroom(0.0, None))


if __name__ == "__main__":
    unittest.main()
