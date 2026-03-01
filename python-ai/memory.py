"""
Synapse AI Memory — in-memory session context tracking.

Context is NOT persisted between sessions by design.
"""

from collections import deque
from dataclasses import dataclass, field
from datetime import datetime
from typing import Deque


@dataclass
class CommandRecord:
    raw: str
    timestamp: datetime = field(default_factory=datetime.now)


class SessionMemory:
    """
    Stores commands observed during the current AI session.

    The session begins when the user types `open my ai` and is cleared
    when they type `close my ai` or Synapse exits.
    """

    def __init__(self, max_entries: int = 200) -> None:
        self._commands: Deque[CommandRecord] = deque(maxlen=max_entries)
        self._session_start: datetime = datetime.now()

    def record(self, raw: str) -> None:
        """Record a raw command string (may include output after a newline)."""
        self._commands.append(CommandRecord(raw=raw.strip()))

    def all_commands(self) -> list[CommandRecord]:
        """Return all recorded commands in order."""
        return list(self._commands)

    def recent_commands(self, n: int = 10) -> list[CommandRecord]:
        """Return the most recent n commands."""
        cmds = list(self._commands)
        return cmds[-n:] if len(cmds) > n else cmds

    def recent_context(self, n: int = 20) -> str:
        """
        Return a formatted context string suitable for an AI prompt.
        """
        cmds = self.recent_commands(n)
        if not cmds:
            return "No commands have been run in this session yet."

        lines = [f"Session started at {self._session_start.strftime('%H:%M:%S')}. Recent commands:"]
        for i, rec in enumerate(cmds, 1):
            ts = rec.timestamp.strftime("%H:%M:%S")
            # Limit output section to keep context concise.
            entry = rec.raw
            if len(entry) > 300:
                entry = entry[:300] + "…"
            lines.append(f"  {i}. [{ts}] {entry}")
        return "\n".join(lines)

    def command_count(self) -> int:
        """Return total number of commands recorded."""
        return len(self._commands)

    def clear(self) -> None:
        """Clear all recorded commands."""
        self._commands.clear()
        self._session_start = datetime.now()

    def has_recent_pattern(self, keywords: list[str], within_last: int = 5) -> bool:
        """
        Check if any of the given keywords appear in the last N commands.
        Used by the suggestion engine.
        """
        recent = self.recent_commands(within_last)
        for rec in recent:
            for kw in keywords:
                if kw.lower() in rec.raw.lower():
                    return True
        return False