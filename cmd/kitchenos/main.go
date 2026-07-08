package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"kitchenos/internal/agent"
	"kitchenos/internal/config"
	"kitchenos/internal/llm/gemini"
	"kitchenos/internal/logging"
	"kitchenos/internal/mcpclient"
	"kitchenos/internal/profile"
	"kitchenos/internal/tools"
	"kitchenos/internal/whatsapp"
	"kitchenos/prompts"
)

func main() {
	cfg := config.Load()
	logger, err := logging.New(os.Stdout, logging.Config{
		Level:        cfg.LogLevel,
		Format:       cfg.LogFormat,
		Identifiers:  cfg.LogIdentifiers,
		RedactionKey: cfg.LogRedactionKey,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "configure logger: %v\n", err)
		os.Exit(1)
	}

	if err := run(logger, cfg); err != nil {
		logger.Error("app.failed", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger, cfg config.Config) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := cfg.Validate(); err != nil {
		return err
	}
	logger.Info("app.starting",
		"model", cfg.Model,
		"whatsapp_db", cfg.WhatsAppDB,
		"app_db", cfg.AppDB,
		"mcp_config", cfg.MCPConfig,
		"allowed_phones_file", cfg.AllowedPhonesFile,
		"log_level", cfg.LogLevel,
		"log_format", cfg.LogFormat,
		"log_identifiers", cfg.LogIdentifiers,
	)

	model, err := gemini.New(ctx, gemini.Config{
		APIKey: cfg.GeminiAPIKey,
		Model:  cfg.Model,
	})
	if err != nil {
		return fmt.Errorf("initialize gemini provider: %w", err)
	}

	profileStore, err := profile.NewSQLiteStore(cfg.AppDB)
	if err != nil {
		return fmt.Errorf("initialize profile store: %w", err)
	}
	defer func() {
		if err := profileStore.Close(); err != nil {
			logger.Warn("profile.store.close_failed", "error", err)
		}
	}()
	agentTools := []agent.Tool{
		tools.NewCurrentTimeTool(),
		profile.NewUpdateTool(profileStore),
	}
	mcpConfig, ok, err := mcpclient.LoadConfig(cfg.MCPConfig)
	if err != nil {
		return fmt.Errorf("load mcp config: %w", err)
	}
	var mcpRegistry *mcpclient.Registry
	if ok {
		logger.Info("mcp.config.loaded", "path", cfg.MCPConfig, "server_count", len(mcpConfig.Servers))
		mcpRegistry = mcpclient.NewRegistry(ctx, mcpConfig, logger)
		defer func() {
			if err := mcpRegistry.Close(); err != nil {
				logger.Warn("mcp.registry.close_failed", "error", err)
			}
		}()
		agentTools = append(agentTools, mcpRegistry.Tools()...)
	} else {
		logger.Info("mcp.config.disabled", "path", cfg.MCPConfig, "reason", "not_found")
	}

	sqliteSessions := profile.NewSQLiteSessionStore(profileStore, agent.DefaultMaxSessionMessages)
	sessions := profile.NewCachedSessionStore(sqliteSessions, agent.DefaultMaxSessionMessages, profile.DefaultActiveSessionTimeout)
	sessions.StartCleanup(ctx, profile.DefaultSessionCleanupInterval)

	runner, err := agent.NewOneStepRunner(agent.AgentSpec{
		Name:         agent.DefaultAgentName,
		ModelName:    cfg.Model,
		Instructions: appInstructions(),
		Model:        model,
		Tools:        agentTools,
		Context: []agent.ContextProvider{
			tools.NewCurrentTimeContextProvider(),
			profile.NewContextProvider(profileStore),
		},
		Sessions: sessions,
		Events:   agent.NewLogEventSink(logger),
		MaxTurns: 2,
	})
	if err != nil {
		return fmt.Errorf("initialize agent runner: %w", err)
	}

	client, err := whatsapp.NewClient(ctx, cfg.WhatsAppDB)
	if err != nil {
		return fmt.Errorf("initialize whatsapp client: %w", err)
	}

	allowedPhones, err := whatsapp.LoadAllowedPhones(cfg.AllowedPhonesFile)
	if err != nil {
		return fmt.Errorf("load allowed whatsapp phones: %w", err)
	}

	return whatsapp.Run(ctx, client, runner, allowedPhones, os.Stdout, logger)
}

func appInstructions() string {
	return prompts.SystemPrompt()
}
