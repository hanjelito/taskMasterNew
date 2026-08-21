package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"taskmaster/internal/processes/application"
	"taskmaster/internal/processes/infrastructure/executor"
	"taskmaster/internal/processes/infrastructure/logging"
	"taskmaster/internal/processes/infrastructure/yamlconfig"
)

func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) < 2 {
		return fmt.Errorf("usage: taskmaster <config.yaml>")
	}
	configPath := os.Args[1]

	logger, err := logging.NewLogger("taskmaster.log")
	if err != nil {
		return fmt.Errorf("failed to create logger: %w", err)
	}
	defer logger.Close()

	service := application.NewService(
		executor.NewRunner(),
		yamlconfig.NewRepository(),
		logger,
		configPath,
	)
	defer service.Shutdown()

	if err := service.ReloadConfig(context.TODO()); err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	// SIGHUP para reload, SIGINT/SIGTERM para apagar limpio
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM)

	done := make(chan struct{})
	go func() {
		for sig := range sigs {
			switch sig {
			case syscall.SIGHUP:
				logger.Info("SIGHUP received, reloading config")
				if err := service.ReloadConfig(context.TODO()); err != nil {
					logger.Error("reload failed: %v", err)
				}
			case syscall.SIGINT, syscall.SIGTERM:
				logger.Info("shutting down")
				close(done)
				return
			}
		}
	}()

	logger.Info("taskmaster started with config: %v", configPath)
	//TODO iniciar shell interactiva (interface/cli)
	// por ahora bloquea hasta recibir SIGINT/SIGTERM
	<-done
	return nil
}
