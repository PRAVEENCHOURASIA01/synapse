#!/usr/bin/env python3
"""
Synapse AI Engine — entry point.

Reads JSON lines from stdin, processes them, and writes JSON lines to stdout.
Spawned and managed by the Go process via subprocess.
"""

import json
import os
import sys
from typing import Any

from engine import AIEngine
from memory import SessionMemory
from parser import CommandParser
from suggestions import SuggestionEngine


def send(msg: dict[str, Any]) -> None:
    """Write a JSON message to stdout and flush immediately."""
    print(json.dumps(msg), flush=True)


def main() -> None:
    model_path = os.environ.get("SYNAPSE_MODEL_PATH", "")
    ai_enabled = os.environ.get("SYNAPSE_AI_ENABLED", "false").lower() == "true"

    engine = AIEngine(model_path=model_path, enabled=ai_enabled)
    memory = SessionMemory()
    parser = CommandParser(engine=engine)
    suggester = SuggestionEngine(memory=memory)

    # Signal readiness.
    send({"type": "pong"})

    for raw_line in sys.stdin:
        raw_line = raw_line.strip()
        if not raw_line:
            continue

        try:
            msg = json.loads(raw_line)
        except json.JSONDecodeError as exc:
            send({"type": "error", "data": f"Invalid JSON: {exc}"})
            continue

        msg_type: str = msg.get("type", "")
        data: str = msg.get("data", "")

        if msg_type == "ping":
            send({"type": "pong"})

        elif msg_type == "quit":
            break

        elif msg_type == "translate":
            # Natural language → shell command.
            command = parser.translate(data)
            send({"type": "command_preview", "data": command})

        elif msg_type == "query":
            # Free-form question about session context.
            context = memory.recent_context(n=20)
            answer = engine.query(question=data, context=context)
            send({"type": "response", "data": answer})

        elif msg_type == "command":
            # AI observes a command that was executed.
            memory.record(data)
            suggestion = suggester.maybe_suggest(data)
            if suggestion:
                send({"type": "suggestion", "data": suggestion})

        else:
            send({"type": "error", "data": f"Unknown message type: {msg_type!r}"})


if __name__ == "__main__":
    try:
        main()
    except KeyboardInterrupt:
        pass
    except BrokenPipeError:
        # Parent process closed the pipe — exit silently.
        sys.exit(0)