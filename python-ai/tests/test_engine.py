from engine import AIEngine, system_label


class FakeLlama:
    def __init__(self):
        self.messages = None

    def create_chat_completion(self, messages, temperature, max_tokens):
        self.messages = messages
        return {"choices": [{"message": {"content": "  You deleted a.txt.  "}}]}


def test_answer_uses_session_and_admits_what_it_cannot_see():
    engine = AIEngine(model_path="", enabled=False)
    llm = FakeLlama()
    engine._llm = llm
    reply = engine.answer("what did I delete?", "Recent commands:\n  1. rm a.txt", os_name="darwin")
    assert reply == "You deleted a.txt."
    system = llm.messages[0]["content"]
    user = llm.messages[1]["content"]
    assert "cannot see files" in system and "cannot tell from this session" in system
    assert "The computer runs macOS" in system
    assert "rm a.txt" in user and user.endswith("Question: what did I delete?")


def test_answer_without_model_explains():
    engine = AIEngine(model_path="", enabled=False)
    assert engine.answer("what did I do?").startswith("No AI model is loaded")


def test_system_label():
    assert system_label("darwin") == "macOS"
    assert system_label("windows") == "Windows"
    assert system_label("win32") == "Windows"
    assert system_label("linux") == "Linux"
    assert system_label("") == ""
