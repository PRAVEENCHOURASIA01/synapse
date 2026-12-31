// Synapse is a terminal that understands plain language, using an AI model
// that runs on your own computer.
package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/PRAVEENCHOURASIA01/synapse/app"
	"github.com/PRAVEENCHOURASIA01/synapse/config"
	"github.com/mattn/go-isatty"
)

var version = "dev"

const usage = `Synapse is a terminal that understands plain language, using an AI model
that runs on your own computer.

  synapse                          open Synapse
  synapse "what is using port 80"  ask one thing, then return to your shell
  cat log.txt | synapse "explain"  ask about some text

  --help, --version
`

func main() {
	args := os.Args[1:]
	if len(args) > 0 {
		switch args[0] {
		case "-h", "--help", "help":
			fmt.Print(usage)
			return
		case "-v", "--version", "version":
			fmt.Println("synapse " + version)
			return
		}
		if strings.HasPrefix(args[0], "-") {
			fail(fmt.Errorf("unknown option %s\n\n%s", args[0], usage))
		}
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "synapse: your settings could not be read, so Synapse is starting fresh:", err)
	}
	piped := ""
	if !isatty.IsTerminal(os.Stdin.Fd()) && !isatty.IsCygwinTerminal(os.Stdin.Fd()) {
		if len(args) == 0 {
			fail(fmt.Errorf("open Synapse in a terminal window, or ask something: synapse \"your question\""))
		}
		data, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
		if err != nil {
			fail(err)
		}
		piped = strings.TrimSpace(string(data))
		if piped == "" {
			piped = "(nothing)"
		}
	}
	a, err := app.New(cfg)
	if err != nil {
		fail(err)
	}
	if len(args) > 0 {
		err = a.Once(strings.Join(args, " "), piped)
	} else {
		err = a.Run()
	}
	a.Close()
	if err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "synapse:", err)
	os.Exit(1)
}
