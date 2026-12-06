package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/bezmoradi/software-factory/cmd/server"
	"github.com/bezmoradi/software-factory/configs"
	"github.com/bezmoradi/software-factory/internal/adapters/access/actions"
	"github.com/bezmoradi/software-factory/internal/adapters/access/sshsign"
	"github.com/bezmoradi/software-factory/internal/adapters/loggers/slog"
	"github.com/bezmoradi/software-factory/internal/adapters/telemetry/otel"
	"github.com/bezmoradi/software-factory/internal/core/shared"
)

func main() {
	if actions.Askpassing() {
		if actions.Askpass(os.Stdout) != nil {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "action-run" {
		_ = actions.Run(os.Stderr)
		os.Exit(127)
	}
	if len(os.Args) > 1 && os.Args[1] == actions.AgentRole {
		_ = actions.Agent(sshsign.Keys{})
		os.Exit(1)
	}
	logger := slog.New()
	if len(os.Args) > 1 && (os.Args[1] == "mcp" || os.Args[1] == "sandbox-probe" || os.Args[1] == "store") {
		logger = slog.New("/dev/stderr")
	}
	if err := run(os.Args[1:], logger); err != nil {
		logger.Fatal(err)
	}
}

func run(args []string, logger shared.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	role := ""
	if len(args) > 0 {
		role = args[0]
	}
	switch role {
	case "", "egress", "install-agents", "store":
		configs.LoadEnv()
	}
	if err := server.ApplyUmask(os.Getenv); err != nil {
		return err
	}
	server.ApplyComposeProject(os.Getenv, logger)
	switch role {
	case "":
		tel := otel.Start(ctx, otel.Config{Service: otel.ServiceEngine, Version: server.Version, Getenv: os.Getenv, Logger: logger})
		defer tel.Shutdown()
		return server.Serve(ctx, slog.Exporting(logger, tel.LogHandler()), tel)
	case "egress":
		tel := otel.Start(ctx, otel.Config{Service: otel.ServiceEgress, Version: server.Version, Getenv: os.Getenv, Logger: logger})
		defer tel.Shutdown()
		return server.ServeEgress(ctx, args[1:], slog.Exporting(logger, tel.LogHandler()), tel)
	case "agent-host":
		return server.ServeAgentHost(ctx, args[1:], logger)
	case "box-helper":
		tel := otel.Start(ctx, otel.Config{Service: otel.ServiceHelper, Version: server.Version, Getenv: os.Getenv, Logger: logger})
		defer tel.Shutdown()
		return server.ServeHelper(ctx, args[1:], slog.Exporting(logger, tel.LogHandler()), tel)
	case "mcp":
		return server.ServeMCP(ctx, args[1:])
	case "sandbox-probe":
		return server.ServeProbe(ctx, args[1:], os.Stdout)
	case "install-agents":
		return server.InstallAgents(ctx, args[1:], logger)
	case "check-pins":
		return server.CheckPins(ctx, args[1:], os.Stdout)
	case "store":
		return server.StoreCommand(ctx, args[1:], os.Stdin, os.Stdout)
	}
	return fmt.Errorf("unknown role %q", role)
}
