#!/usr/bin/env python3
"""Many concurrent `goh run` processes against a strict local Claude endpoint.

The endpoint behaves like current Claude models: it thinks on every reply, and
answers 400 to a fixed thinking budget, to sampling parameters, and to a
thinking block whose earlier conversation changed. It also injects overloads
(529), rate limits (429) and dropped streams. Every run must still finish its
edits, exit 0 and leave a complete journal. No credentials, no inference.

Usage: test_stress.py [--runs 24] [--edits 10] [--binary bin/goh]
"""
import argparse, collections, concurrent.futures, hashlib, http.server, json, os, pathlib, statistics, subprocess, tempfile, threading, time

root = pathlib.Path(__file__).resolve().parents[2]
ap = argparse.ArgumentParser()
ap.add_argument('--runs', type=int, default=24)
ap.add_argument('--edits', type=int, default=10)
ap.add_argument('--binary', default=os.environ.get('GOH_TEST_BINARY', str(root / 'bin/goh')))
args = ap.parse_args()
stats, lock, faulted = collections.Counter(), threading.Lock(), set()


def bare(value):
    """The conversation as the prefix check sees it: no cache marks, no thinking."""
    if isinstance(value, dict):
        return {k: bare(v) for k, v in value.items() if k != 'cache_control'}
    if isinstance(value, list):
        return [bare(v) for v in value if not (isinstance(v, dict) and v.get('type') == 'thinking')]
    return value


def signature(body, upto):
    prefix = [body.get('system'), body.get('tools'), body['messages'][:upto]]
    return hashlib.sha256(json.dumps(bare(prefix), sort_keys=True).encode()).hexdigest()


class Claude(http.server.BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def fail(self, code, kind, message, **headers):
        with lock:
            stats[f'{code} {kind}'] += 1
        body = json.dumps({'type': 'error', 'error': {'type': kind, 'message': message}}).encode()
        self.send_response(code)
        for k, v in {'Content-Type': 'application/json', 'Content-Length': str(len(body)), **headers}.items():
            self.send_header(k.replace('_', '-'), v)
        self.end_headers()
        self.wfile.write(body)

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers['Content-Length'])))
        with lock:
            stats['requests'] += 1
        if (body.get('thinking') or {}).get('type') == 'enabled' or {'temperature', 'top_p', 'top_k'} & set(body):
            return self.fail(400, 'invalid_request_error', 'unsupported parameter')
        for i, m in enumerate(body['messages']):
            for block in m['content'] if m['role'] == 'assistant' else []:
                if block['type'] == 'thinking' and block['signature'] != signature(body, i):
                    return self.fail(400, 'invalid_request_error', f'messages.{i}.content.0: Invalid `signature` in `thinking` block. The block is bound to a different conversation.')
        text = json.dumps(body['messages'][:3])
        run = int(text.split('stress-run-')[1][:4])
        step = sum(b['type'] == 'tool_result' for m in body['messages'] for b in m['content'])
        # Each fault hits a given step of a given run once.
        fault = {1: 'overload', 3: 'limit', 5: 'drop'}.get((run + step) % 11)
        with lock:
            fire = fault and (run, step) not in faulted
            faulted.add((run, step))
        if fire and fault == 'overload':
            return self.fail(529, 'overloaded_error', 'Overloaded')
        if fire and fault == 'limit':
            return self.fail(429, 'rate_limit_error', 'slow down', Retry_After='1')
        todos = [{'content': f'edit {n}', 'status': 'completed' if n < step else 'pending', 'priority': 'high'} for n in range(3)]
        if step in (0, args.edits // 2):
            call = ('todowrite', {'todos': todos})
        elif step <= args.edits:
            call = ('create_file', {'path': f'out/{step}.txt', 'content': f'run {run} step {step}\n' * 200})
        else:
            call = None
        self.send_response(200)
        self.send_header('Content-Type', 'text/event-stream')
        self.end_headers()

        def send(kind, **data):
            self.wfile.write(f'event: {kind}\ndata: {json.dumps({"type": kind, **data})}\n\n'.encode())
            self.wfile.flush()

        send('message_start', message={'type': 'message', 'role': 'assistant', 'content': [], 'usage': {'input_tokens': 10, 'output_tokens': 1}})
        send('content_block_start', index=0, content_block={'type': 'thinking', 'thinking': '', 'signature': ''})
        send('content_block_delta', index=0, delta={'type': 'signature_delta', 'signature': signature(body, len(body['messages']))})
        send('content_block_stop', index=0)
        if fire and fault == 'drop':
            with lock:
                stats['dropped streams'] += 1
            return
        if call:
            send('content_block_start', index=1, content_block={'type': 'tool_use', 'id': f'toolu_{run}_{step}', 'name': call[0], 'input': {}})
            raw = json.dumps(call[1])
            for at in range(0, len(raw), 512):
                send('content_block_delta', index=1, delta={'type': 'input_json_delta', 'partial_json': raw[at:at + 512]})
        else:
            send('content_block_start', index=1, content_block={'type': 'text', 'text': ''})
            send('content_block_delta', index=1, delta={'type': 'text_delta', 'text': 'All edits are done.'})
        send('content_block_stop', index=1)
        send('message_delta', delta={'stop_reason': 'tool_use' if call else 'end_turn'}, usage={'output_tokens': 20})
        send('message_stop')


class Server(http.server.ThreadingHTTPServer):
    request_queue_size = 256
    daemon_threads = True

    def handle_error(self, *_):
        pass  # a client that gives up on a dropped stream


def run(n, base, port):
    project = base / f'p{n}'
    (project / 'out').mkdir(parents=True)
    env = {k: v for k, v in os.environ.items() if not k.startswith(('HARNESS_', 'GOH_', 'ANTHROPIC_', 'OPENAI_', 'CLAUDE'))}
    env.update(HOME=str(base), XDG_CONFIG_HOME=str(base / '.config'), HARNESS_PROTOCOL='anthropic_messages',
               HARNESS_BASE_URL=f'http://127.0.0.1:{port}/v1', HARNESS_MODEL='claude-haiku-5-5', HARNESS_CONTEXT_WINDOW='1000000')
    log = open(base / f'{n}.log', 'w+b')
    start = time.monotonic()
    p = subprocess.Popen([args.binary, 'run', '--project', str(project), '--session-dir', str(base / 'sessions'), '--format', 'json', '--retry-interrupted', '2',
                          '--completion-check=false', '--allow', 'create_file,todowrite', '--prompt', f'stress-run-{n:04d}: make the edits'], env=env, stdout=log, stderr=subprocess.STDOUT)
    _, status, usage = os.wait4(p.pid, 0)
    p.returncode = os.waitstatus_to_exitcode(status)
    log.seek(0)
    output = log.read().decode(errors='replace')
    log.close()
    expected = {f'{s}.txt' for s in range(1, args.edits + 1) if s != args.edits // 2}
    written = {f.name for f in (project / 'out').glob('*')}
    rss = usage.ru_maxrss / (1 << 20 if os.uname().sysname == 'Darwin' else 1 << 10)
    return {'n': n, 'ok': p.returncode == 0 and written == expected, 'exit': p.returncode, 'missing': len(expected - written),
            'seconds': time.monotonic() - start, 'cpu': usage.ru_utime + usage.ru_stime, 'rss': rss, 'tail': output[-600:]}


with tempfile.TemporaryDirectory(prefix='goh-stress-') as temporary, Server(('127.0.0.1', 0), Claude) as server:
    threading.Thread(target=server.serve_forever, daemon=True).start()
    base = pathlib.Path(temporary).resolve()
    start = time.monotonic()
    with concurrent.futures.ThreadPoolExecutor(args.runs) as pool:
        results = list(pool.map(lambda n: run(n, base, server.server_port), range(args.runs)))
    wall = time.monotonic() - start
    journals = list((base / 'sessions').glob('*.jsonl'))
    torn = sum(1 for j in journals for line in j.read_text().splitlines() if not line.startswith('{') or not json.loads(line))
bad = [r for r in results if not r['ok']]
seconds = sorted(r['seconds'] for r in results)
print(f"{args.runs - len(bad)}/{args.runs} runs finished every edit in {wall:.1f} s; server: {dict(stats)}")
print(f"per run: median {statistics.median(seconds):.1f} s, slowest {seconds[-1]:.1f} s, CPU {statistics.mean(r['cpu'] for r in results):.2f} s, peak memory {max(r['rss'] for r in results):.0f} MB")
for r in bad[:3]:
    print(f"run {r['n']}: exit {r['exit']}, {r['missing']} files missing\n{r['tail']}\n")
assert not bad, f'{len(bad)} runs failed'
assert len(journals) == args.runs and torn == 0, (len(journals), torn)
assert stats['400 invalid_request_error'] == 0, 'goh sent a request current Claude models refuse'
print('PASS stress')
