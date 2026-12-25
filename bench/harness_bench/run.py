#!/usr/bin/env python3
"""Run Harness-Bench (github.com/Qihoo360/harness-bench) with goh.

  uv run --project research/harness-bench python bench/harness_bench/run.py \\
    --base-url http://127.0.0.1:11434/v1 --model qwen3.5:4b --thinking off \\
    --context-window 32768 --max-tokens 4096 --workers 1 --tasks 028-excel-like-cleaning

Every option goes to the benchmark's own tools/run_benchmark.py, which is used
unmodified from a checkout (HARNESS_BENCH_DIR, default research/harness-bench).
This file only adds goh to its harness list and, where Docker is not installed,
runs its Docker commands with Apple's `container`.
"""
import hashlib, json, os, pathlib, platform, shutil, subprocess, sys, tempfile

HERE = pathlib.Path(__file__).resolve().parent
ROOT = HERE.parents[1]
BENCH = pathlib.Path(os.environ.get('HARNESS_BENCH_DIR', ROOT / 'research/harness-bench')).resolve()
sys.path[:0] = [str(BENCH / 'tools'), str(BENCH / 'src')]
import container_runtime

APPLE = shutil.which('docker') is None
GATEWAY = 'host.docker.internal'
# Docker options without an Apple counterpart. Each Apple container is its own
# virtual machine, which already gives the isolation these ask for.
DROP_VALUE = {'--security-opt', '--pids-limit', '--add-host'}
DROP_FLAG = {'--pull=false', '--provenance=false', '--no-healthcheck'}
KEEP_FLAG = {'--rm', '--read-only'}


def apple_args(args):
    """The `container` arguments for a docker command line."""
    if args[:1] == ('volume',):
        return [a for a in args if a != '--force']
    if args[:1] == ('pull',):
        return ['image', 'pull', '--platform', 'linux/' + arch(), *args[1:]]
    if args[:1] not in (('run',), ('build',)):
        return list(args)
    out, i = [args[0], '--progress', 'none' if args[0] == 'run' else 'plain'], 1
    while i < len(args):
        a = args[i]
        if not a.startswith('-'):  # the image: the rest is its command
            return out + list(args[i:])
        if a in DROP_FLAG | KEEP_FLAG:
            out += [a] * (a in KEEP_FLAG)
            i += 1
            continue
        value = args[i + 1]
        i += 2
        if a in DROP_VALUE or (a, value) == ('--network', 'bridge'):
            continue
        if a == '--tmpfs':
            value = value.split(':')[0]
        out += [a, value]
    return out


def arch():
    return 'arm64' if platform.machine() in ('arm64', 'aarch64') else 'amd64'


def apple(*args, **kw):
    if args[:2] == ('image', 'inspect'):
        done = container_runtime.run(['container', 'image', 'inspect', args[2]], check=kw.get('check', True))
        if done.returncode == 0 and '--format' in args:
            image = json.loads(done.stdout)[0]
            config = next(v['config'] for v in image['variants'] if v['platform']['architecture'] == arch())
            label = args[4].split('"')[1] if 'Labels' in args[4] else ''
            done.stdout = (config['config'].get('Labels') or {}).get(label, '') if label else 'sha256:' + image['id']
        return done
    return container_runtime.run(['container', *apple_args(args)], **kw)


def normalize_paths(*, workspace, runtime, labels, writable_by_controller):
    """The runner's permission step between agent and grader, done on the host:
    Apple's shared folders belong to this user, and a container may not change
    the mode of the mounted folder itself. Links and special files are refused."""
    paths = [pathlib.Path(p) for top in (workspace, runtime) for p in (top, *pathlib.Path(top).rglob('*'))]
    for p in paths:
        if p.is_symlink() or not (p.is_dir() or p.is_file()):
            raise RuntimeError(f'unsafe agent-owned path: {p}')
    for p in paths:
        mode = p.stat().st_mode & 0o777
        execute = 0o111 if p.is_dir() or mode & 0o111 else 0
        p.chmod(mode | 0o666 | execute if writable_by_controller else (mode | 0o444 | execute) & ~0o022)


def build_image():
    """Builds the goh image for this checkout and returns its name. GOH_IMAGE
    names one built earlier, to run another version again."""
    if image := os.environ.get('GOH_IMAGE'):
        return image, image.rsplit(':', 1)[-1]
    go = os.environ.get('GO') or shutil.which('go') or str(ROOT / 'research/tooling/go/bin/go')
    version = subprocess.run(['git', '-C', str(ROOT), 'describe', '--tags', '--always', '--dirty'],
                             capture_output=True, text=True, check=True).stdout.strip()
    with tempfile.TemporaryDirectory(dir=ROOT / 'bin') as d:
        d = pathlib.Path(d)
        subprocess.run([go, 'build', '-trimpath', '-ldflags', f'-s -w -X main.version={version}', '-o', d / 'goh', './cmd/harness'],
                       cwd=ROOT, check=True, env={**os.environ, 'GOOS': 'linux', 'GOARCH': arch(), 'CGO_ENABLED': '0'})
        for f in (HERE / 'Dockerfile', HERE / 'entrypoint.py', BENCH / 'docker/openclaw/requirements.lock', BENCH / 'docker/openclaw/verify_toolchain.py'):
            shutil.copy(f, d)
        tag = hashlib.sha256(b''.join(p.read_bytes() for p in sorted(d.iterdir()))).hexdigest()[:12]
        image = f'goh/harness-bench:{tag}'
        if container_runtime.docker('image', 'inspect', image, check=False).returncode:
            container_runtime.docker('build', '--tag', image, '--file', str(d / 'Dockerfile'), str(d), capture=False)
    return image, version


def goh_config(base_url, model, max_tokens, temperature, thinking, context_window, max_agent_turns, seconds=None):
    # The benchmark's proxy sets the temperature. goh is told the limits the
    # benchmark enforces, so it can plan for them; 30 s are left to finish.
    return json.dumps({'base_url': base_url, 'goh': {
        'protocol': 'chat_completions', 'model': model, 'context_window': context_window, 'output_budget': max_tokens,
        'max_turns': max_agent_turns, **({'max_run_seconds': seconds - 30} if seconds else {}),
        'output_parameter': 'max_tokens', 'reasoning_effort': 'none' if thinking == 'off' else thinking,
        # GOH_EXPERIMENTS=a,b measures goh with those experiments on.
        'experiments': [e for e in os.environ.get('GOH_EXPERIMENTS', '').split(',') if e]}})


def main():
    host = GATEWAY
    if APPLE:
        container_runtime.docker = apple
        container_runtime.require_docker = lambda: apple('system', 'status')
        container_runtime.docker_security_identity = lambda: {
            'schema_version': 1, 'level': 'transitional', 'engine': 'apple-container',
            'network_policy': 'direct-no-secret-model-endpoint-over-bridge'}
        network = json.loads(apple('network', 'inspect', 'default').stdout)[0]
        host = network['status']['ipv4Gateway']
    import harness_runtime, run_benchmark

    image, version = build_image()
    harness_runtime.SPECS['goh'] = harness_runtime.HarnessSpec(
        harness_id='goh', version=version, image=image, protocol='chat_completions',
        config_name='config.json', docker_context=None, trace_complete=True)
    if APPLE:
        run_benchmark.normalize_agent_owned_paths = normalize_paths
    render, context = run_benchmark.render_harness_config, run_benchmark.hook_context

    def render_config(spec, *, base_url, **kw):
        base_url = base_url.replace(GATEWAY, host)
        seconds = int(sys.argv[sys.argv.index('--timeout') + 1]) if '--timeout' in sys.argv else None
        return goh_config(base_url, **kw, seconds=seconds) if spec.harness_id == 'goh' else render(spec, base_url=base_url, **kw)

    run_benchmark.render_harness_config = render_config
    run_benchmark.hook_context = lambda *a, **kw: {**context(*a, **kw), 'service_public_host': host}
    sys.argv += ['--harness', 'goh', '--harness-image', image]
    run_benchmark.main()


if __name__ == '__main__':
    main()
