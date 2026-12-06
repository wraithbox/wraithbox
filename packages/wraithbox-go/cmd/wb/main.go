// Command wb is the single Wraith Box entry point: wb [flags] <command> [args].
// `wb claude [claude args]` runs Claude Code in a sandbox. See docs/spec/S05-cli/S05-00-cli.md.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/agent/claude"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/cli"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/credcmd"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/projectcmd"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/setup"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/version"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/vmcmd"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	// DEMO SHORTCUT: keep INFO lines out of the recording.
	slog.SetLogLoggerLevel(slog.LevelWarn)
	inv, err := cli.Parse(args)
	if errors.Is(err, cli.ErrUsage) {
		fmt.Fprintf(os.Stderr, "wb: %v\n\n%s", err, cli.Help())
		return 2
	}
	switch {
	case inv.Globals.Version || (inv.Command != nil && inv.Command.Name == "version"):
		fmt.Println(version.String("wb"))
		return 0
	case inv.Globals.Help || inv.Command == nil || inv.Command.Name == "help":
		fmt.Print(cli.Help())
		return 0
	case inv.Command.Name == "setup":
		// Each refusal and its fix go to standard error from setup itself,
		// so the log shows only errors here.
		log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
		return setup.Run(context.Background(), setup.SystemEnv(log), inv.Args)
	case inv.Command.Name == "vm":
		log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
		return vmcmd.Run(context.Background(), vmcmd.SystemEnv(log), inv.Args)
	case inv.Command.Name == "project" || inv.Command.Name == "shell" || inv.Command.Name == "claude":
		return runInProject(inv)
	case inv.Command.Name == "cred":
		// Each refusal and its fix go to standard error from credcmd. The
		// log shows warnings, which include the access lines that stand
		// in for the audit record until wb-hostd writes it (I514).
		log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
		env := credcmd.SystemEnv(log)
		env.Agent = claude.New()
		return credcmd.Run(context.Background(), env, inv.Args)
	}
	fmt.Fprintf(os.Stderr, "wb %s: not implemented yet\n", inv.Command.Name)
	return 2
}

// runInProject runs a command that resolves its project from the
// directory of -C, or the current one: `wb project`, `wb shell` and
// `wb claude`.
func runInProject(inv cli.Invocation) int {
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	dir := inv.Globals.Dir
	if dir == "" {
		dir = "."
	}
	switch inv.Command.Name {
	case "shell":
		return projectcmd.RunShell(context.Background(), projectcmd.SystemEnv(log), dir, inv.Args)
	case "claude":
		g := inv.Globals
		flags := projectcmd.SessionFlags{Isolated: g.Isolated, Ephemeral: g.Ephemeral, Learn: g.Learn, Guest: g.Guest}
		return projectcmd.RunClaude(context.Background(), projectcmd.SystemEnv(log), dir, flags, inv.Args)
	}
	return projectcmd.Run(context.Background(), projectcmd.SystemEnv(log), dir, inv.Args)
}
