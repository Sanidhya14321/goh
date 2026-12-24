import json, pathlib, sys, tempfile, unittest

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))
import grade


class Transcript(unittest.TestCase):
    def test_graders_see_calls_results_and_reply(self):
        rows = [
            ('message', {'role': 'user', 'content': 'do it'}),
            ('usage', {'prompt_tokens': 10, 'completion_tokens': 2}),
            ('message', {'role': 'assistant', 'content': '', 'tool_calls': [{'id': '1', 'function': {'name': 'write_file', 'arguments': '{"path":"a.md"}'}}]}),
            ('message', {'role': 'tool', 'tool_call_id': '1', 'content': '{"content":"wrote"}'}),
            ('usage', {'prompt_tokens': 20, 'completion_tokens': 3}),
            ('message', {'role': 'assistant', 'content': 'Done.'}),
        ]
        with tempfile.TemporaryDirectory() as d:
            journal = pathlib.Path(d, 's.jsonl')
            journal.write_text('\n'.join(json.dumps({'type': t, 'data': x}) for t, x in rows) + '\n{"type":"mess')
            events = grade.transcript([journal])
        said = [(e['message']['role'], e['message']['content'][0]) for e in events]
        self.assertEqual(said, [
            ('user', {'type': 'text', 'text': 'do it'}),
            ('assistant', {'type': 'toolCall', 'name': 'write_file', 'arguments': {'path': 'a.md'}}),
            ('toolResult', {'type': 'text', 'text': 'wrote'}),
            ('assistant', {'type': 'text', 'text': 'Done.'})])
        self.assertEqual(events[-1]['message']['usage'], {'prompt_tokens': 30, 'completion_tokens': 5})


if __name__ == '__main__':
    unittest.main()
