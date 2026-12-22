import json
import os
import sys
import threading
import traceback

from engine import AIEngine
from memory import SessionMemory
from parser import CommandParser, TranslationError
from suggestions import SuggestionEngine


def open_protocol_stream():
    fd = os.dup(sys.__stdout__.fileno())
    try:
        os.dup2(sys.__stderr__.fileno(), sys.__stdout__.fileno())
    except OSError:
        pass
    sys.stdout = sys.stderr
    return os.fdopen(fd, "w", encoding="utf-8", newline="\n")


class Channel:
    def __init__(self, stream):
        self._stream = stream
        self._lock = threading.Lock()

    def send(self, **message):
        line = json.dumps(message, ensure_ascii=True)
        with self._lock:
            self._stream.write(line + "\n")
            self._stream.flush()


def read_messages(stream):
    for raw in stream:
        line = raw.decode("utf-8", errors="replace").strip()
        if not line:
            continue
        try:
            message = json.loads(line)
        except ValueError:
            yield None, line
            continue
        if isinstance(message, dict):
            yield message, line
        else:
            yield None, line


def handle(message, channel, engine, parser, memory, suggester):
    kind = str(message.get("type", ""))
    data = str(message.get("data", "") or "")
    request_id = message.get("id", 0)

    if kind == "ping":
        channel.send(type="pong", id=request_id)
    elif kind == "translate":
        try:
            command = parser.translate(
                data,
                cwd=str(message.get("cwd", "") or os.getcwd()),
                shell=str(message.get("shell", "") or ""),
                os_name=str(message.get("os", "") or sys.platform),
            )
            channel.send(type="command_preview", id=request_id, data=command)
        except TranslationError as exc:
            channel.send(type="error", id=request_id, data=str(exc))
    elif kind == "query":
        answer = engine.answer(
            data,
            memory.recent_context(n=20),
            os_name=str(message.get("os", "") or sys.platform),
        )
        channel.send(type="response", id=request_id, data=answer)
    elif kind == "command":
        memory.record(data)
        suggestion = suggester.maybe_suggest(data)
        if suggestion:
            channel.send(type="suggestion", data=suggestion)
    else:
        channel.send(type="error", id=request_id, data="Unknown request: " + kind)


def main():
    channel = Channel(open_protocol_stream())
    channel.send(type="loading")

    enabled = os.environ.get("SYNAPSE_AI_ENABLED", "false").lower() == "true"
    engine = AIEngine(model_path=os.environ.get("SYNAPSE_MODEL_PATH", ""), enabled=enabled)
    channel.send(type="ready", model=engine.is_ready, data=engine.status)

    memory = SessionMemory()
    parser = CommandParser(engine=engine)
    suggester = SuggestionEngine(memory=memory)

    for message, line in read_messages(sys.stdin.buffer):
        if message is None:
            channel.send(type="error", data="Synapse sent a message the AI engine could not read.")
            continue
        if message.get("type") == "quit":
            break
        try:
            handle(message, channel, engine, parser, memory, suggester)
        except Exception as exc:
            traceback.print_exc(file=sys.stderr)
            channel.send(type="error", id=message.get("id", 0), data="The AI engine hit an error: " + str(exc))


if __name__ == "__main__":
    try:
        main()
    except (KeyboardInterrupt, BrokenPipeError):
        pass
