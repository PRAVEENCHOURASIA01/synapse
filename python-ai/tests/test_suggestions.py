from memory import SessionMemory
from suggestions import _RULES, SuggestionEngine


def test_every_tip_ends_with_a_question_to_type():
    for rule in _RULES:
        assert "ask: " in rule.message
        question = rule.message.split("ask: ", 1)[1]
        assert question.endswith("?")
        assert not rule.message.lower().startswith("want")


def test_tip_fires_once_after_enough_matching_commands():
    memory = SessionMemory()
    engine = SuggestionEngine(memory)
    tips = []
    for name in ["a", "b", "c", "d", "e"]:
        memory.record("rm " + name + ".txt")
        tips.append(engine.maybe_suggest("rm " + name + ".txt"))
    fired = [t for t in tips if t]
    assert fired == ["You've deleted many files. For a summary, ask: what did I delete?"]
