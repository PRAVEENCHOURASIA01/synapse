import os

import pytest

from parser import CommandParser, Context, TranslationError, apply_rules, clean_command, extension, resolve_folder


@pytest.fixture
def home(tmp_path, monkeypatch):
    h = tmp_path / "home"
    for name in ["Downloads", "Pictures", "Desktop", "Documents/old notes"]:
        (h / name).mkdir(parents=True)
    monkeypatch.setenv("HOME", str(h))
    monkeypatch.setenv("USERPROFILE", str(h))
    return h


@pytest.fixture
def cwd(tmp_path):
    c = tmp_path / "work"
    (c / "src").mkdir(parents=True)
    return c


def posix(cwd, os_name="linux"):
    return Context(str(cwd), "/bin/zsh", os_name)


def pwsh(cwd):
    return Context(str(cwd), "C:\\Program Files\\PowerShell\\7\\pwsh.exe", "win32")


@pytest.mark.parametrize(
    "text,expected",
    [
        ("```bash\nls -la\n```", "ls -la"),
        ("```\ndu -sh *\n```", "du -sh *"),
        ("`ls`", "ls"),
        ("$ ls -la", "ls -la"),
        ("Command: `du -sh *`", "du -sh *"),
        ("", ""),
        ("ls\nThis lists files.", "ls"),
        ("PS> Get-ChildItem", "Get-ChildItem"),
    ],
)
def test_clean_command(text, expected):
    assert clean_command(text) == expected


@pytest.mark.parametrize("word,ext", [("python", "py"), ("pdfs", "pdf"), ("js", "js"), (".jpg", "jpg"), ("jpeg", "jpg"), ("JPG", "jpg"), ("logs", "log")])
def test_extension(word, ext):
    assert extension(word) == ext


def test_resolve_folder(home, cwd):
    h = str(home)
    assert resolve_folder("downloads", str(cwd), h) == "~/Downloads"
    assert resolve_folder("this folder", str(cwd), h) == "."
    assert resolve_folder("here", str(cwd), h) == "."
    assert resolve_folder("my desktop", str(cwd), h) == "~/Desktop"
    assert resolve_folder("Documents/old notes", str(cwd), h) == "~/Documents/old notes"
    assert resolve_folder("/tmp", str(cwd), h) == "/tmp"
    assert resolve_folder("src", str(cwd), h) == "src"
    assert resolve_folder("music", str(cwd), h) == "~/Music"


def test_posix_rules(home, cwd):
    c = posix(cwd)
    c.home = str(home)
    assert apply_rules("shift all jpg from downloads to pictures", c) == "mv ~/Downloads/*.jpg ~/Pictures/"
    assert apply_rules("find all python files in this directory", c) == "find . -name '*.py'"
    assert apply_rules("find all python files", c) == "find . -name '*.py'"
    assert apply_rules("create a folder named projects", c) == "mkdir -p projects"
    assert apply_rules("create a folder named old notes", c) == "mkdir -p 'old notes'"
    assert apply_rules("delete all log files from this folder", c) == "rm ./*.log"
    assert apply_rules("delete all log files from /tmp", c) == "rm /tmp/*.log"
    assert apply_rules("move all pdf files from my desktop to Documents/old notes", c) == "mv ~/Desktop/*.pdf ~/Documents/'old notes'/"
    assert apply_rules("copy all png files from downloads to desktop", c) == "cp ~/Downloads/*.png ~/Desktop/"
    assert apply_rules("list all files in downloads", c) == "ls -la ~/Downloads"
    assert apply_rules("show disk usage", c) == "df -h"
    assert apply_rules("show running processes", c) == "ps aux"
    assert apply_rules("how much memory is free", c) == "free -h"
    assert apply_rules("how much memory is free?", posix(cwd, "darwin")) == "top -l 1 -s 0 | grep PhysMem"
    assert apply_rules("tell me a joke", c) is None


def test_powershell_rules(home, cwd):
    c = pwsh(cwd)
    c.home = str(home)
    assert apply_rules("shift all jpg from downloads to pictures", c) == 'Move-Item -Path "$HOME\\Downloads\\*.jpg" -Destination "$HOME\\Pictures"'
    assert apply_rules("find all python files here", c) == "Get-ChildItem -Path '.' -Recurse -Filter *.py"
    assert apply_rules("create a folder named old notes", c) == "New-Item -ItemType Directory -Path 'old notes'"
    assert apply_rules("delete all tmp files in this folder", c) == "Remove-Item -Path '.\\*.tmp'"
    assert apply_rules("show disk usage", c) == "Get-PSDrive -PSProvider FileSystem"


class FakeEngine:
    def __init__(self, ready=True, reply="", status=""):
        self.is_ready = ready
        self.reply = reply
        self.status = status
        self.prompts = []

    def chat(self, system, user, max_tokens=160):
        self.prompts.append((system, user))
        return self.reply


def test_model_answer_is_cleaned(cwd):
    engine = FakeEngine(reply="```bash\nfind . -type f -size +100M\n```\nThis finds big files.")
    parser = CommandParser(engine)
    assert parser.translate("show me files bigger than 100 MB", cwd=str(cwd), shell="/bin/zsh", os_name="darwin") == "find . -type f -size +100M"
    system, user = engine.prompts[0]
    assert "macOS" in system and str(cwd) in system and "zsh" in system


def test_model_prompt_names_powershell(cwd):
    engine = FakeEngine(reply="Get-ChildItem")
    CommandParser(engine).translate("list files", cwd=str(cwd), shell="C:\\Windows\\System32\\WindowsPowerShell\\v1.0\\powershell.exe", os_name="win32")
    system, _ = engine.prompts[0]
    assert "PowerShell" in system and "Windows" in system


def test_fixed_phrases_do_not_depend_on_the_model(cwd):
    engine = FakeEngine(reply="find .py")
    parser = CommandParser(engine)
    assert parser.translate("find all python files here", cwd=str(cwd), shell="/bin/bash", os_name="linux") == "find . -name '*.py'"
    assert engine.prompts == []
    assert parser.translate("find files bigger than 100 MB", cwd=str(cwd), shell="/bin/bash", os_name="linux") == "find .py"
    assert len(engine.prompts) == 1


def test_empty_model_answer_is_an_error(cwd):
    parser = CommandParser(FakeEngine(reply=""))
    with pytest.raises(TranslationError) as info:
        parser.translate("tell me a joke", cwd=str(cwd), shell="/bin/bash", os_name="linux")
    assert "could not turn that into a command" in str(info.value)


def test_prompt_discourages_recursive_deletion(cwd):
    engine = FakeEngine(reply="rm a.log")
    CommandParser(engine).translate("remove the old log", cwd=str(cwd), shell="/bin/zsh", os_name="darwin")
    system, _ = engine.prompts[0]
    assert "rm -rf" in system and "unless the request clearly asks" in system


def test_without_model_unknown_request_is_an_error(cwd):
    parser = CommandParser(FakeEngine(ready=False, status="No AI model has been set up yet."))
    with pytest.raises(TranslationError) as info:
        parser.translate("what did I just do?", cwd=str(cwd), shell="/bin/bash", os_name="linux")
    assert "No AI model" in str(info.value)
    assert parser.translate("find all python files here", cwd=str(cwd), shell="/bin/bash", os_name="linux") == "find . -name '*.py'"


def test_blank_request_is_an_error(cwd):
    with pytest.raises(TranslationError):
        CommandParser(FakeEngine(ready=False)).translate("   ", cwd=str(cwd))
