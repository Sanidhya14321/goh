#!/usr/bin/env python3
"""Run PawBench (github.com/agentscope-ai/PawBench) with goh and score its
automatic checks.

  uv run --project research/harness-bench python bench/pawbench/run.py NAME \\
    --base-url http://127.0.0.1:11434/v1 --model qwen3.5:4b --thinking medium \\
    --context-window 32768 --max-tokens 8192 --tasks T002,T016

PawBench is used unmodified from a checkout (PAWBENCH_DIR, default
research/pawbench) for its tasks, staging and grading code. Tasks graded only
by an LLM judge are left out, and the judge's part of the others is not scored,
so scores are not comparable with PawBench's leaderboard. Running NAME again
goes on after the last graded task.
"""
import argparse, asyncio, hashlib, json, os, pathlib, shlex, shutil, socket, subprocess, sys, tempfile, threading, time, urllib.parse

HERE = pathlib.Path(__file__).resolve().parent
ROOT = HERE.parents[1]
BENCH = pathlib.Path(os.environ.get('PAWBENCH_DIR', ROOT / 'research/pawbench')).resolve()
sys.path[:0] = [str(BENCH), str(ROOT / 'bench/harness_bench'), str(ROOT / 'bench/tools')]
from pawbench import PawBenchBackend
from pawbench.backend import WORKSPACE_ROOT, _stage_workspace_files
import diagnose, run as harness_bench

ENGINE = shutil.which('docker') or shutil.which('container')


class HostFolder:
    """The part of a PawBench environment that staging uses, on the folder the
    container will mount as its workspace."""

    def __init__(self, root):
        self.root = root

    def path(self, inside):
        return self.root / pathlib.PurePosixPath(inside).relative_to(WORKSPACE_ROOT)

    async def execute_command(self, command, timeout=None):
        mkdir, p, folder = shlex.split(command)
        assert (mkdir, p) == ('mkdir', '-p'), command
        self.path(folder).mkdir(parents=True, exist_ok=True)

    async def copy_to(self, source, destination):
        target = self.path(destination)
        if source.is_dir():  # like `docker cp`: into a folder that exists, else as it
            shutil.copytree(source, target / source.name if target.is_dir() else target)
        else:
            shutil.copy(source, target)

    async def write_file(self, path, content):
        self.path(path).parent.mkdir(parents=True, exist_ok=True)
        self.path(path).write_text(content)


def build_image():
    if image := os.environ.get('GOH_IMAGE'):
        return image
    go = os.environ.get('GO') or shutil.which('go') or str(ROOT / 'research/tooling/go/bin/go')
    version = subprocess.run(['git', '-C', str(ROOT), 'describe', '--tags', '--always', '--dirty'],
                             capture_output=True, text=True, check=True).stdout.strip()
    (ROOT / 'bin').mkdir(exist_ok=True)
    with tempfile.TemporaryDirectory(dir=ROOT / 'bin') as d:
        d = pathlib.Path(d)
        subprocess.run([go, 'build', '-trimpath', '-ldflags', f'-s -w -X main.version={version}', '-o', d / 'goh', './cmd/harness'],
                       cwd=ROOT, check=True, env={**os.environ, 'GOOS': 'linux', 'GOARCH': harness_bench.arch(), 'CGO_ENABLED': '0'})
        for f in (HERE / 'Dockerfile', ROOT / 'bench/harness_bench/entrypoint.py', BENCH / 'requirements.txt'):
            shutil.copy(f, d)
        image = 'goh/pawbench:' + hashlib.sha256(b''.join(p.read_bytes() for p in sorted(d.iterdir()))).hexdigest()[:12]
        if subprocess.run([ENGINE, 'image', 'inspect', image], capture_output=True).returncode:
            subprocess.run([ENGINE, 'build', '--tag', image, '--file', str(d / 'Dockerfile'), str(d)], check=True)
    return image


def expose(base_url):
    """Relays the model server to the containers' own network, which is not
    reachable from outside this machine; returns the URL containers use."""
    url = urllib.parse.urlsplit(base_url)
    if url.hostname not in ('127.0.0.1', 'localhost'):
        return base_url
    if 'docker' in pathlib.Path(ENGINE).name:
        sys.exit('with Docker, give a --base-url that containers can reach')
    network = json.loads(subprocess.run([ENGINE, 'network', 'inspect', 'default'], capture_output=True, check=True).stdout)[0]
    server = socket.create_server((network['status']['ipv4Gateway'], 0))

    def pipe(a, b):
        try:
            while data := a.recv(65536):
                b.sendall(data)
            b.shutdown(socket.SHUT_WR)
        except OSError:
            for s in (a, b):
                s.close()

    def serve():
        while True:
            client, _ = server.accept()
            try:
                upstream = socket.create_connection((url.hostname, url.port))
            except OSError:
                client.close()
                continue
            for pair in ((client, upstream), (upstream, client)):
                threading.Thread(target=pipe, args=pair, daemon=True).start()

    threading.Thread(target=serve, daemon=True).start()
    host, port = server.getsockname()
    return f'http://{host}:{port}{url.path}'


def container(args, name, limit, log):
    """Runs one throwaway container; its exit code, or None if the time limit ended it."""
    with open(log, 'wb') as out:
        process = subprocess.Popen([ENGINE, 'run', '--rm', '--name', name, *args], stdout=out, stderr=out, stdin=subprocess.DEVNULL)
        try:
            return process.wait(limit)
        except subprocess.TimeoutExpired:
            return None
        finally:
            if process.poll() is None:
                subprocess.run([ENGINE, 'kill', name], capture_output=True)
                process.wait(60)


def run_task(task, folder, image, config):
    if folder.exists():  # an attempt that never got a result
        shutil.rmtree(folder)
    workspace, trace, out = folder / 'workspace', folder / 'trace/round-1', folder / 'grade'
    for d in (workspace / 'output', workspace / 'sessions', trace, out, folder / 'input'):
        d.mkdir(parents=True)
    asyncio.run(_stage_workspace_files(env=HostFolder(workspace), task=task, assets_dir=BENCH / 'data' / PawBenchBackend.DEFAULT_DATASET / 'assets',
                                       agent_name='goh', verbose=True))
    (folder / 'input/config.json').write_text(json.dumps(config))
    (folder / 'input/prompt.txt').write_text(task.prompt)
    name, env = f'pawbench-{task.file_path.stem[:4].lower()}-{os.getpid()}', []
    for key, value in (('CONFIG', '/input/config.json'), ('PROMPT', '/input/prompt.txt'), ('TRACE', '/trace'), ('STATE', '/tmp/state'), ('WORKSPACE', WORKSPACE_ROOT)):
        env += ['--env', f'HARNESSBENCH_{key}={value}']
    began = time.time()
    code = container(['--cpus', '2', '--memory', '4g', *env, '--volume', f'{workspace}:{WORKSPACE_ROOT}', '--volume', f'{trace}:/trace',
                      '--volume', f'{folder / "input"}:/input:ro', image], name, task.timeout_seconds, folder / 'agent.log')
    seconds = round(time.time() - began, 3)
    journals = [diagnose.read_journal(j) for j in sorted(trace.glob('sessions/*.jsonl'))]
    if code is not None and not any(j['requests'] for j in journals):
        sys.exit(f"{task.file_path.stem}: goh got no reply from the model; stopped, run {folder.parents[1].name} again to go on. See {folder / 'agent.log'}")
    container(['--network', 'none', '--cpus', '2', '--memory', '4g', '--entrypoint', 'python3', '--volume', f'{BENCH}:/pawbench:ro', '--volume', f'{HERE}:/adapter:ro',
               '--volume', f'{workspace}:/workspace:ro', '--volume', f'{trace}:/trace:ro', '--volume', f'{out}:/out', image, '-B',
               '/adapter/grade.py', '/pawbench/' + str(task.file_path.relative_to(BENCH))], name + '-grade', 900, folder / 'grade.log')
    result = {'task_id': task.file_path.stem, 'status': 'timeout' if code is None else 'completed' if code == 0 else 'error',
              'grading': f'automatic checks only ({task.grading_type} task)', 'elapsed_sec': seconds, 'harness_image': image,
              'provider_request_count': sum(j['requests'] for j in journals),
              'provider_trace': {'token_usage': {'input_tokens': sum(j['prompt'] for j in journals), 'cached_input_tokens': sum(j['cached'] for j in journals),
                                                 'output_tokens': sum(j['output'] for j in journals)}},
              'outcome_score': None, 'task_success': False}
    if (out / 'grade.json').exists():
        grade = json.loads((out / 'grade.json').read_text())
        checks = grade['breakdown']
        # PawBench counts a task as passed only at full score.
        result.update(outcome_score=grade['score'], task_success=grade['score'] >= grade['max_score'], notes=grade['notes'], oracle={'checks': [
            {'id': k, 'pass': v >= 1, 'weight': round((1 - v) / len(checks) if v < 1 else 1 / len(checks), 4), 'detail': f'scored {v}'} for k, v in checks.items()]})
    (folder / 'result.json').write_text(json.dumps(result, indent=1))
    return result


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument('name')
    ap.add_argument('--tasks', help='comma-separated names or their first letters (default: all with automatic checks)')
    ap.add_argument('--list', action='store_true', help='print the tasks and stop')
    for option, default in (('--base-url', None), ('--model', None), ('--thinking', 'medium'), ('--context-window', 32768), ('--max-tokens', 8192), ('--max-agent-turns', 60)):
        ap.add_argument(option, default=default, type=type(default) if default else str)
    a = ap.parse_args()
    tasks = [t for t in PawBenchBackend(BENCH).load_tasks() if t.grading_type != 'llm_judge']
    if a.tasks:
        wanted = a.tasks.split(',')
        tasks = [t for t in tasks if any(t.file_path.stem.startswith(w) for w in wanted)]
    if a.list:
        return print('\n'.join(t.file_path.stem for t in tasks))
    if not a.base_url or not a.model:
        ap.error('--base-url and --model are needed')
    image = build_image()
    config = json.loads(harness_bench.goh_config(expose(a.base_url), a.model, a.max_tokens, None, a.thinking, a.context_window, a.max_agent_turns))
    for task in tasks:
        folder = ROOT / 'bench/results/pawbench' / a.name / 'tasks' / task.file_path.stem
        if (folder / 'result.json').exists():
            continue
        config['goh']['max_run_seconds'] = task.timeout_seconds - 30  # as for the other benchmarks
        r = run_task(task, folder, image, config)
        print(f"[{r['task_id']}] {r['status']} score={r['outcome_score']} elapsed={r['elapsed_sec']}s", flush=True)


if __name__ == '__main__':
    main()
