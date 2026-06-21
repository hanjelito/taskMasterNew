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
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: taskmaster <config.yaml>")
		os.Exit(1)
	}
	configPath := os.Args[1]
	//infrastructure
	logger, err := logging.NewLogger("taskmaster.log")
	if err != nil {
		log.Fatalf("failed to create logger: %v", err)
	}
	defer logger.Close()

	runner := executor.NewRunner()
	repo := yamlconfig.NewRepository()

	// applicaiton
	service := application.NewService(runner, repo, logger, configPath)

	// load config initial
	if err := service.ReloadConfig(context.TODO()); err != nil {
		log.Fatalf("failed to load config: %v", err)
	}

	// SIGHUP para reload
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGHUP)
	go func() {
		for range sigs {
			logger.Info("SIGHUP received, reloading config")
			if err := service.ReloadConfig(context.TODO()); err != nil {
				logger.Error("reaload failed: %v", err)
			}
		}
	}()

	logger.Info("taskmaster started with config: %v", configPath)
	//TODO iniciarl shell interactiva(interface/cli)
	// por ahora bloquea para que no salga
	select {}
}
