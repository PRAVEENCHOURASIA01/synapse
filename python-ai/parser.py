"""
Synapse AI Parser — natural language → shell command translation.
"""

import re
from typing import Optional

from engine import AIEngine


# Rule-based fallbacks for common patterns so the app works even without a model.
_RULES: list[tuple[re.Pattern, str]] = [
    # "move/shift all <ext> from <src> to <dst>"
    (
        re.compile(
            r"(?:move|shift|transfer)\s+all\s+(\w+)\s+(?:files?\s+)?from\s+(.+?)\s+to\s+(.+)",
            re.IGNORECASE,
        ),
        lambda m: f"mv ~/{m.group(2).strip()}/*.{m.group(1).strip().lstrip('.')} ~/{m.group(3).strip()}/",
    ),
    # "copy all <ext> from <src> to <dst>"
    (
        re.compile(
            r"copy\s+all\s+(\w+)\s+(?:files?\s+)?from\s+(.+?)\s+to\s+(.+)",
            re.IGNORECASE,
        ),
        lambda m: f"cp ~/{m.group(2).strip()}/*.{m.group(1).strip().lstrip('.')} ~/{m.group(3).strip()}/",
    ),
    # "delete all <ext> in/from <dir>"
    (
        re.compile(
            r"delete\s+all\s+(\w+)\s+(?:files?\s+)?(?:in|from)\s+(.+)",
            re.IGNORECASE,
        ),
        lambda m: f"rm ~/{m.group(2).strip()}/*.{m.group(1).strip().lstrip('.')}",
    ),
    # "list all files in <dir>"
    (
        re.compile(r"list\s+all\s+files?\s+in\s+(.+)", re.IGNORECASE),
        lambda m: f"ls -la ~/{m.group(1).strip()}/",
    ),
    # "find all <ext> files"
    (
        re.compile(r"find\s+all\s+(\w+)\s+files?", re.IGNORECASE),
        lambda m: f"find . -name '*.{m.group(1).strip().lstrip('.')}'",
    ),
    # "create a directory named <name>"
    (
        re.compile(r"create\s+a?\s*(?:directory|folder)\s+(?:named|called)?\s+(.+)", re.IGNORECASE),
        lambda m: f"mkdir -p {m.group(1).strip()}",
    ),
    # "show disk usage"
    (
        re.compile(r"show\s+(?:disk\s+)?usage", re.IGNORECASE),
        "df -h",
    ),
    # "show processes"
    (
        re.compile(r"show\s+(?:running\s+)?processes?", re.IGNORECASE),
        "ps aux",
    ),
    # "how much memory / ram is free"
    (
        re.compile(r"(?:how\s+much\s+)?(?:memory|ram)(?:\s+is)?\s+(?:free|available)", re.IGNORECASE),
        "free -h",
    ),
]


class CommandParser:
    """
    Translates natural language instructions to shell commands.

    Uses rule-based matching first for speed and reliability,
    then falls back to the AI engine if no rule matches.
    """

    def __init__(self, engine: AIEngine) -> None:
        self.engine = engine

    def translate(self, text: str, cwd: str = "") -> str:
        """
        Attempt rule-based translation first, then AI fallback.
        Returns a shell command string.
        """
        rule_result = self._apply_rules(text)
        if rule_result is not None:
            return rule_result

        # AI fallback.
        return self.engine.translate_to_command(text, cwd=cwd)

    def _apply_rules(self, text: str) -> Optional[str]:
        """Try each rule in order; return the first match or None."""
        for pattern, handler in _RULES:
            match = pattern.search(text)
            if match:
                if callable(handler):
                    try:
                        return handler(match)
                    except Exception:  # noqa: BLE001
                        continue
                else:
                    return handler
        return None