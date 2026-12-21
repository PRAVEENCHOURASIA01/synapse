```
███████╗██╗   ██╗███╗   ██╗ █████╗ ██████╗ ███████╗███████╗
██╔════╝╚██╗ ██╔╝████╗  ██║██╔══██╗██╔══██╗██╔════╝██╔════╝
███████╗ ╚████╔╝ ██╔██╗ ██║███████║██████╔╝███████╗█████╗
╚════██║  ╚██╔╝  ██║╚██╗██║██╔══██║██╔═══╝ ╚════██║██╔══╝
███████║   ██║   ██║ ╚████║██║  ██║██║     ███████║███████╗
╚══════╝   ╚═╝   ╚═╝  ╚═══╝╚═╝  ╚═╝╚═╝     ╚══════╝╚══════╝

Terminal workspace. AI-enhanced. Open source.
```

**Synapse is a terminal with an optional AI assistant that runs entirely on your own computer.** You type commands as you would in any terminal. If you turn the AI on, you can also type what you want in plain English, such as `find all python files here`, and Synapse suggests the command. Nothing runs until you say yes, and nothing you type is sent to the internet.

<img width="3040" height="1579" alt="Synapse running in a terminal" src="https://github.com/user-attachments/assets/30b97a18-063a-41f0-9ae0-5f9ab381cefa" />

---

## Install

### macOS and Linux

Open the **Terminal** app, paste this line and press Enter:

```bash
curl -fsSL https://raw.githubusercontent.com/PRAVEENCHOURASIA01/synapse/main/scripts/install.sh | sh
```

It downloads Synapse, checks the download is complete, puts it in `~/.local/bin` and adds that folder to your PATH. Then **open a new terminal window** and type:

```bash
synapse
```

### Windows

Open **PowerShell** (press the Windows key, type `PowerShell`, press Enter), paste this line and press Enter:

```powershell
powershell -ExecutionPolicy Bypass -c "irm https://raw.githubusercontent.com/PRAVEENCHOURASIA01/synapse/main/scripts/install.ps1 | iex"
```

It installs Synapse into `%LOCALAPPDATA%\Programs\Synapse` and adds it to your PATH. Then **open a new PowerShell or Terminal window** and type `synapse`.

### What you need

- **macOS 13 (Ventura) or newer** on Apple Silicon or Intel, **Linux** on 64-bit Intel/AMD or ARM, or **Windows 10 or 11** (64-bit).
- For the optional AI only:
  - **Python 3.10 or newer**. Get it from [python.org](https://www.python.org/downloads/) (on Windows, tick "Add python.exe to PATH" in the installer). On Ubuntu or Debian: `sudo apt install python3 python3-venv`.
  - **3 to 10 GB of free disk space** for the AI model, and ideally **8 GB of memory or more** (16 GB for the larger models).
  - On Intel or AMD computers, a processor with **AVX2**, which nearly every computer made since 2015 has.

---

## First start

The first time you run `synapse` it asks two things:

1. **What to call you.**
2. **Whether to set up the AI.** Press `n` to skip it; you can set it up later with `synapse --setup`. Press `y` to choose a model. Synapse suggests models that fit your computer's memory:

   | Your memory | Suggested models (download size) |
   |---|---|
   | Less than 16 GB | Llama 3.2 3B (2.0 GB, recommended), Gemma 3 4B (2.5 GB), Phi-3.5 Mini (2.4 GB) |
   | 16 GB or more | Llama 3.1 8B (4.9 GB, recommended), Qwen 2.5 14B (9.0 GB), Llama 3.2 3B (2.0 GB) |

   Synapse then downloads the model and installs the AI engine at the same time, showing progress, speed and time left. If you quit or lose your connection, run `synapse --setup` again and the download continues where it stopped. Every model is checked after downloading, so a damaged download is never used.

---

## Using Synapse

Type a command and press Enter, just like in any terminal. On macOS and Linux your usual shell runs the commands (zsh, bash, fish or sh); on Windows it is PowerShell.

| Key | What it does |
|---|---|
| `Enter` | Run what you typed |
| `Ctrl+C` | Stop the running command, or clear what you typed |
| `PgUp` / `PgDn` | Scroll the output a page at a time |
| `↑` / `↓`, `Ctrl+O` / `Ctrl+P` | Scroll the output a line, or five lines, at a time |
| `Ctrl+Q` | Quit Synapse |

- `cd` works as you would expect, and the current folder is shown at the bottom.
- `clear` (or `cls`) clears the screen.
- Programs that need the whole screen, such as `vim`, `nano`, `less`, `top`, `ssh` or `sudo`, get the full terminal while they run. When they finish you are back in Synapse.

---

## The AI assistant

| Type this | What happens |
|---|---|
| `open my ai` | Starts the AI. The bottom bar shows "AI loading…" and then "AI on". The first start can take a minute. |
| `close my ai` | Stops the AI and frees its memory. |

With the AI on, type what you want in plain English:

```
find all python files here
move all jpg files from downloads to pictures
find files bigger than 100 MB
```

Synapse shows the command it suggests. **Nothing runs until you confirm:**

- type `y` and press Enter to run it,
- type `e` to put it in the input box so you can change it first,
- type `n` or press `Esc` to cancel.

If a suggested command deletes or overwrites files, Synapse shows a warning above it. The AI can get things wrong, so always read the command before you type `y`.

Everything happens on your computer. The internet is only used once, during setup, to download the model and the AI engine.

If the AI is not set up and you type plain English, Synapse tells you how to turn it on.

---

## Settings and files

Synapse keeps everything in one folder in your home folder: `~/.synapse` on macOS and Linux, `%USERPROFILE%\.synapse` on Windows.

| Path | What it is |
|---|---|
| `config.json` | Your settings. If it ever gets damaged, Synapse keeps a copy and asks its setup questions again. |
| `models/` | Downloaded AI models |
| `venv/` | The AI engine (a private Python environment, separate from your own Python) |
| `logs/setup.log`, `logs/engine.log` | Details for when something goes wrong |

Useful commands:

```bash
synapse --setup     # run the setup again, for example to turn the AI on or choose another model
synapse --version   # show the version
synapse --help      # show the options
```

---

## Troubleshooting

**`synapse: command not found` after installing.** Open a new terminal window so it picks up the new PATH. You can also start it directly: `~/.local/bin/synapse` (macOS, Linux) or `%LOCALAPPDATA%\Programs\Synapse\synapse.exe` (Windows).

**Setup says Python is missing or too old.** Install Python 3.10 or newer (see [What you need](#what-you-need)), then run `synapse --setup`.

**The model download stopped.** Run `synapse --setup` and pick the same model; it continues from where it stopped.

**The AI engine could not be installed.** The message says why, and the full details are in `~/.synapse/logs/setup.log`. On Intel Macs and Windows on ARM there is no ready-made AI engine, so setup has to build it, which needs developer tools (Xcode Command Line Tools on macOS: `xcode-select --install`; Visual Studio Build Tools with C++ and CMake on Windows).

**Setup says the AI engine does not run on this computer's processor.** The ready-made AI engine needs a processor with AVX2 on Intel and AMD computers. Press `s` to skip the AI; everything else in Synapse works without it.

**"The AI stopped".** Type `open my ai` to start it again. The reason is in `~/.synapse/logs/engine.log`.

**A command waits for you to type something** (a question or a password prompt from a program Synapse does not know). Synapse cannot pass your typing to it; press `Ctrl+C` and run that command in your usual terminal app.

**macOS says the app "cannot be opened because Apple cannot check it".** This only happens if you downloaded Synapse with a web browser. Use the install command above instead, or open System Settings → Privacy & Security and click "Open Anyway".

**Windows shows "Windows protected your PC".** Click "More info" and then "Run anyway". Synapse is not code-signed, because signing certificates cost money.

---

## Uninstall

macOS and Linux:

```bash
rm ~/.local/bin/synapse
rm -rf ~/.synapse
```

Windows (PowerShell):

```powershell
Remove-Item -Recurse "$env:LOCALAPPDATA\Programs\Synapse"
Remove-Item -Recurse "$env:USERPROFILE\.synapse"
```

The second line in each removes your settings, models and the AI engine. The installer also added Synapse's folder to your PATH, in your shell's startup file (for example `~/.zshrc`, under "# Added by the Synapse installer") or in your user PATH on Windows; you can remove that too.

---

## Not working yet

These are described in older notes about Synapse but do not work in this version:

- **Split panels** (splitting the screen into several terminals). There is no code for this yet.
- **Questions about your session**, such as "what did I just do?". The AI engine can answer these, but Synapse does not send them to it yet; they are treated as requests for a command.
- **Answering the AI's tips.** With the AI on, the AI panel sometimes shows a tip such as "You've deleted many files. Want a quick summary of what was removed this session?". There is no way to answer these yet. Typing `yes` runs the `yes` program instead; press `Ctrl+C` to stop it.
- **Shell state between commands.** Each command runs on its own, so `export`, `alias` and shell variables set in one command are gone in the next. `cd` is the exception.
- **Commands that ask questions while running**, unless they are full-screen programs (see [Troubleshooting](#troubleshooting)).

---

## For developers

Synapse is a Go program (the terminal and its screen, built with [Bubble Tea](https://github.com/charmbracelet/bubbletea)) plus a small Python program for the AI ([llama-cpp-python](https://github.com/abetlen/llama-cpp-python)). The Python files are built into the Go program, which unpacks them into `~/.synapse/engine/` and talks to them with JSON lines over stdin and stdout.

### Build and run from source

You need [Go](https://go.dev/dl/) (the version in `go.mod` or newer).

```bash
git clone https://github.com/PRAVEENCHOURASIA01/synapse.git
cd synapse
go build -o synapse .
./synapse
```

To build and install it into `~/.local/bin` in one step: `sh scripts/install.sh --from-source`.

### Tests

```bash
go test ./...
python3 -m pip install pytest
python3 -m pytest python-ai/tests
```

- `go test ./...` includes a test that starts the real program in a pseudo-terminal with bash, zsh, sh and fish (when installed) and uses it like a person would. `go test -short ./...` skips it.
- `SYNAPSE_TEST_INSTALL=1 go test -run TestInstallEngineForReal -v ./onboarding` installs the real AI engine into a temporary folder, downloads a 1 MB test model and asks it questions.

GitHub Actions runs all of this on Linux, macOS and Windows for every push (see `.github/workflows/ci.yml`).

### Project structure

```
synapse/
├── main.go             starts Synapse; handles --setup, --version and --help
├── terminal/           finds the shell, runs commands, hands full-screen programs the terminal
├── ui/                 the screen: the main workspace, setup screens, plain-English detection
├── ai/                 starts the Python AI engine and talks to it; finds Python
├── onboarding/         setup steps: model download (resumable, checked) and AI engine install
├── config/             settings file, model list, memory detection
├── python-ai/          the AI engine: model loading, plain English to commands, session memory
└── scripts/
    ├── install.sh          installer for macOS and Linux
    ├── install.ps1         installer for Windows
    └── build-release.sh    builds the release archives
```

### Making a release

Push a version tag:

```bash
git tag v0.1.0
git push origin v0.1.0
```

`.github/workflows/release.yml` then builds Synapse for macOS, Linux and Windows (Intel/AMD and ARM), tries both installers on all three systems, and publishes a GitHub release with the archives and a `checksums.txt` file. The install commands above always fetch the newest release.

### Ground rules

- The AI never runs a command without the person confirming it.
- Every error is shown to the person with what to do next; nothing fails silently.

---

## License

MIT License. See [LICENSE](LICENSE).
