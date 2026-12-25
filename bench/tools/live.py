#!/usr/bin/env python3
"""Live progress page for benchmark runs, on this machine only.

  python3 bench/tools/live.py [PORT]     then open http://127.0.0.1:4330

Reads bench/results/<benchmark>/plan.tsv (stage, group, run, comma-separated
tasks) and each run's tasks/<task>/result.json. It only reads files.
"""
import http.server, json, pathlib, sys, time

RESULTS = pathlib.Path(__file__).resolve().parents[1] / 'results'
BENCHMARKS = [('harness-bench', 'Harness-Bench'), ('pawbench', 'PawBench')]
PRICES = 0.10, 0.01, 0.50  # Claude Haiku 5.5, USD per million: input, cached, output
done = {}  # result.json path -> (mtime, summary); finished results are read once


def finished(path):
    stamp = path.stat().st_mtime
    if done.get(path, (0,))[0] != stamp:
        r = json.loads(path.read_text())
        u = (r.get('provider_trace') or {}).get('token_usage') or {}
        fresh, cached, out = u.get('input_tokens', 0) - u.get('cached_input_tokens', 0), u.get('cached_input_tokens', 0), u.get('output_tokens', 0)
        done[path] = stamp, {
            'score': r.get('outcome_score'), 'passed': bool(r.get('task_success')), 'status': r.get('status'),
            'seconds': r.get('elapsed_sec') or 0, 'at': stamp, 'tokens_in': fresh + cached, 'tokens_out': out,
            'cost': (fresh * PRICES[0] + cached * PRICES[1] + out * PRICES[2]) / 1e6}
    return done[path][1]


def activity(folder):
    """What the running task is doing: tool names and counts, never its text."""
    calls, last, stamp, began = 0, 'starting', 0, folder.stat().st_mtime
    for f in sorted(folder.glob('trace/round-*/sessions/*.jsonl')):
        stamp = max(stamp, f.stat().st_mtime)
        for line in f.read_text(errors='replace').splitlines():
            try:
                e = json.loads(line)
            except ValueError:
                continue  # the line being written now
            if e.get('type') == 'session_start':
                began = e.get('time', 0) / 1000 or began
            elif e.get('type') == 'tool_start':
                calls, last = calls + 1, e['data'].get('name')
    return {'calls': calls, 'last': last, 'began': began, 'quiet': time.time() - stamp if stamp else None}


def snapshot():
    out = []
    for folder, title in BENCHMARKS:
        plan, groups, running, recent = RESULTS / folder / 'plan.tsv', {}, None, []
        for line in plan.read_text().splitlines() if plan.exists() else []:
            stage, group, run, tasks = line.split('\t')
            g = groups.setdefault((stage, group), {'stage': stage, 'group': group, 'total': 0, 'results': []})
            for task in tasks.split(','):
                g['total'] += 1
                d = RESULTS / folder / run / 'tasks' / task
                if (d / 'result.json').exists():
                    r = {**finished(d / 'result.json'), 'task': task, 'group': group}
                    g['results'].append(r)
                    recent.append(r)
                elif d.exists() and (running is None or d.stat().st_mtime > running['seen']):
                    running = {'task': task, 'group': group, 'stage': stage, 'seen': d.stat().st_mtime, **activity(d)}
        rows = []
        for g in groups.values():
            rs = g.pop('results')
            scored = [r['score'] for r in rs if r['score'] is not None]
            mean = lambda k: sum(r[k] for r in rs) / len(rs) if rs else None
            rows.append({**g, 'done': len(rs), 'score': sum(scored) / len(scored) if scored else None,
                         'passed': sum(r['passed'] for r in rs), 'seconds': mean('seconds'), 'cost': mean('cost'),
                         'tokens_in': mean('tokens_in'), 'tokens_out': mean('tokens_out')})
        recent.sort(key=lambda r: -r['at'])
        if running and min(running['quiet'] or 1e9, time.time() - running['seen']) > 900:  # left by a stopped run
            running = None
        pace = [r['seconds'] for r in recent[:40]]
        left = sum(r['total'] - r['done'] for r in rows)
        out.append({'title': title, 'rows': rows, 'running': running, 'recent': recent[:12],
                    'left_seconds': left * sum(pace) / len(pace) if pace else None})
    return {'now': time.time(), 'benchmarks': out}


PAGE = """<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>goh benchmark progress</title><style>
:root{color-scheme:light dark;--bg:light-dark(#faf8f5,#181715);--ink:light-dark(#26221d,#f1ece4);--soft:light-dark(#6b6257,#aaa196);--line:light-dark(#e0d9cf,#37332e);--bar:light-dark(#b85c2b,#e7ab84);--good:light-dark(#2d7a46,#7cc894)}
*{box-sizing:border-box}body{margin:0 auto;max-width:1080px;padding:28px 20px 60px;background:var(--bg);color:var(--ink);font:15px/1.5 system-ui,sans-serif}
h1{font-size:24px;margin:0}h2{font-size:20px;margin:40px 0 8px}h3{font-size:14px;margin:26px 0 6px;color:var(--soft)}p{margin:4px 0}.soft{color:var(--soft)}
.now{border:1px solid var(--line);border-radius:8px;padding:12px 16px;margin:12px 0}.now strong{font-size:17px;overflow-wrap:anywhere}
progress{appearance:none;width:100%;height:10px;border:0;border-radius:5px;overflow:hidden;background:var(--line)}progress::-webkit-progress-bar{background:var(--line)}progress::-webkit-progress-value{background:var(--bar)}progress::-moz-progress-bar{background:var(--bar)}
.scroll{overflow-x:auto}table{border-collapse:collapse;width:100%;font-variant-numeric:tabular-nums}th,td{padding:7px 14px 7px 0;border-bottom:1px solid var(--line);text-align:right;white-space:nowrap}th{font-weight:600;color:var(--soft);font-size:13px}th:first-child,td:first-child{text-align:left}td progress{width:110px;vertical-align:middle;margin-right:8px}.good{color:var(--good);font-weight:600}
</style><h1>goh benchmark progress</h1><p class="soft" id="stamp" role="status">Loading</p><main id="main"></main><script>
const el=(t,c,...k)=>{const e=document.createElement(t);if(c)e.className=c;e.append(...k);return e}
const pct=v=>v==null?'\\u2013':(100*v).toFixed(1)+'%',num=v=>v==null?'\\u2013':Math.round(v).toLocaleString(),span=s=>s==null?'\\u2013':s<90?Math.round(s)+' s':s<5400?Math.round(s/60)+' min':(s/3600).toFixed(1)+' h'
const bar=(v,m,l)=>{const p=el('progress');p.max=m;p.value=v;p.setAttribute('aria-label',l);return p}
const table=(heads,rows)=>{const t=el('table');t.append(el('thead','',el('tr','',...heads.map(h=>el('th','',h)))),el('tbody','',...rows.map(r=>el('tr','',...r.map(c=>c instanceof Node&&c.tagName=='TD'?c:el('td','',c))))));return el('div','scroll',t)}
function draw(d){const main=[];for(const b of d.benchmarks){main.push(el('h2','',b.title));
if(!b.rows.length){main.push(el('p','soft','Not started. It appears here once its first tasks are planned.'));continue}
const done=b.rows.reduce((n,r)=>n+r.done,0),total=b.rows.reduce((n,r)=>n+r.total,0)
main.push(el('p','',done+' of '+total+' task runs finished, about '+span(b.left_seconds)+' of running time left at the current pace'),bar(done,total,b.title+' progress'))
const r=b.running;main.push(el('div','now',...(r?[el('p','soft','Running now: '+r.stage+', '+r.group),el('strong','',r.task),el('p','',span(d.now-r.began)+' so far, '+r.calls+' tool calls, last: '+r.last)]:[el('p','soft','No task is running right now.')])))
for(const s of [...new Set(b.rows.map(r=>r.stage))])main.push(el('h3','',s),table(['Tasks','Finished','Average score','Passed','Time per task','Tokens in / out','Cost per 100'],b.rows.filter(r=>r.stage==s).map(r=>[r.group,el('td','',bar(r.done,r.total,r.group+' progress'),r.done+' / '+r.total),pct(r.score),r.done?String(r.passed):'\\u2013',span(r.seconds),r.done?num(r.tokens_in)+' / '+num(r.tokens_out):'\\u2013',r.cost==null?'\\u2013':'$'+(100*r.cost).toFixed(2)])))
if(b.recent.length)main.push(el('h3','','Latest finished'),table(['Task','Group','Score','Ended','Time','Finished at'],b.recent.map(r=>[r.task,r.group,el('td',r.passed?'good':'',pct(r.score)+(r.passed?' passed':'')),r.status,span(r.seconds),new Date(r.at*1000).toLocaleTimeString()])))}
document.getElementById('main').replaceChildren(...main);document.getElementById('stamp').textContent='Updated '+new Date(d.now*1000).toLocaleTimeString()+', refreshes every 5 seconds. Costs are what the tokens would cost on Claude Haiku 5.5; these runs are local and free.'}
async function tick(){try{const r=await fetch('/data');if(!r.ok)throw 0;draw(await r.json())}catch{document.getElementById('stamp').textContent='The progress server is not answering. The figures below may be old.'}setTimeout(tick,5000)}tick()
</script></html>"""


class Page(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path not in ('/', '/data'):
            return self.send_error(404)
        body = (PAGE if self.path == '/' else json.dumps(snapshot())).encode()
        self.send_response(200)
        self.send_header('Content-Type', 'text/html; charset=utf-8' if self.path == '/' else 'application/json')
        self.send_header('Content-Length', str(len(body)))
        self.send_header('Cache-Control', 'no-store')
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


if __name__ == '__main__':
    port = int(sys.argv[1]) if len(sys.argv) > 1 else 4330
    print(f'http://127.0.0.1:{port}', flush=True)
    http.server.ThreadingHTTPServer(('127.0.0.1', port), Page).serve_forever()
