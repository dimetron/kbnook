"""Tests of kb.py: python3 -B test_kb.py"""
import json, os, pathlib, subprocess, sys, tempfile, unittest

KB = pathlib.Path(__file__).resolve().parent / "kb.py"


class Reading(unittest.TestCase):
    def setUp(self):
        t = tempfile.TemporaryDirectory()
        self.addCleanup(t.cleanup)
        self.home = pathlib.Path(t.name)
        (self.home / "runs.json").write_text(json.dumps({"r": {"data": t.name, "notebook": "n"}}))
        self.bundle = self.home / "bundles" / "n"
        self.bundle.mkdir(parents=True)
        fake = self.home / "kbnook"  # prints what the real one would
        # The note's head, which --raw leaves out, and then its body.
        fake.write_text(f"#!/bin/sh\ncase \"$*\" in *--raw*) ;; *) cat {self.home}/head 2>/dev/null ;; esac\ncat {self.home}/out\n")
        fake.chmod(0o755)

    def kb(self, *args):
        env = os.environ | {"PATH": f"{self.home}:{os.environ['PATH']}"}
        return subprocess.run([KB, self.home, "r", *args], capture_output=True, env=env, check=True).stdout

    def test_index_is_the_stored_one(self):
        (self.home / "out").write_text("# made from the notes\n")
        (self.bundle / "index.md").write_text('---\nokf_version: "0.2"\n---\n\n# on trial\n')
        for args in (["index"], ["/index"], ["index.md"], ["/index.md"], ["--raw", "index"]):
            with self.subTest(args):
                self.assertEqual(self.kb("note", "read", *args), b"# on trial\n")

    def test_a_cut_keeps_characters_whole(self):
        text = "a" + "\u00e9" * 20000
        (self.home / "out").write_text(text, encoding="utf-8")
        first = self.kb("note", "read", "x").decode()
        body, _, marker = first.partition("\n\n[truncated")
        offset = marker.split("--offset ")[1].split("]")[0]
        self.assertEqual(body + self.kb("note", "read", "x", "--offset", offset).decode(), text)


    def test_offsets_count_the_body_only(self):
        (self.home / "head").write_text("x  Note\nBacklinks:   " + "a, " * 20000 + "\n\n")
        (self.home / "out").write_text("b" * 32000 + "c" * 10)
        first = self.kb("note", "read", "x").decode()
        self.assertTrue(first.startswith("x  Note\n"))
        self.assertEqual(first.count("b"), 32000)
        self.assertIn("--offset 32000]", first)
        self.assertEqual(self.kb("note", "read", "x", "--offset", "32000").decode().rsplit("\n", 1)[-1], "c" * 10)


    def test_an_offset_outside_the_body_is_an_error(self):
        (self.home / "out").write_text("body")
        for offset in ("-1", "-100", "5"):
            with self.subTest(offset):
                with self.assertRaises(subprocess.CalledProcessError) as e:
                    self.kb("note", "read", "x", "--offset", offset)
                self.assertIn(b"4 bytes", e.exception.stdout)
        self.assertEqual(len((self.home / "r.log").read_text().splitlines()), 3)

    def test_a_failed_second_read_is_an_error(self):
        fake = self.home / "kbnook"
        fake.write_text("#!/bin/sh\ncase \"$*\" in *--raw*) echo gone >&2; exit 1 ;; esac\necho the note\n")
        with self.assertRaises(subprocess.CalledProcessError) as e:
            self.kb("note", "read", "x")
        self.assertEqual(e.exception.stdout, b"gone\n")

    def test_line_endings_of_the_index(self):
        (self.bundle / "index.md").write_bytes(b'---\r\nokf_version: "0.2"\r\n---\r\n\r\n# on trial\r\n')
        self.assertEqual(self.kb("note", "read", "index"), b"# on trial\n")

    def test_a_missing_stored_index_is_an_error(self):
        (self.home / "out").write_text("# made from the notes\n")
        with self.assertRaises(subprocess.CalledProcessError) as e:
            self.kb("note", "read", "index")
        self.assertIn(b"no stored index", e.exception.stdout)


if __name__ == "__main__":
    unittest.main()
