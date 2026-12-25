#!/usr/bin/env python3
"""Compare goh versions on Harness-Bench: score, tokens, cost, time, reliability.

usage: scorecard.py NAME=RUN_ROOT[,RUN_ROOT...] [NAME=...] [--prices IN,CACHED,OUT]

Each NAME is one goh version and its run roots (attempts). Only tasks graded in
every column count, so columns compare like with like. Cost prices the same
tokens at --prices (USD per million; default Claude Haiku 5.5's, up to 100K
tokens a prompt), so a free local model still shows what a change would cost.
The first column is the baseline for the paired difference, whose 95% interval
resamples tasks: if it spans zero, the change is not shown to matter.
"""
import argparse, collections, json, pathlib, sys

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parents[1] / 'tools'))
import compare, diagnose


def attempt(folder):
    r = json.loads((folder / 'result.json').read_text())
    if r.get('outcome_score') is None:
        return r['task_id'], None
    use = r['provider_trace']['token_usage']
    journals = [diagnose.read_journal(j) for j in folder.glob('trace/round-*/sessions/*.jsonl')]
    verified = any(j['outcome'] == 'verified' for j in journals)
    return r['task_id'], {
        'score': r['outcome_score'], 'passed': bool(r['task_success']), 'input': use['input_tokens'],
        'cached': use['cached_input_tokens'], 'output': use['output_tokens'], 'seconds': r['elapsed_sec'],
        'requests': r['provider_request_count'], 'calls': sum(j['calls'] for j in journals),
        'failed': sum(sum(j['errors'].values()) for j in journals),
        'false_verified': verified and not r['task_success'],
        'ended': all(j['status'] == 'completed' for j in journals) and bool(journals)}


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument('columns', nargs='+')
    ap.add_argument('--prices', default='0.10,0.01,0.50')
    a = ap.parse_args()
    price_in, price_cached, price_out = map(float, a.prices.split(','))
    names, data, ungraded = [], {}, {}
    for column in a.columns:
        name, roots = column.split('=', 1)
        names.append(name)
        tasks, bad = collections.defaultdict(list), 0
        for root in roots.split(','):
            for result in sorted(pathlib.Path(root).glob('tasks/*/result.json')):
                task, row = attempt(result.parent)
                bad += row is None
                if row:
                    tasks[task].append(row)
        data[name], ungraded[name] = tasks, bad
    shared = sorted(set.intersection(*(set(data[n]) for n in names)))
    if not shared:
        sys.exit('no task was graded in every column')

    def mean(n, f):  # tasks weigh the same however many attempts they had
        return sum(sum(map(f, data[n][t])) / len(data[n][t]) for t in shared) / len(shared)

    cost = lambda r: ((r['input'] - r['cached']) * price_in + r['cached'] * price_cached + r['output'] * price_out) / 1e6
    lines = [
        ('Score', lambda n: f"{100 * mean(n, lambda r: r['score']):.1f}%"),
        ('Tasks passed', lambda n: f"{100 * mean(n, lambda r: r['passed']):.0f}%"),
        ('Said "verified" but failed', lambda n: f"{100 * mean(n, lambda r: r['false_verified']):.0f}%"),
        ('Finished by itself', lambda n: f"{100 * mean(n, lambda r: r['ended']):.0f}%"),
        ('Input tokens per task', lambda n: f"{mean(n, lambda r: r['input']):,.0f}"),
        ('Of those cached', lambda n: f"{100 * mean(n, lambda r: r['cached']) / max(mean(n, lambda r: r['input']), 1):.0f}%"),
        ('Output tokens per task', lambda n: f"{mean(n, lambda r: r['output']):,.0f}"),
        ('Cost per 100 tasks', lambda n: f"${100 * mean(n, cost):.2f}"),
        ('Cost per point of score', lambda n: f"${100 * mean(n, cost) / max(100 * mean(n, lambda r: r['score']), 0.01):.4f}"),
        ('Seconds per task', lambda n: f"{mean(n, lambda r: r['seconds']):.0f}"),
        ('Model requests per task', lambda n: f"{mean(n, lambda r: r['requests']):.1f}"),
        ('Tool calls, failed', lambda n: f"{mean(n, lambda r: r['calls']):.1f}, {mean(n, lambda r: r['failed']):.1f}"),
        ('Attempts (not graded)', lambda n: f"{sum(len(data[n][t]) for t in shared)} ({ungraded[n]})"),
    ]
    print(f"{len(shared)} tasks\n\n| | " + ' | '.join(names) + ' |\n|---|' + '---|' * len(names))
    for label, value in lines:
        print(f'| {label} | ' + ' | '.join(value(n) for n in names) + ' |')
    print('\n| Task score | ' + ' | '.join(names) + ' |\n|---|' + '---|' * len(names))
    average = lambda n, t: sum(r['score'] for r in data[n][t]) / len(data[n][t])
    for t in shared:
        print(f'| {t} | ' + ' | '.join(f'{average(n, t):.2f}' for n in names) + ' |')
    for n in names[1:]:
        diff = [average(n, t) - average(names[0], t) for t in shared]
        lo, hi = compare.bootstrap_ci(diff)
        print(f"\n{n} against {names[0]}: {100 * sum(diff) / len(diff):+.1f} points [{100 * lo:+.1f}, {100 * hi:+.1f}], "
              f"{sum(d > 0 for d in diff)} tasks better, {sum(d < 0 for d in diff)} worse")


if __name__ == '__main__':
    main()
