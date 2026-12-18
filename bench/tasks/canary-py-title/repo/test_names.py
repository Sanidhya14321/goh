import unittest
from names import display_name


class Names(unittest.TestCase):
    def test_order(self):
        self.assertEqual(display_name(" Ada ", "Lovelace"), "Lovelace, Ada")

    def test_case(self):
        self.assertEqual(display_name("ronald", "mcdonald"), "Mcdonald, Ronald")
        self.assertEqual(display_name("Ronald", "McDonald"), "Mcdonald, Ronald")


if __name__ == "__main__":
    unittest.main()
