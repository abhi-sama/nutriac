import ast
import unittest
from corpus import CASES
from render import LANGUAGES, render
from run import summaries

class CorpusTests(unittest.TestCase):
    def test_pinned_fixture_integrity(self):
        self.assertEqual(len(CASES),30)
        self.assertEqual(len({c.name for c in CASES}),len(CASES))
        self.assertEqual(sum(len(c.mutations) for c in CASES),180)
        self.assertEqual(sum(len(c.witnesses) for c in CASES),155)
        for case in CASES:
            self.assertEqual(len({m.name for m in case.mutations}),len(case.mutations))
            for mutation in case.mutations:
                self.assertNotEqual(case.body,case.variant(mutation))
                ast.parse(case.variant(mutation))
            for language in LANGUAGES:
                for mutation in [None,*case.mutations]:
                    source=render(case,language,mutation)
                    self.assertEqual(source,render(case,language,mutation))
                    self.assertTrue(source)
                    if language=="python":
                        compile(source,"fixture.py","exec")

    def test_admission_requires_independent_runtime_witness(self):
        def row(name,language,outcome,good=False):
            return {"case":"lookup","category":"bounds","variant":name,
                    "language":language,"good":good,"outcome":outcome}
        results=[
            row("good","nutria","correct",True),
            row("good","go","correct",True),
            row("real","nutria","static_reject"),
            row("real","go","silent_wrong"),
            row("static_only","nutria","static_reject"),
            row("static_only","go","no_witness"),
            row("tool_failure","nutria","tool_error"),
            row("tool_failure","go","silent_wrong"),
            row("hygiene","go","static_hygiene"),
            row("hygiene","nutria","runtime_contained"),
        ]
        s=summaries(results)
        self.assertEqual(s["attempted_mutants"],4)
        self.assertEqual(s["admitted_mutants"],2)
        self.assertEqual(s["unconfirmed_mutants"],["lookup/static_only"])
        self.assertEqual(s["tool_error_mutants"],["lookup/tool_failure"])
        self.assertEqual(s["by_category"]["all"]["nutria"]["static_reject"],1)
        self.assertEqual(s["by_category"]["all"]["go"]["static_hygiene"],1)

if __name__=="__main__":
    unittest.main()
