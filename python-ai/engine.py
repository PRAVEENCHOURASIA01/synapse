"""
Synapse AI Engine — model loading and inference via llama-cpp-python.
"""

import os
import sys
from pathlib import Path
from typing import Optional


class AIEngine:
    """
    Wraps llama-cpp-python for text generation.

    If `enabled` is False or the model file is missing, the engine operates
    in stub mode — returning rule-based or placeholder responses so the rest
    of the application continues to function.
    """

    def __init__(self, model_path: str, enabled: bool = True) -> None:
        self.enabled = enabled
        self.model_path = os.path.expanduser(model_path) if model_path else ""
        self._llm = None

        if self.enabled and self.model_path:
            self._load_model()

    def _load_model(self) -> None:
        """Attempt to load the GGUF model via llama-cpp-python."""
        if not Path(self.model_path).exists():
            print(
                f"[synapse-ai] Warning: model file not found at {self.model_path}. "
                "Running in stub mode. Download the GGUF file to proceed.",
                file=sys.stderr,
                flush=True,
            )
            return

        try:
            from llama_cpp import Llama  # type: ignore

            self._llm = Llama(
                model_path=self.model_path,
                n_ctx=4096,
                n_threads=os.cpu_count() or 4,
                verbose=False,
            )
        except ImportError:
            print(
                "[synapse-ai] Warning: llama-cpp-python is not installed. "
                "Run `pip install llama-cpp-python` to enable AI features.",
                file=sys.stderr,
                flush=True,
            )
        except Exception as exc:  # noqa: BLE001
            print(
                f"[synapse-ai] Warning: failed to load model: {exc}",
                file=sys.stderr,
                flush=True,
            )

    @property
    def is_ready(self) -> bool:
        """Returns True if the model is loaded and ready for inference."""
        return self._llm is not None

    def generate(self, prompt: str, max_tokens: int = 256, stop: Optional[list[str]] = None) -> str:
        """
        Generate text from a prompt. Falls back to stub if model is unavailable.
        """
        if self._llm is None:
            return self._stub_generate(prompt)

        stop_tokens = stop or ["\n", "```", "User:", "Assistant:"]
        result = self._llm(
            prompt,
            max_tokens=max_tokens,
            stop=stop_tokens,
            echo=False,
        )
        text: str = result["choices"][0]["text"].strip()
        return text

    def translate_to_command(self, natural_language: str, cwd: str = "") -> str:
        """
        Translate a natural language instruction to a shell command.
        Returns just the shell command string.
        """
        cwd_hint = f"\nCurrent directory: {cwd}" if cwd else ""
        prompt = (
            "You are a shell command translator. Given a plain English instruction, "
            "output ONLY the exact shell command to execute it. No explanation, no markdown. "
            "Just the raw shell command on a single line.\n"
            f"Instruction: {natural_language}{cwd_hint}\n"
            "Shell command:"
        )
        return self.generate(prompt, max_tokens=128, stop=["\n", "Instruction:", "Shell command:"])

    def answer_query(self, question: str, context: str = "") -> str:
        """
        Answer a question about terminal session context.
        """
        context_block = f"\nRecent session context:\n{context}\n" if context else ""
        prompt = (
            "You are Synapse, a helpful AI terminal assistant. "
            "Answer the following question concisely based on the session context.{context_block}"
            f"\nQuestion: {question}\nAnswer:"
        ).format(context_block=context_block)
        return self.generate(prompt, max_tokens=256, stop=["Question:", "User:"])

    def query(self, question: str, context: str = "") -> str:
        """Public alias for answer_query."""
        return self.answer_query(question=question, context=context)

    def _stub_generate(self, prompt: str) -> str:
        """
        Fallback generation when the model is not available.
        Returns a helpful message so the user knows AI is in stub mode.
        """
        return (
            "[AI stub mode] Model not loaded. "
            "Place a GGUF model at the configured path and restart Synapse."
        )