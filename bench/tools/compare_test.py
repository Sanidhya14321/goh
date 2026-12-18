#!/usr/bin/env python3
"""Known-answer checks for compare.py's statistics: python3 bench/tools/compare_test.py"""
import os, sys, unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import compare


class Stats(unittest.TestCase):
    def test_sign_test(self):
        self.assertAlmostEqual(compare.sign_test([1] * 6), 0.03125)  # 2 * 0.5^6
        self.assertAlmostEqual(compare.sign_test([1, -1]), 1.0)
        self.assertEqual(compare.sign_test([0, 0]), 1.0)
        self.assertAlmostEqual(compare.sign_test([1] * 8 + [-1] * 2), 0.109375)

    def test_bootstrap(self):
        lo, hi = compare.bootstrap_ci([0.5] * 10)
        self.assertEqual((lo, hi), (0.5, 0.5))
        lo, hi = compare.bootstrap_ci([0, 1] * 20)
        self.assertTrue(lo < 0.5 < hi and hi - lo < 0.4)

    def test_pass_all_and_report(self):
        base = {"a": {"n": 3, "solved": 3, "input": 300}, "b": {"n": 3, "solved": 1, "input": 300}}
        new = {"a": {"n": 3, "solved": 3, "input": 150}, "b": {"n": 3, "solved": 3, "input": 150}}
        self.assertEqual(compare.pass_all(base), 0.5)
        out = "\n".join(compare.stats([("base", base), ("new", new)]))
        self.assertIn("pass^3 50%", out)
        self.assertIn("1 better, 0 worse, 2 shared tasks", out)
        self.assertIn("input tokens -50 per attempt", out)

    def test_edit_errors(self):
        rows = [{"task": "a", "scored": True, "resolved": True, "tool_stats": {"edit_file": {"calls": 4, "errors": 1}, "shell": {"calls": 9, "errors": 9}}}]
        out = "\n".join(compare.stats([("x", compare.per_task(rows))]))
        self.assertIn("edit errors 1/4 (25%)", out)


if __name__ == "__main__":
    unittest.main()
