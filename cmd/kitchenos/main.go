package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"kitchenos/internal/agent"
	"kitchenos/internal/config"
	"kitchenos/internal/llm/gemini"
	"kitchenos/internal/mcpclient"
	"kitchenos/internal/profile"
	"kitchenos/internal/tools"
	"kitchenos/internal/whatsapp"
	"kitchenos/prompts"
)

func main() {
	logger := log.New(os.Stdout, "", log.LstdFlags)

	if err := run(logger); err != nil {
		logger.Printf("error: %v", err)
		os.Exit(1)
	}
}

func run(logger *log.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg := config.Load()
	if err := cfg.Validate(); err != nil {
		return err
	}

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
			logger.Printf("close profile store: %v", err)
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
		logger.Printf("MCP config loaded from %s with %d server(s)", cfg.MCPConfig, len(mcpConfig.Servers))
		mcpRegistry = mcpclient.NewRegistry(ctx, mcpConfig, logger)
		defer func() {
			if err := mcpRegistry.Close(); err != nil {
				logger.Printf("close mcp registry: %v", err)
			}
		}()
		agentTools = append(agentTools, mcpRegistry.Tools()...)
	} else {
		logger.Printf("MCP config %s not found; MCP disabled", cfg.MCPConfig)
	}

	sqliteSessions := profile.NewSQLiteSessionStore(profileStore, agent.DefaultMaxSessionMessages)
	sessions := profile.NewCachedSessionStore(sqliteSessions, agent.DefaultMaxSessionMessages, profile.DefaultActiveSessionTimeout)
	sessions.StartCleanup(ctx, profile.DefaultSessionCleanupInterval)

	runner, err := agent.NewOneStepRunner(agent.AgentSpec{
		Name:         agent.DefaultAgentName,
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
