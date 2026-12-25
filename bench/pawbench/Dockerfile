# goh with the tools PawBench's own agent images have, less what only a browser
# or desktop agent can use (Chromium, Xfce). The same image grades, as upstream.
# run.py stages the build folder: goh, entrypoint.py, requirements.txt.
FROM node:22-bookworm-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends bash build-essential ca-certificates curl git jq procps \
       python3 python3-pip python3-venv ripgrep sqlite3 wget poppler-utils \
    && rm -rf /var/lib/apt/lists/*
COPY requirements.txt /opt/pawbench-requirements.txt
RUN pip3 install --no-cache-dir --break-system-packages -r /opt/pawbench-requirements.txt \
    requests matplotlib Pillow scikit-learn python-docx yfinance certifi fastapi uvicorn httpx openai oss2
COPY entrypoint.py /opt/harness/run
COPY goh /usr/local/bin/goh
RUN chmod 755 /usr/local/bin/goh /opt/harness/run && goh --version
ENTRYPOINT ["/opt/harness/run"]
