import os
import sys
import traceback


class AIEngine:
    def __init__(self, model_path, enabled=True):
        self.model_path = os.path.expanduser(model_path or "")
        self.enabled = enabled
        self.status = ""
        self._llm = None
        if not enabled:
            self.status = "AI is turned off in the Synapse settings."
        elif not self.model_path:
            self.status = "No AI model has been set up yet."
        elif not os.path.isfile(self.model_path):
            self.status = "The AI model file is missing: " + self.model_path
        else:
            self._load()

    def _load(self):
        try:
            from llama_cpp import Llama
        except Exception as exc:
            self.status = "The AI library (llama-cpp-python) is not installed for this Python: " + str(exc)
            return
        try:
            self._llm = Llama(
                model_path=self.model_path,
                n_ctx=4096,
                n_threads=max(1, os.cpu_count() or 4),
                n_gpu_layers=-1,
                verbose=False,
            )
            self.status = os.path.basename(self.model_path)
        except Exception as exc:
            traceback.print_exc(file=sys.stderr)
            self.status = "The AI model could not be loaded: " + str(exc)

    @property
    def is_ready(self):
        return self._llm is not None

    def chat(self, system, user, max_tokens=160):
        if self._llm is None:
            raise RuntimeError(self.status or "No AI model is loaded.")
        result = self._llm.create_chat_completion(
            messages=[
                {"role": "system", "content": system},
                {"role": "user", "content": user},
            ],
            temperature=0.0,
            max_tokens=max_tokens,
        )
        content = result["choices"][0]["message"].get("content") or ""
        return content.strip()

    def answer(self, question, context="", os_name=""):
        if self._llm is None:
            return "No AI model is loaded, so Synapse cannot answer questions yet. " + self.status
        system = (
            "You are Synapse, a helpful assistant inside a terminal. "
            "Answer briefly and plainly, using the session context when it helps. "
            "You only know the commands in the session context and the output shown with them; "
            "you cannot see files, folders or anything else on the computer. "
            "If the answer is not in the session context, say you cannot tell from this session "
            "and suggest one command the user could run to find out."
        )
        system_name = system_label(os_name)
        if system_name:
            system += " The computer runs " + system_name + ", so any command you suggest must work there."
        user = question
        if context:
            user = "Recent session context:\n" + context + "\n\nQuestion: " + question
        return self.chat(system, user, max_tokens=256)


def system_label(os_name):
    name = (os_name or "").lower()
    if name.startswith("darwin") or name == "macos":
        return "macOS"
    if name.startswith("win"):
        return "Windows"
    if name.startswith("linux"):
        return "Linux"
    return ""
