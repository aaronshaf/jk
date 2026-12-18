// Command jk is a fast, API-driven Jenkins CLI.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/aaronshaf/jk/internal/cli"
)

var exitFunc = os.Exit

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.Execute(ctx, os.Args[1:], &cli.Env{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr})
	stop()
	exitFunc(code)
}
