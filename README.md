<h1 align="center">✦ Synapse</h1>

<p align="center"><b>The terminal that understands you. With an AI that never leaves your computer.</b></p>

<p align="center">
  <a href="https://praveenchourasia01.github.io/synapse/"><b>Watch the film</b></a> ·
  <a href="#install">Install</a> ·
  <a href="#connect-your-ai-model">Connect your model</a>
</p>

<p align="center">
  <a href="https://praveenchourasia01.github.io/synapse/"><img src="docs/poster.jpg" alt="Synapse finding what takes up space in a folder" width="820"></a>
</p>

Synapse is a terminal you can talk to. Type a command and it runs, as in any terminal. Type what you want in plain words and the AI model **already on your computer** works it out: it suggests a command, you press Enter, it reads the result and tells you the answer.

```
~/Downloads
✦ what is the biggest file here?

  ▌ du -ah . | sort -rh | head -n 5
  enter run   e edit   a run all steps   esc cancel
```

- **Offline.** It talks to Ollama, LM Studio, llama.cpp, Jan or vLLM on your own machine. No account, no key, no tracking.
- **Nothing runs until you say so.** Commands that delete, overwrite or use `sudo` come with a warning, and Enter cancels them.
- **It finishes the job.** It sees what a command printed, so it can take the next step, correct itself, or simply answer.
- **It is still your terminal.** Your own zsh, bash or fish runs underneath, with your aliases and settings. `vim`, `ssh` and `sudo` work normally.

## Install

**macOS and Linux**

```bash
curl -fsSL https://raw.githubusercontent.com/PRAVEENCHOURASIA01/synapse/main/scripts/install.sh | sh
```

**Windows** (PowerShell)

```powershell
powershell -ExecutionPolicy Bypass -c "irm https://raw.githubusercontent.com/PRAVEENCHOURASIA01/synapse/main/scripts/install.ps1 | iex"
```

**With Go**: `go install github.com/PRAVEENCHOURASIA01/synapse@latest`

Then open a new terminal window and type `synapse`.

## Connect your AI model

If you already run a model, there is nothing to set up. Synapse looks for these when it starts:

| App | Address |
|---|---|
| [Ollama](https://ollama.com) | `localhost:11434` (or `OLLAMA_HOST`) |
| [LM Studio](https://lmstudio.ai) | `localhost:1234` |
| [llama.cpp](https://github.com/ggml-org/llama.cpp) `llama-server` | `localhost:8080` |
| [Jan](https://jan.ai) | `localhost:1337` |
| [vLLM](https://github.com/vllm-project/vllm) | `localhost:8000` |

One model is used right away; with several, you choose. Anything else that speaks the Ollama or OpenAI API works with `/connect address`.

No model yet? Install [Ollama](https://ollama.com/download), then:

```bash
ollama pull llama3.2:3b
```

Bigger models give better answers. Synapse was developed with a 9B model on a 16 GB laptop.

## Use it

| Type | What happens |
|---|---|
| `git status` | Runs as a command |
| `find my big videos` | Goes to your AI. The `❯` turns into `✦` as you type, so you always know which it will be |
| `fix` | After a command fails: the AI finds out why and repairs it |
| `? ...` / `! ...` | Always ask the AI / always run as a command |
| `/model` | Choose another model |
| `/connect address` | Use an AI server at another address |
| `/new` | Start a new conversation |
| `/exit` | Close Synapse |

`↑` `↓` go through earlier lines, `→` accepts the gray suggestion, `Tab` finishes file and command names, `Ctrl+C` stops a command or an answer. `/help` shows all of this.

From any other shell, ask one thing and carry on:

```bash
synapse "what is using port 3000"
cat error.log | synapse "what went wrong here?"
```

## Good to know

- Read a command before you run it. Local models make mistakes, and the warnings catch common risks, not every one.
- What a command prints is sent to your model, and nowhere else. If you `/connect` to an address outside your network, Synapse says so clearly.
- On Windows, commands run in PowerShell. Folders carry over from one command to the next, but variables you set do not.
- Settings and history are in `~/.synapse`. To uninstall, delete that folder and `~/.local/bin/synapse` (on Windows, `%LOCALAPPDATA%\Programs\Synapse`).
- If your server needs a key, set `SYNAPSE_API_KEY`.

## Develop

```bash
git clone https://github.com/PRAVEENCHOURASIA01/synapse.git
cd synapse
go run .
go test ./...
```

```
ai/       finds local AI servers, talks to them, holds the instructions for the model
app/      the input line, telling requests from commands, warnings, the ask-run-read loop
shell/    runs commands in your own shell on a real terminal
config/   the settings file
docs/     the website
film/     the source of the film
scripts/  installers and release builds
```

Pushing a tag such as `v1.0.0` builds and publishes a release for macOS, Linux and Windows.

## License

[MIT](LICENSE)
