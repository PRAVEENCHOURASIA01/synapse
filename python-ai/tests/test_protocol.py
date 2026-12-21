import json
import os
import subprocess
import sys

from conftest import ENGINE_DIR


def start_engine(tmp_path, extra_env=None):
    env = dict(os.environ)
    env.update({"SYNAPSE_AI_ENABLED": "false", "SYNAPSE_MODEL_PATH": "", "PYTHONUNBUFFERED": "1", "PYTHONIOENCODING": "utf-8"})
    env.update(extra_env or {})
    return subprocess.Popen(
        [sys.executable, os.path.join(ENGINE_DIR, "main.py")],
        stdin=subprocess.PIPE,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        cwd=str(tmp_path),
        env=env,
    )


def send(proc, message):
    proc.stdin.write((json.dumps(message) + "\n").encode())
    proc.stdin.flush()


def receive(proc):
    line = proc.stdout.readline()
    assert line, "engine closed its output; stderr: " + proc.stderr.read().decode(errors="replace")
    return json.loads(line)


def test_engine_protocol_without_model(tmp_path):
    proc = start_engine(tmp_path)
    try:
        assert receive(proc)["type"] == "loading"
        ready = receive(proc)
        assert ready["type"] == "ready"
        assert ready["model"] is False
        assert "turned off" in ready["data"]

        send(proc, {"type": "ping", "id": 1})
        assert receive(proc) == {"type": "pong", "id": 1}

        send(proc, {"type": "translate", "id": 2, "data": "find all python files here", "cwd": str(tmp_path), "shell": "/bin/bash", "os": "linux"})
        reply = receive(proc)
        assert reply == {"type": "command_preview", "id": 2, "data": "find . -name '*.py'"}

        send(proc, {"type": "translate", "id": 3, "data": "tell me a joke {with braces}", "cwd": str(tmp_path)})
        reply = receive(proc)
        assert reply["type"] == "error" and reply["id"] == 3

        proc.stdin.write(b"this is not json\n")
        proc.stdin.flush()
        assert receive(proc)["type"] == "error"

        send(proc, {"type": "query", "id": 4, "data": "what did I {just} do?"})
        reply = receive(proc)
        assert reply["type"] == "response" and reply["id"] == 4

        send(proc, {"type": "command", "data": "ls\nfile.txt"})
        send(proc, {"type": "ping", "id": 5})
        assert receive(proc) == {"type": "pong", "id": 5}

        send(proc, {"type": "quit"})
        assert proc.wait(timeout=10) == 0
    finally:
        if proc.poll() is None:
            proc.kill()
            proc.wait()


def test_missing_model_file_is_reported(tmp_path):
    proc = start_engine(tmp_path, {"SYNAPSE_AI_ENABLED": "true", "SYNAPSE_MODEL_PATH": str(tmp_path / "missing.gguf")})
    try:
        receive(proc)
        ready = receive(proc)
        assert ready["model"] is False
        assert "missing" in ready["data"]
    finally:
        proc.kill()
        proc.wait()


def test_engine_exits_when_input_closes(tmp_path):
    proc = start_engine(tmp_path)
    receive(proc)
    receive(proc)
    proc.stdin.close()
    assert proc.wait(timeout=10) == 0


def test_stray_output_goes_to_stderr(tmp_path):
    code = (
        "import os, sys; sys.path.insert(0, %r); import main; "
        "ch = main.Channel(main.open_protocol_stream()); "
        "os.write(1, b'noise from C\\n'); print('noise from python'); ch.send(type='ok')"
    ) % ENGINE_DIR
    result = subprocess.run([sys.executable, "-c", code], capture_output=True, timeout=30)
    assert result.stdout.decode().splitlines() == ['{"type": "ok"}']
    assert b"noise from C" in result.stderr and b"noise from python" in result.stderr
