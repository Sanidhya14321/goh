#!/usr/bin/env python3
"""Read a benchmark run's session journals and say what went wrong.

usage: bench/tools/diagnose.py DIR [DIR ...] [--arm NAME] [--runs N] [--json]

DIR is a goh-bench --out folder, a Harbor job folder, a Harness-Bench run root,
or any folder holding goh session journals (*.jsonl). It prints:

  - which checks of the benchmark cost the most points (Harness-Bench only)
  - why unsolved runs failed, one main reason each, from what the journal shows
  - wasted calls: tool errors by message, repeated calls with nothing changed in
    between, each with how many runs they hit and how many solved runs had them
  - context use: peak prompt size, cached share, what filled the context
  - the worst runs, with their last steps (--runs, default 5)

It reads one line at a time, so hours of logs are fine. The reasons are
heuristics from the journal: they say where to look, not what to believe.
Compare before and after a change with compare.py on tasks you did not tune on.
Standard library only.
"""
import argparse, collections, difflib, json, os, pathlib, re, sys

EDITS = {'create_file', 'write_file', 'edit_file', 'apply_patch'}
MEMORY = []  # peak megabytes per goh-bench run, where recorded
TEST = re.compile(r'\b(go test|pytest|py\.test|unittest|jest|vitest|cargo (nextest|test)|npm (run )?test|make (test|check)|ctest|mvn (test|verify))\b')


def normal(message):
    """An error message without the parts that differ between runs."""
    m = message.strip().split('\n')[0][:300]
    m = re.sub(r'/[\w./@+-]+', 'PATH', m)
    m = re.sub(r'\b[0-9a-f]{12,}\b', 'HASH', m)
    return re.sub(r'(?<!\w)\d+', 'N', m)[:110]


def read_journal(path):
    s = dict(path=str(path), requests=0, prompt=0, cached=0, output=0, model_ms=0, tool_ms=0, peak=0, calls=0, edits=0,
             tests=0, tests_passed=0, tests_after_edit=False, errors=collections.Counter(), repeats=0,
             context=collections.Counter(), compactions=0, retyped=0, rewrites=0, same_error=0, script_errors=0, tools=collections.Counter(), status='unfinished', outcome='', error='', steps=[])
    names, seen, fresh = {}, collections.Counter(), {}
    files, last_error, reply_tokens = {}, None, 0
    with open(path, errors='replace') as f:
        for line in f:
            try:
                r = json.loads(line)
                kind, d = r['type'], r['data']
            except (ValueError, KeyError, TypeError):
                continue  # a torn last line of a killed run
            if not isinstance(d, dict):
                continue
            if kind == 'usage':
                s['requests'] += 1
                s['prompt'] += d.get('prompt_tokens') or 0
                s['cached'] += d.get('cache_read_tokens') or 0
                s['output'] += d.get('completion_tokens') or 0
                s['model_ms'] += d.get('latency_ms') or 0
                s['peak'] = max(s['peak'], d.get('prompt_tokens') or 0)
                reply_tokens = d.get('completion_tokens') or 0
            elif kind == 'message' and d.get('role') == 'assistant':
                for c in d.get('tool_calls') or []:
                    name, args = c['function']['name'], c['function']['arguments']
                    names[c['id']] = (name, args)
                    s['calls'] += 1
                    s['tools'][name] += 1
                    seen[name, args] += 1
                    s['repeats'] += name not in EDITS and seen[name, args] > 1 and fresh.get((name, args), False)
                    fresh[name, args] = True
                    if name == 'write_file':
                        path, text = written(args)
                        if path in files and mostly_same(files[path], text):
                            s['rewrites'] += 1
                            s['retyped'] += reply_tokens // len(d['tool_calls'])
                        files[path] = text
            elif kind == 'message' and d.get('role') == 'tool':
                name = names.get(d.get('tool_call_id'), ('?', ''))[0]
                s['context'][name] += len(d.get('content') or '')
            elif kind == 'tool_result':
                name, args = names.get(d.get('id'), ('?', ''))
                s['tool_ms'] += d.get('duration_ms') or 0
                result = d.get('result') or {}
                content = str(result.get('content', ''))
                code = None
                if name == 'shell':
                    try:
                        code = json.loads(content).get('exit_code')
                    except (ValueError, AttributeError):
                        pass
                failed = bool(result.get('error'))
                if code:
                    lines = str(json.loads(content).get('output', '')).strip().splitlines()
                    error = lines[-1].strip() if lines else ''
                    s['script_errors'] += 1
                    s['same_error'] += ':' in error and error == last_error
                    last_error = error
                if failed:
                    s['errors'][f'{name}: ' + ('command exited non-zero' if code else normal(content))] += 1
                elif name in EDITS:
                    s['edits'] += 1
                    s['tests_after_edit'] = False
                    fresh.clear()  # reading a file again after an edit is not waste
                elif name == 'shell' and not TEST.search(args):
                    fresh.clear()
                if name == 'shell' and TEST.search(args):
                    s['tests'] += 1
                    s['tests_passed'] += not failed
                    s['tests_after_edit'] = True
                s['steps'].append(f"{name} {args[:110]} -> {'ERROR ' + content[:120] if failed else 'ok'}".replace('\n', ' '))
            elif kind == 'context_compacted':
                s['compactions'] += 1
            elif kind == 'run_finished':
                s.update(status=d.get('status', ''), outcome=d.get('outcome') or '', error=d.get('error') or '')
    return s


def written(args):
    try:
        a = json.loads(args)
        return str(a.get('path')), str(a.get('content', ''))
    except (ValueError, AttributeError):
        return '', ''


def mostly_same(old, new):
    """Whether at least 80% of a file of 20 lines or more was typed again."""
    a, b = old.splitlines(), new.splitlines()
    blocks = difflib.SequenceMatcher(None, a, b, False).get_matching_blocks()
    return len(b) >= 20 and sum(m.size for m in blocks) >= 0.8 * len(b)


def reason(s):
    """The main reason an unsolved run failed, most specific first."""
    error = s['error'].lower()
    if s['requests'] == 0:
        return 'no model reply (not the harness or the model\'s work)'
    if s['status'] == 'needs_permission':
        return 'stopped for a permission nobody could give'
    if 'repeated invalid tool call' in error:
        return 'kept sending invalid tool calls'
    if 'turn limit' in error or s['status'] == 'budget_exhausted':
        return 'ran out of turns, time or tokens'
    if s['status'] == 'unfinished':
        return 'killed before it finished (outer time limit or crash)'
    if s['status'] not in ('completed', ''):
        return f"ended {s['status']}: {normal(s['error'])}"
    if not s['edits'] and not any('shell' in x for x in s['steps']):
        return 'finished without changing anything'
    if not s['tests']:
        return 'finished without running a test'
    if not s['tests_passed']:
        return 'finished with its tests failing'
    if not s['tests_after_edit']:
        return 'edited after its last test'
    return 'its own tests passed, but the answer was wrong'


def runs(root, arm):
    """(name, solved or None, journal paths) for every attempt under root."""
    root = pathlib.Path(root)
    found = False
    for results in sorted(root.rglob('results.jsonl')):  # goh-bench
        folders = collections.defaultdict(list)
        for p in sorted((results.parent / 'work').glob('*')):
            folders[p.name.rsplit('-', 1)[0]].append(p)
        for line in results.read_text().splitlines():
            r = json.loads(line)
            found = True
            if arm and r['arm'] != arm:
                continue
            key = f"{r['arm']}-{r['task']}-{r.get('attempt', 1)}"
            journals = [j for p in folders.get(key, []) for j in sorted(p.glob('sessions/*.jsonl'))]
            MEMORY.append(r.get('peak_memory_mb', 0))
            yield f"{r['task']}#{r.get('attempt', 1)}", bool(r['resolved']), journals
    if found:
        return
    trials = [p.parent for p in root.rglob('result.json') if (p.parent / 'trace').is_dir()]  # Harness-Bench
    for t in sorted(trials):
        r = json.loads((t / 'result.json').read_text())
        score = r.get('outcome_score')
        name = r['task_id'] + (' (not graded)' if score is None else f' (score {score:.2f})')
        yield name, r.get('task_success'), sorted(t.glob('trace/round-*/sessions/*.jsonl'))
    if trials:
        return
    trials = [p.parent for p in root.rglob('result.json') if (p.parent / 'agent').is_dir()]  # Harbor
    for t in sorted(trials):
        r = json.loads((t / 'result.json').read_text())
        rewards = ((r.get('verifier_result') or {}).get('rewards') or {})
        solved = rewards.get('reward', 0) >= 1 if rewards else None
        yield r.get('task_name', t.name), solved, sorted((t / 'agent').rglob('*.jsonl'))
    if not trials:
        for j in sorted(root.rglob('*.jsonl')):
            yield j.stem, None, [j]


def points_lost(roots):
    """{(task, check): [points lost, runs, a failure detail]} from Harness-Bench results."""
    lost = {}
    for root in roots:
        for p in pathlib.Path(root).glob('tasks/*/result.json'):
            r = json.loads(p.read_text())
            for c in (r.get('oracle') or {}).get('checks') or []:
                if c.get('weight'):
                    e = lost.setdefault((r['task_id'], c['id']), [0, 0, ''])
                    e[1] += 1
                    if not c.get('pass'):
                        e[0] += c['weight']
                        e[2] = str(c.get('detail') or '')[:160]
    return lost


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument('dirs', nargs='+')
    ap.add_argument('--arm')
    ap.add_argument('--runs', type=int, default=5)
    ap.add_argument('--json', action='store_true')
    a = ap.parse_args()
    rows, missing = [], 0
    for d in a.dirs:
        for name, solved, journals in runs(d, a.arm):
            sessions = [read_journal(j) for j in journals]
            sessions = [s for s in sessions if s['requests'] or s['calls'] or s['status'] != 'unfinished']
            if not sessions:
                missing += 1
                continue
            top = max(sessions, key=lambda s: s['requests'])  # child agents write their own journals
            for s in sessions:
                if s is not top:
                    for k in ('requests', 'prompt', 'cached', 'output', 'model_ms', 'tool_ms', 'calls', 'repeats', 'compactions', 'retyped', 'rewrites', 'same_error', 'script_errors'):
                        top[k] += s[k]
                    top['errors'] += s['errors']
                    top['context'] += s['context']
            top.update(name=name, solved=solved, reason='' if solved else reason(top))
            rows.append(top)
    if not rows:
        sys.exit('no goh session journals found')
    if a.json:
        for r in rows:
            print(json.dumps(r))
        return
    n, solved = len(rows), sum(r['solved'] is True for r in rows)
    unsolved = [r for r in rows if r['solved'] is not True]
    total = lambda k: sum(r[k] for r in rows)
    print(f"# {n} runs: {solved} solved, {n - solved} not" + (f" ({missing} more had no journal)" if missing else ''))
    lost = sorted(((v[0] / v[1], k, v) for k, v in points_lost(a.dirs).items() if v[0]), reverse=True)
    if lost:
        print('\n## Points lost per run, by check\n\n| Points | Task | Check | Last failure |\n|---|---|---|---|')
        for points, (task, check), v in lost[:20]:
            print(f"| {100 * points:.0f} | {task} | {check} | {v[2].replace('|', '/')} |")
    print('\n## Why unsolved runs failed\n')
    why = collections.defaultdict(list)
    for r in unsolved:
        why[r['reason']].append(r['name'])
    for k, v in sorted(why.items(), key=lambda x: -len(x[1])):
        print(f"- {len(v)}  {k}: {', '.join(v[:6])}{' ...' if len(v) > 6 else ''}")
    print('\n## Wasted calls\n')
    print(f"{total('calls')} tool calls, {sum(sum(r['errors'].values()) for r in rows)} failed, {total('repeats')} repeated with nothing changed in between\n")
    errors, hit, fine = collections.Counter(), collections.Counter(), collections.Counter()
    for r in rows:
        errors.update(r['errors'])
        for k in r['errors']:
            hit[k] += 1
            fine[k] += r['solved'] is True
    print('| Times | Runs | Of those solved | Tool error |\n|---|---|---|---|')
    for k, c in errors.most_common(12):
        print(f"| {c} | {hit[k]} | {fine[k]} | {k.replace('|', '/')} |")
    print(f"\n- {total('rewrites')} files typed again with at least 80% unchanged: {total('retyped'):,} output tokens "
          f"({100 * total('retyped') // max(total('output'), 1)}% of all output)")
    print(f"- {total('script_errors')} commands failed; {total('same_error')} with the same error as the failure before")
    mcp = sum(n for r in rows for k, n in r['tools'].items() if k.startswith('mcp'))
    print(f'- {mcp} MCP calls')
    print('\n## Context and time\n')
    peaks = sorted(r['peak'] for r in rows)
    print(f"- peak prompt: median {peaks[n // 2]:,}, largest {peaks[-1]:,} tokens; {total('compactions')} compactions")
    print(f"- input {total('prompt'):,} tokens ({100 * total('cached') // max(total('prompt'), 1)}% cached), output {total('output'):,}")
    print(f"- time: model {total('model_ms') / 60000:.1f} min, tools {total('tool_ms') / 60000:.1f} min")
    if any(MEMORY):
        print(f'- peak memory of goh and its commands: {max(MEMORY)} MB in the largest run')
    filled = collections.Counter()
    for r in rows:
        filled.update(r['context'])
    size = max(sum(filled.values()), 1)
    print('- tool output in context: ' + ', '.join(f'{k} {100 * v // size}%' for k, v in filled.most_common(5)))
    for label, group in (('solved', [r for r in rows if r['solved'] is True]), ('unsolved', unsolved)):
        if group:
            avg = lambda k: sum(r[k] for r in group) / len(group)
            print(f"- per {label} run: {avg('requests'):.1f} requests, {avg('calls'):.1f} calls, {avg('prompt'):,.0f} input tokens")
    print('\n## Runs to read first\n')
    for r in sorted(unsolved, key=lambda r: -r['prompt'])[:a.runs]:
        print(f"### {r['name']}: {r['reason']}\n{r['requests']} requests, {r['calls']} calls, {r['prompt']:,} input tokens; {r['path']}")
        for s in r['steps'][-5:]:
            print('  ' + s[:260])
        print()


if __name__ == '__main__':
    main()
