#!/usr/bin/env python3
"""Known-answer checks for diagnose.py: python3 bench/tools/diagnose_test.py"""
import json, os, sys, tempfile, unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import diagnose


def journal(*steps, end='completed', error=''):
    """A journal of (tool, args, result text, failed) steps, torn at the end."""
    out = []
    for i, (tool, args, content, failed) in enumerate(steps):
        out += [('usage', dict(prompt_tokens=100 * (i + 1), completion_tokens=5)),
                ('message', dict(role='assistant', tool_calls=[dict(id=str(i), function=dict(name=tool, arguments=json.dumps(args)))])),
                ('tool_result', dict(id=str(i), result=dict(content=content, error=failed)))]
    out.append(('run_finished', dict(status=end, error=error)))
    f = tempfile.NamedTemporaryFile('w', suffix='.jsonl', delete=False)
    f.write('\n'.join(json.dumps(dict(type=t, data=d)) for t, d in out) + '\n{"type":"usa')
    f.close()
    s = diagnose.read_journal(f.name)
    os.unlink(f.name)
    return s


READ = ('read_file', {'path': 'a'}, 'x', False)
EDIT = ('edit_file', {'path': 'a'}, 'ok', False)
TEST = ('shell', {'command': 'go test ./...'}, '{"exit_code":0}', False)
FAIL = ('shell', {'command': 'go test ./...'}, '{"exit_code":1}', True)


class Diagnose(unittest.TestCase):
    def test_reasons(self):
        for want, s in {
            'without changing': journal(READ),
            'without running a test': journal(EDIT),
            'tests failing': journal(EDIT, FAIL),
            'after its last test': journal(EDIT, TEST, EDIT),
            'answer was wrong': journal(EDIT, TEST),
            'permission': journal(READ, end='needs_permission'),
            'ran out of': journal(READ, end='budget_exhausted'),
            'no model reply': journal(end='failed'),
        }.items():
            self.assertIn(want, diagnose.reason(s))

    def test_waste(self):
        self.assertEqual(journal(READ, READ).get('repeats'), 1)
        self.assertEqual(journal(READ, EDIT, READ).get('repeats'), 0)
        s = journal(('write_file', {}, 'cannot write /tmp/x1/a.go at line 12', True), FAIL)
        self.assertEqual(dict(s['errors']), {'write_file: cannot write PATH at line N': 1, 'shell: command exited non-zero': 1})
        self.assertEqual(s['peak'], 200)

    def test_points_lost(self):
        with tempfile.TemporaryDirectory() as root:
            for i, passed in enumerate((True, False)):
                d = os.path.join(root, str(i), 'tasks', 't')
                os.makedirs(d)
                with open(os.path.join(d, 'result.json'), 'w') as f:
                    json.dump(dict(task_id='t', oracle=dict(checks=[
                        dict(id='a', weight=0.4, detail='why', **{'pass': passed}), dict(id='diagnostic', weight=0, **{'pass': False})])), f)
            self.assertEqual(diagnose.points_lost([os.path.join(root, '0'), os.path.join(root, '1')]), {('t', 'a'): [0.4, 2, 'why']})


if __name__ == '__main__':
    unittest.main()
