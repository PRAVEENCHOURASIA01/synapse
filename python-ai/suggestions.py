"""
Synapse AI Suggestions — proactive, context-aware suggestions.

Rules are deliberately conservative. Suggestions are only offered when there
is strong signal and a meaningful action to suggest. AI NEVER auto-executes.
"""

from dataclasses import dataclass
from typing import Optional

from memory import SessionMemory


@dataclass
class SuggestionRule:
    keywords: list[str]           # trigger keywords
    min_occurrences: int           # how many times they must appear
    message: str                   # the suggestion text
    look_back: int = 10            # how many recent commands to scan


_RULES: list[SuggestionRule] = [
    SuggestionRule(
        keywords=["wget", "curl", "download"],
        min_occurrences=3,
        message="You've downloaded several files. Want me to help organise them?",
        look_back=10,
    ),
    SuggestionRule(
        keywords=[".jpg", ".png", ".jpeg", ".gif", ".webp"],
        min_occurrences=3,
        message="You've moved or worked with many images. Want me to sort them into subfolders?",
        look_back=10,
    ),
    SuggestionRule(
        keywords=["rm ", "delete", "unlink"],
        min_occurrences=4,
        message="You've deleted many files. Want a quick summary of what was removed this session?",
        look_back=10,
    ),
    SuggestionRule(
        keywords=["git commit", "git push"],
        min_occurrences=3,
        message="You've been committing frequently. Want a summary of today's git activity?",
        look_back=15,
    ),
    SuggestionRule(
        keywords=["npm install", "pip install", "brew install"],
        min_occurrences=3,
        message="You've installed several packages. Want me to list what was installed this session?",
        look_back=15,
    ),
    SuggestionRule(
        keywords=["permission denied", "sudo"],
        min_occurrences=2,
        message="You've hit permission errors. Want help diagnosing the issue?",
        look_back=5,
    ),
]


class SuggestionEngine:
    """
    Watches command history and returns proactive suggestions when patterns emerge.

    Suggestions are returned as strings to be displayed by the Go frontend.
    The AI never executes anything autonomously.
    """

    def __init__(self, memory: SessionMemory) -> None:
        self._memory = memory
        # Track which rules have been suggested to avoid repeating.
        self._suggested: set[int] = set()

    def maybe_suggest(self, latest_command: str) -> Optional[str]:
        """
        Evaluate all rules against current memory. Return a suggestion string
        if a rule fires for the first time, otherwise None.
        """
        for i, rule in enumerate(_RULES):
            if i in self._suggested:
                continue

            count = self._count_keyword_occurrences(rule.keywords, rule.look_back)
            if count >= rule.min_occurrences:
                self._suggested.add(i)
                return rule.message

        return None

    def _count_keyword_occurrences(self, keywords: list[str], look_back: int) -> int:
        """Count how many recent commands contain at least one of the keywords."""
        recent = self._memory.recent_commands(look_back)
        count = 0
        for rec in recent:
            for kw in keywords:
                if kw.lower() in rec.raw.lower():
                    count += 1
                    break  # count each command only once per rule
        return count

    def reset(self) -> None:
        """Clear fired rule history (e.g. when AI session restarts)."""
        self._suggested.clear()