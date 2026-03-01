#!/usr/bin/env bash
# Synapse install script — Mac and Linux
# Usage: bash scripts/install.sh

set -euo pipefail

CYAN='\033[0;36m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
RED='\033[0;31m'
NC='\033[0m'

VENV_DIR="$HOME/.synapse/venv"

print_header() {
  echo -e "${CYAN}"
  cat << 'EOF'
███████╗██╗   ██╗███╗   ██╗ █████╗ ██████╗ ███████╗███████╗
██╔════╝╚██╗ ██╔╝████╗  ██║██╔══██╗██╔══██╗██╔════╝██╔════╝
███████╗ ╚████╔╝ ██╔██╗ ██║███████║██████╔╝███████╗█████╗
╚════██║  ╚██╔╝  ██║╚██╗██║██╔══██║██╔═══╝ ╚════██║██╔══╝
███████║   ██║   ██║ ╚████║██║  ██║██║     ███████║███████╗
╚══════╝   ╚═╝   ╚═╝  ╚═══╝╚═╝  ╚═╝╚═╝     ╚══════╝╚══════╝
EOF
  echo -e "${NC}"
  echo -e "${CYAN}  Synapse Installer${NC}"
  echo -e "${CYAN}  ─────────────────────────────────────────${NC}"
  echo ""
}

check_go_version() {
  if ! command -v go &> /dev/null; then
    echo -e "  ${RED}✗${NC} Go not found — install from https://go.dev/dl/"
    exit 1
  fi

  go_version=$(go version | awk '{print $3}' | sed 's/go//')
  major=$(echo "$go_version" | cut -d. -f1)
  minor=$(echo "$go_version" | cut -d. -f2)

  if [ "$major" -lt 1 ] || { [ "$major" -eq 1 ] && [ "$minor" -lt 21 ]; }; then
    echo -e "  ${RED}✗${NC} Go $go_version found, but 1.21+ is required"
    exit 1
  fi
  echo -e "  ${GREEN}✓${NC} Go $go_version"
}

# Prints the python binary name to stdout. All status output goes to stderr.
find_python() {
  local python_cmd=""
  for cmd in python3 python3.12 python3.11 python3.10; do
    if command -v "$cmd" &> /dev/null; then
      python_cmd="$cmd"
      break
    fi
  done

  if [ -z "$python_cmd" ]; then
    echo -e "  ${RED}✗${NC} Python 3.10+ not found — install from https://python.org" >&2
    exit 1
  fi

  py_version=$($python_cmd --version 2>&1 | awk '{print $2}')
  echo -e "  ${GREEN}✓${NC} Python $py_version ($python_cmd)" >&2
  echo "$python_cmd"
}

setup_venv() {
  local python_cmd="$1"

  # Check python3-venv is available (Ubuntu sometimes needs it separately).
  if ! "$python_cmd" -m venv --help &> /dev/null; then
    echo -e "  ${RED}✗${NC} python3-venv not found. Run: sudo apt install python3-venv"
    exit 1
  fi

  if [ ! -d "$VENV_DIR" ]; then
    echo -e "  Creating virtualenv at ${CYAN}$VENV_DIR${NC}..."
    "$python_cmd" -m venv "$VENV_DIR"
  else
    echo -e "  ${GREEN}✓${NC} Virtualenv already exists at $VENV_DIR"
  fi

  # Upgrade pip inside the venv silently.
  "$VENV_DIR/bin/pip" install --quiet --upgrade pip
  echo -e "  ${GREEN}✓${NC} Virtualenv ready"
}

print_header

echo -e "${CYAN}  Checking prerequisites...${NC}"
echo ""
check_go_version
python_cmd=$(find_python)
echo ""

# ── Build the Go binary ──────────────────────────────────────────────────────
echo -e "${CYAN}  Building Synapse (Go)...${NC}"
go mod tidy
go build -o synapse .
echo -e "  ${GREEN}✓${NC} Built ./synapse"
echo ""

# ── Set up Python virtualenv ──────────────────────────────────────────────────
echo -e "${CYAN}  Setting up Python environment...${NC}"
mkdir -p "$HOME/.synapse"
setup_venv "$python_cmd"
echo ""

# ── Install Python dependencies into venv ─────────────────────────────────────
echo -e "${CYAN}  Installing Python dependencies...${NC}"
"$VENV_DIR/bin/pip" install --quiet -r python-ai/requirements.txt
echo -e "  ${GREEN}✓${NC} Python dependencies installed"
echo ""

# ── Write a wrapper so the Go binary always finds the right Python ─────────────
# Synapse's Go code looks for SYNAPSE_PYTHON_PATH in the environment,
# falling back to searching PATH. We bake the venv path into a small
# env file that the synapse binary reads on startup.
SYNAPSE_ENV_FILE="$HOME/.synapse/env"
echo "SYNAPSE_PYTHON_PATH=$VENV_DIR/bin/python3" > "$SYNAPSE_ENV_FILE"
echo -e "  ${GREEN}✓${NC} Wrote venv path to ~/.synapse/env"
echo ""

# ── Create models directory ───────────────────────────────────────────────────
mkdir -p "$HOME/.synapse/models"
echo -e "  ${GREEN}✓${NC} Created ~/.synapse/models"
echo ""

# ── Detect RAM and print model info ───────────────────────────────────────────
RAM_GB=$(bash scripts/detect_ram.sh 2>/dev/null || echo "0")
echo -e "${CYAN}  System RAM: ${RAM_GB}GB${NC}"
echo ""

if [ "$RAM_GB" -ge 16 ] 2>/dev/null; then
  echo -e "  ${YELLOW}Recommended models for your system:${NC}"
  echo "    • Llama 3.1 8B  (Meta-Llama-3.1-8B-Instruct-Q4_K_M.gguf)"
  echo "    • Qwen 2.5 14B  (Qwen2.5-14B-Instruct-Q4_K_M.gguf)"
else
  echo -e "  ${YELLOW}Recommended models for your system (8GB RAM):${NC}"
  echo "    • Llama 3.2 3B  (Llama-3.2-3B-Instruct-Q4_K_M.gguf)"
  echo "    • Gemma 3 4B    (gemma-3-4b-it-Q4_K_M.gguf)"
  echo "    • Phi-3.5 Mini  (Phi-3.5-mini-instruct-Q4_K_M.gguf)"
fi
echo ""
echo -e "  Models are downloaded automatically during onboarding."
echo ""

# ── Done ─────────────────────────────────────────────────────────────────────
echo -e "${GREEN}  ✓ Synapse is ready!${NC}"
echo ""
echo "  Run it with:  ./synapse"
echo ""