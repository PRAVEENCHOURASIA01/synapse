import os
import re
import shlex
import sys


class TranslationError(Exception):
    pass


LANGUAGE_EXTENSIONS = {
    "python": "py",
    "javascript": "js",
    "typescript": "ts",
    "text": "txt",
    "markdown": "md",
    "jpeg": "jpg",
    "golang": "go",
    "rust": "rs",
    "ruby": "rb",
    "shell": "sh",
    "word": "docx",
    "excel": "xlsx",
    "powerpoint": "pptx",
    "log": "log",
}

EXTENSIONS_ENDING_IN_S = {"js", "ts", "cs", "rs", "mjs", "cjs", "sass", "less", "xls", "pps", "ods", "eps", "ics", "fs", "vbs", "ps", "dts"}

HERE_WORDS = {
    "here", "this folder", "this directory", "this dir", "current folder", "current directory",
    "the current folder", "the current directory", ".", "this location",
}

HOME_WORDS = {"home", "home folder", "home directory", "my home folder", "~"}

KNOWN_FOLDERS = {
    "downloads": "Downloads",
    "download": "Downloads",
    "desktop": "Desktop",
    "documents": "Documents",
    "document": "Documents",
    "docs": "Documents",
    "pictures": "Pictures",
    "picture": "Pictures",
    "photos": "Pictures",
    "music": "Music",
    "videos": "Videos",
    "movies": "Movies",
}

FILES_WORD = r"(?:\s+files?)?"
EXT = r"\.?([A-Za-z0-9]+)"


def extension(word):
    w = word.lower().lstrip(".")
    if w in LANGUAGE_EXTENSIONS:
        return LANGUAGE_EXTENSIONS[w]
    if w in EXTENSIONS_ENDING_IN_S:
        return w
    if w.endswith("s") and len(w) > 2:
        singular = w[:-1]
        return LANGUAGE_EXTENSIONS.get(singular, singular)
    return w


def match_child(base, name):
    try:
        entries = os.listdir(base)
    except OSError:
        return None
    if name in entries:
        return name
    lowered = name.lower()
    for entry in entries:
        if entry.lower() == lowered:
            return entry
    return None


def find_existing(base, relative):
    parts = [p for p in re.split(r"[\\/]+", relative) if p]
    if not parts:
        return None
    current = base
    found = []
    for part in parts:
        child = match_child(current, part)
        if child is None:
            return None
        found.append(child)
        current = os.path.join(current, child)
    if not os.path.isdir(current):
        return None
    return found


def resolve_folder(text, cwd, home):
    t = text.strip().strip("'\"").rstrip("/\\").strip()
    low = t.lower()
    for prefix in ("my ", "the "):
        if low.startswith(prefix) and low not in HERE_WORDS:
            t = t[len(prefix):]
            low = low[len(prefix):]
    for suffix in (" folder", " directory", " dir"):
        if low.endswith(suffix) and low not in HERE_WORDS:
            t = t[: -len(suffix)]
            low = low[: -len(suffix)]
    if low in HERE_WORDS or low == "":
        return "."
    if low in HOME_WORDS:
        return "~"
    if t.startswith("~") or t.startswith("/") or re.match(r"^[A-Za-z]:[\\/]", t) or t.startswith("\\\\"):
        return t
    found = find_existing(cwd, t)
    if found:
        return "/".join(found)
    found = find_existing(home, t)
    if found:
        return "~/" + "/".join(found)
    if low in KNOWN_FOLDERS:
        return "~/" + KNOWN_FOLDERS[low]
    return t


def quote_parts(path):
    return "/".join(shlex.quote(part) if part else part for part in path.split("/"))


def posix_path(path):
    if path == "~":
        return "~"
    if path.startswith("~/"):
        rest = path[2:]
        return "~/" + quote_parts(rest) if rest else "~"
    return quote_parts(path)


def posix_glob(path, ext):
    base = posix_path(path)
    return base + "/*." + ext


def ps_path(path):
    if path == "~" or path.startswith("~/") or path.startswith("~\\"):
        rest = path[1:].lstrip("/\\").replace("/", "\\")
        escaped = rest.replace("`", "``").replace('"', '`"').replace("$", "`$")
        return '"$HOME' + ("\\" + escaped if escaped else "") + '"'
    return "'" + path.replace("/", "\\").replace("'", "''") + "'"


def ps_glob(path, ext):
    quoted = ps_path(path)
    return quoted[:-1] + "\\*." + ext + quoted[-1]


def is_powershell(shell):
    name = (shell or "").lower()
    return "pwsh" in name or "powershell" in name


class Rule:
    def __init__(self, pattern, posix, powershell):
        self.pattern = re.compile(pattern, re.IGNORECASE)
        self.posix = posix
        self.powershell = powershell


def free_memory_command(os_name):
    if os_name.startswith("darwin") or os_name == "macos":
        return "top -l 1 -s 0 | grep PhysMem"
    return "free -h"


RULES = [
    Rule(
        r"^(?:please\s+)?(?:move|shift|transfer)\s+all\s+(?:the\s+)?" + EXT + FILES_WORD + r"\s+from\s+(.+?)\s+(?:in)?to\s+(.+?)\s*$",
        lambda m, c: "mv " + posix_glob(c.folder(m.group(2)), extension(m.group(1))) + " " + posix_path(c.folder(m.group(3))) + "/",
        lambda m, c: "Move-Item -Path " + ps_glob(c.folder(m.group(2)), extension(m.group(1))) + " -Destination " + ps_path(c.folder(m.group(3))),
    ),
    Rule(
        r"^(?:please\s+)?copy\s+all\s+(?:the\s+)?" + EXT + FILES_WORD + r"\s+from\s+(.+?)\s+(?:in)?to\s+(.+?)\s*$",
        lambda m, c: "cp " + posix_glob(c.folder(m.group(2)), extension(m.group(1))) + " " + posix_path(c.folder(m.group(3))) + "/",
        lambda m, c: "Copy-Item -Path " + ps_glob(c.folder(m.group(2)), extension(m.group(1))) + " -Destination " + ps_path(c.folder(m.group(3))),
    ),
    Rule(
        r"^(?:please\s+)?(?:delete|remove)\s+all\s+(?:the\s+)?" + EXT + FILES_WORD + r"\s+(?:in|from|inside)\s+(.+?)\s*$",
        lambda m, c: "rm " + posix_glob(c.folder(m.group(2)), extension(m.group(1))),
        lambda m, c: "Remove-Item -Path " + ps_glob(c.folder(m.group(2)), extension(m.group(1))),
    ),
    Rule(
        r"^(?:please\s+)?(?:list|show(?:\s+me)?)\s+(?:all\s+)?(?:the\s+)?files?\s+(?:in|inside)\s+(.+?)\s*$",
        lambda m, c: "ls -la " + posix_path(c.folder(m.group(1))),
        lambda m, c: "Get-ChildItem -Force " + ps_path(c.folder(m.group(1))),
    ),
    Rule(
        r"^(?:please\s+)?find\s+all\s+(?:the\s+)?" + EXT + r"\s+files?(?:\s+(?:in\s+here|here)|\s+(?:in|inside|under)\s+(.+?))?\s*$",
        lambda m, c: "find " + posix_path(c.folder(m.group(2) or "here")) + " -name " + shlex.quote("*." + extension(m.group(1))),
        lambda m, c: "Get-ChildItem -Path " + ps_path(c.folder(m.group(2) or "here")) + " -Recurse -Filter *." + extension(m.group(1)),
    ),
    Rule(
        r"^(?:please\s+)?(?:create|make)\s+(?:a\s+|new\s+|a\s+new\s+)?(?:directory|folder)\s+(?:named\s+|called\s+)?(.+?)\s*$",
        lambda m, c: "mkdir -p " + shlex.quote(m.group(1).strip().strip("'\"")),
        lambda m, c: "New-Item -ItemType Directory -Path " + ps_path(m.group(1).strip().strip("'\"")),
    ),
    Rule(
        r"^(?:please\s+)?(?:show|check)(?:\s+me)?\s+(?:the\s+)?(?:disk\s+(?:usage|space)|free\s+(?:disk\s+)?space|storage)\s*$",
        lambda m, c: "df -h",
        lambda m, c: "Get-PSDrive -PSProvider FileSystem",
    ),
    Rule(
        r"^(?:please\s+)?(?:show|list)(?:\s+me)?\s+(?:all\s+)?(?:the\s+)?(?:running\s+)?process(?:es)?\s*$",
        lambda m, c: "ps aux",
        lambda m, c: "Get-Process",
    ),
    Rule(
        r"^(?:how\s+much\s+)?(?:memory|ram)(?:\s+is)?\s+(?:free|available|left)\??$",
        lambda m, c: free_memory_command(c.os_name),
        lambda m, c: "Get-CimInstance Win32_OperatingSystem | Select-Object FreePhysicalMemory,TotalVisibleMemorySize",
    ),
]


class Context:
    def __init__(self, cwd, shell, os_name):
        self.cwd = cwd or os.getcwd()
        self.shell = shell or ""
        self.os_name = (os_name or sys.platform).lower()
        self.home = os.path.expanduser("~")

    def folder(self, text):
        return resolve_folder(text, self.cwd, self.home)


def apply_rules(text, context):
    request = text.strip().rstrip(".!?")
    for rule in RULES:
        match = rule.pattern.search(request)
        if match:
            build = rule.powershell if is_powershell(context.shell) else rule.posix
            return build(match, context)
    return None


def clean_command(text):
    t = (text or "").strip()
    fence = re.search(r"```[A-Za-z0-9_+-]*\s*\n?(.*?)```", t, re.DOTALL)
    if fence:
        t = fence.group(1)
    elif t.startswith("```"):
        t = re.sub(r"^```[A-Za-z0-9_+-]*", "", t)
    lines = [line.strip() for line in t.splitlines() if line.strip()]
    if not lines:
        return ""
    line = lines[0]
    if len(line) >= 2 and line[0] == "`" and line[-1] == "`":
        line = line.strip("`").strip()
    for prefix in ("$ ", "> ", "PS> ", "# ", "% "):
        if line.startswith(prefix):
            line = line[len(prefix):].strip()
    if re.match(r"^(command|shell command|answer)\s*:", line, re.IGNORECASE):
        line = line.split(":", 1)[1].strip().strip("`").strip()
    return "".join(ch for ch in line if ch == "\t" or ord(ch) >= 32).strip()


def system_prompt(context):
    if context.os_name.startswith("darwin"):
        os_label = "macOS"
    elif context.os_name.startswith("win"):
        os_label = "Windows"
    else:
        os_label = "Linux"
    shell = os.path.basename(context.shell) if context.shell else ("PowerShell" if os_label == "Windows" else "sh")
    if is_powershell(context.shell):
        shell = "PowerShell"
    return (
        "You turn a request written in plain English into exactly one " + shell + " command for " + os_label + ". "
        "The current folder is " + context.cwd + ". "
        "Reply with the command only, on a single line, with no explanation, no quotes around it and no markdown. "
        "Only use tools that come with " + os_label + " by default unless the request names another tool. "
        "Do not use sudo unless the request asks for administrator rights. "
        "Never delete folders or use recursive deletion such as rm -r, rm -rf or Remove-Item -Recurse "
        "unless the request clearly asks for it."
    )


class CommandParser:
    def __init__(self, engine):
        self.engine = engine

    def translate(self, text, cwd="", shell="", os_name=""):
        context = Context(cwd, shell, os_name)
        if not text.strip():
            raise TranslationError("Type what you want to do in plain English.")
        command = apply_rules(text, context)
        if command:
            return command
        if self.engine is not None and self.engine.is_ready:
            command = clean_command(self.engine.chat(system_prompt(context), text.strip(), max_tokens=160))
            if command:
                return command
            raise TranslationError("The AI could not turn that into a command. Try saying it another way.")
        reason = ""
        if self.engine is not None and self.engine.status:
            reason = " (" + self.engine.status.rstrip(".") + ")"
        raise TranslationError(
            "No AI model is loaded" + reason + ", so Synapse only understands a few fixed phrases such as "
            "'find all python files here' or 'move all jpg files from downloads to pictures'."
        )
