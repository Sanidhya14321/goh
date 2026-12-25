#!/usr/bin/env python3
"""Grades one PawBench task inside a container without network.

PawBench's grader executes task code, and some checks execute files the model
wrote, so it never runs on the host. Mounts: /pawbench (checkout), /workspace
(what goh left) and /trace read-only, /out for grade.json.
"""
import asyncio, json, pathlib, shutil, subprocess, sys, traceback


def transcript(journals):
    """goh's session journals as the OpenClaw events PawBench's graders read."""
    events, prompt, completion = [], 0, 0
    for journal in journals:
        for line in journal.read_text(errors='replace').splitlines():
            try:
                e = json.loads(line)
            except ValueError:
                continue  # cut off when the time limit ended the run
            d = e.get('data') or {}
            if e.get('type') == 'usage':
                prompt, completion = prompt + (d.get('prompt_tokens') or 0), completion + (d.get('completion_tokens') or 0)
            if e.get('type') != 'message' or d.get('role') not in ('user', 'assistant', 'tool'):
                continue
            text, blocks = d.get('content') or '', []
            if d['role'] == 'tool':
                try:
                    text = json.loads(text)['content']  # goh's result envelope
                except (ValueError, KeyError, TypeError):
                    pass
            if text:
                blocks.append({'type': 'text', 'text': str(text)})
            for call in d.get('tool_calls') or []:
                try:
                    args = json.loads(call['function']['arguments'])
                except ValueError:
                    args = {}
                blocks.append({'type': 'toolCall', 'name': call['function']['name'], 'arguments': args})
            if blocks:
                role = 'toolResult' if d['role'] == 'tool' else d['role']
                events.append({'type': 'message', 'message': {'role': role, 'content': blocks}})
    replies = [e['message'] for e in events if e['message']['role'] == 'assistant']
    if replies:
        replies[-1]['usage'] = {'prompt_tokens': prompt, 'completion_tokens': completion}
    return events


class Shell:  # as much of a PawBench environment as its workspace sync uses
    async def execute_command(self, command, timeout=None):
        subprocess.run(['bash', '-c', command], timeout=timeout)


def collect(source, target):
    """What PawBench does between agent and grader: every file is also in
    output/, and output/ is also at the workspace root."""
    from pawbench.agents.base import ContainerAgent
    shutil.copytree(source, target, symlinks=True)
    asyncio.run(ContainerAgent._sync_workspace_to_output(Shell(), str(target)))
    subprocess.run(['cp', '-r', f'{target}/output/.', str(target)])


def main():
    sys.path.insert(0, '/pawbench')
    from pawbench import TaskLoader, grade_task
    task = TaskLoader(pathlib.Path(sys.argv[1]).parent).load_task(pathlib.Path(sys.argv[1]))
    # The LLM judge needs a paid model; only the task's own checks are scored.
    task.grading_type = 'automated'
    workspace = pathlib.Path('/tmp/graded')
    collect('/workspace', workspace)
    events = transcript(sorted(pathlib.Path('/trace/sessions').glob('*.jsonl')))
    try:
        grade = grade_task(task=task, execution_result={'transcript': events, 'workspace': str(workspace)}).to_dict()
    except Exception as e:  # some checks crash on missing files; PawBench scores that 0
        traceback.print_exc()
        grade = {'score': 0.0, 'max_score': 1.0, 'breakdown': {}, 'notes': f'Grading failed: {e}'}
    pathlib.Path('/out/grade.json').write_text(json.dumps(grade))


if __name__ == '__main__':
    main()
