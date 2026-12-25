# goh with the Python packages Harness-Bench gives every harness. run.py stages
# the build folder: goh, entrypoint.py and the benchmark's own package lock.
FROM node:22-bookworm-slim AS node
FROM python:3.12-slim-bookworm
RUN apt-get update \
    && apt-get install -y --no-install-recommends bash git procps ripgrep sqlite3 \
    && rm -rf /var/lib/apt/lists/* \
    && ln -sf /usr/local/bin/python3 /usr/bin/python3
COPY --from=node /usr/local/bin/node /usr/local/bin/node
COPY requirements.lock verify_toolchain.py /opt/harnessbench/
RUN pip install --no-cache-dir --disable-pip-version-check -r /opt/harnessbench/requirements.lock \
    && python /opt/harnessbench/verify_toolchain.py --python-only
COPY goh /usr/local/bin/goh
COPY entrypoint.py /opt/harness/bin/run
RUN chmod 755 /usr/local/bin/goh /opt/harness/bin/run && goh --version
USER 1000:1000
ENTRYPOINT ["/opt/harness/bin/run"]
