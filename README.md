```
███████╗██╗   ██╗███╗   ██╗ █████╗ ██████╗ ███████╗███████╗
██╔════╝╚██╗ ██╔╝████╗  ██║██╔══██╗██╔══██╗██╔════╝██╔════╝
███████╗ ╚████╔╝ ██╔██╗ ██║███████║██████╔╝███████╗█████╗
╚════██║  ╚██╔╝  ██║╚██╗██║██╔══██║██╔═══╝ ╚════██║██╔══╝
███████║   ██║   ██║ ╚████║██║  ██║██║     ███████║███████╗
╚══════╝   ╚═╝   ╚═╝  ╚═══╝╚═╝  ╚═╝╚═╝     ╚══════╝╚══════╝

Terminal workspace. AI-enhanced. Open source.
```
```🚀 Current Mission: We are currently trying to optimize the terminal and fix the PTY errors.```

**Synapse is a cross-platform terminal workspace with optional local AI assistance.** It enhances your existing terminal — it does not replace it. AI runs entirely on your machine; no data ever leaves your system.

<img width="3040" height="1579" alt="Screenshot from 2026-03-02 03-53-53" src="https://github.com/user-attachments/assets/30b97a18-063a-41f0-9ae0-5f9ab381cefa" />

---

## Features

- **Terminal core** — wraps your existing shell (bash/zsh/fish). Your commands run exactly as they would in a normal terminal.
- **Multi-panel workspace** — split the terminal horizontally or vertically, tmux-style, without leaving Synapse.
- **Optional local AI** — toggle an AI assistant panel with `open my ai`. Uses llama-cpp-python with GGUF models.
- **Natural language commands** — type plain English (`shift all jpg from downloads to pictures`) and AI translates it to a shell command for your review before execution.
- **AI never auto-executes** — every suggested command requires explicit `y` confirmation.
- **Session awareness** — while AI is on, it tracks what you've done. Ask "what did I just do?" and get a summary.
- **Proactive suggestions** — AI notices patterns (many downloads, frequent deletes) and offers to help.

---

## Project Structure

```
synapse/
├── main.go              Entry point — loads config, starts the right TUI model
├── go.mod               Go module definition and dependencies
│
├── terminal/            Shell detection, command execution, cd handling
│   ├── shell.go         Detects the user's shell ($SHELL, fallback to bash)
│   └── executor.go      Runs commands, captures output, handles builtins
│
├── ui/                  All TUI code (Bubble Tea + Lip Gloss)
│   ├── app.go           Main workspace model — input, panel routing, AI integration
│   ├── panels.go        Panel layout, splitting, focus management
│   ├── welcome.go       ASCII logo and session header rendering
│   └── onboarding.go    First-launch onboarding TUI flow
│
├── ai/                  Go side of AI integration
│   ├── bridge.go        Spawns Python subprocess, sends/receives JSON over stdin/stdout
│   └── session.go       In-memory command history for the AI session
│
├── config/              Config file read/write, model suggestions, RAM detection
│   └── config.go
│
├── onboarding/          Onboarding state machine and config construction
│   └── onboarding.go
│
├── python-ai/           Complete Python AI engine (llama-cpp-python)
│   ├── main.py          Entry point — JSON line protocol loop
│   ├── engine.py        Model loading and inference via llama-cpp-python
│   ├── parser.py        Natural language → shell command (rules + AI fallback)
│   ├── memory.py        In-memory session command history
│   ├── suggestions.py   Proactive suggestion rules engine
│   └── requirements.txt Python dependencies
│
├── models/              GGUF model files go here (gitignored)
│   └── .gitkeep
│
└── scripts/             Helper scripts for setup and CI
    ├── install.sh       Full install: build Go binary + install Python deps
    └── detect_ram.sh    Cross-platform RAM detection (Linux + macOS)
```

---

## Prerequisites

- **Go 1.21+** — https://go.dev/dl/
- **Python 3.10+** (3.12 recommended) — https://python.org/downloads/
- macOS or Linux (Windows support planned for a future release)

---

## Installation

```bash
# 1. Clone the repository
git clone https://github.com/synapse-terminal/synapse.git
cd synapse

# 2. Run the install script
bash scripts/install.sh
```

The script will:
- Build the `synapse` Go binary
- Install Python dependencies (`llama-cpp-python`, `psutil`)
- Create `~/.synapse/models/` for model storage
- Print recommended GGUF models for your system's RAM

### Manual installation

```bash
# Build the Go binary
go mod tidy
go build -o synapse .

# Install Python dependencies
pip install -r python-ai/requirements.txt

# Create config directories
mkdir -p ~/.synapse/models
```

---

## Running Synapse

```bash
./synapse
```

On first launch, Synapse runs a short onboarding flow to set your name and optionally configure local AI.

---

## AI Features

### Enabling AI

```
open my ai
```

This starts the Python AI engine and opens the AI assistant panel.

### Disabling AI

```
close my ai
```

### Natural Language Commands

Type plain English and Synapse will translate it to a shell command:

```
shift all jpg from downloads to pictures
find all python files in this directory
create a folder named projects
delete all log files from /tmp
```

You will see a preview of the translated command and must confirm with `y` before it runs.

### Session Questions

While AI is active, ask about your session:

```
what did I just do?
summarize the last 10 commands
```

### Installing a Model

Download a compatible GGUF model from [Hugging Face](https://huggingface.co) and place it in `~/.synapse/models/`:

```bash
# Example: Llama 3.2 3B (good for 8GB RAM)
# Download llama-3.2-3b.gguf and place it at:
~/.synapse/models/llama-3.2-3b.gguf
```

Then update `~/.synapse/config.json`:

```json
{
  "ai_enabled": true,
  "ai_model": "llama-3.2-3b.gguf",
  "model_path": "~/.synapse/models/llama-3.2-3b.gguf"
}
```

**Recommended models by RAM:**

| RAM | Model | Notes |
|-----|-------|-------|
| 8GB | Llama 3.2 3B | Best balance of speed and quality |
| 8GB | Gemma 3 4B | Strong reasoning |
| 8GB | Phi-3.5 Mini | Lightweight, fast |
| 16GB+ | Llama 3.1 8B | High quality, recommended |
| 16GB+ | Qwen 2.5 14B | Excellent for complex tasks |

---

## Keyboard Shortcuts

| Key | Action |
|-----|--------|
| `Enter` | Execute command |
| `Ctrl+B` | Split panel horizontally |
| `Ctrl+V` | Split panel vertically |
| `Ctrl+O` | Cycle panel focus |
| `Ctrl+Q` | Quit Synapse |

---

## Configuration

Config file: `~/.synapse/config.json`

```json
{
  "user_name": "Alex",
  "ai_enabled": true,
  "ai_model": "llama-3.2-3b.gguf",
  "model_path": "~/.synapse/models/llama-3.2-3b.gguf",
  "onboarding_complete": true,
  "created_at": "2024-01-01T00:00:00Z"
}
```

To re-run onboarding, delete the config file:

```bash
rm ~/.synapse/config.json
```

---

## Contributing

Contributions are welcome! Synapse is designed to be simple for open-source contributors to navigate.

1. Fork the repository
2. Create a feature branch: `git checkout -b feature/my-feature`
3. Make your changes — keep files focused and well-commented
4. Run `go vet ./...` and `go build ./...` before submitting
5. Open a pull request with a clear description

### Project conventions

- Go files belong in the package that matches their responsibility
- Python files in `python-ai/` use type hints throughout
- No silent failures — every error must be surfaced to the user
- AI must never execute commands without explicit user confirmation

---

## License

MIT License. See [LICENSE](LICENSE) for details.

```
Copyright (c) 2026 Synapse Contributors
```
