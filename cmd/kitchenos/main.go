package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"kitchenos/internal/agent"
	"kitchenos/internal/chat"
	"kitchenos/internal/config"
	"kitchenos/internal/llm/gemini"
	"kitchenos/internal/logging"
	"kitchenos/internal/mcpclient"
	"kitchenos/internal/memory"
	"kitchenos/internal/telegram"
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
		"transport", cfg.Transport,
		"model", cfg.Model,
		"whatsapp_db", cfg.WhatsAppDB,
		"app_db", cfg.AppDB,
		"mcp_config", cfg.MCPConfig,
		"allowed_phones_file", cfg.AllowedPhonesFile,
		"allowed_telegram_users_file", cfg.AllowedTelegramUsersFile,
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

	memoryStore, err := memory.Open(cfg.AppDB, cfg.MemoryEncryptionKey)
	if err != nil {
		return fmt.Errorf("initialize kitchen memory: %w", err)
	}
	defer func() {
		if err := memoryStore.Close(); err != nil {
			logger.Warn("memory.store.close_failed", "error", err)
		}
	}()
	if err := memoryStore.CleanupExpired(ctx); err != nil {
		return fmt.Errorf("clean expired kitchen memory: %w", err)
	}
	go runMemoryCleanup(ctx, memoryStore, logger)
	memoryTransaction := memory.NewTransaction(memoryStore)
	healthChallenges := memory.NewHealthChallenges(memoryStore)
	agentTools := []agent.Tool{
		tools.NewCurrentTimeTool(),
		memory.NewRetrievalTool(memoryStore),
		memory.NewTool(memoryTransaction, healthChallenges),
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

	sessions := agent.NewExpiringSessionStore(agent.DefaultMaxSessionMessages, 15*time.Minute)

	runner, err := agent.NewOneStepRunner(agent.AgentSpec{
		Name:         agent.DefaultAgentName,
		ModelName:    cfg.Model,
		Instructions: appInstructions(),
		Model:        model,
		Tools:        agentTools,
		Context: []agent.ContextProvider{
			tools.NewCurrentTimeContextProvider(),
			memory.NewContextProvider(memoryStore),
		},
		Sessions:     sessions,
		Transactions: []agent.RunTransaction{memoryTransaction},
		Events:       agent.NewLogEventSink(logger),
		MaxTurns:     3,
	})
	if err != nil {
		return fmt.Errorf("initialize agent runner: %w", err)
	}

	coordinator := agent.NewSessionCoordinator()
	chatService, err := chat.NewServiceWithExecutor(
		runner,
		memory.NewCommands(memoryStore, sessions, healthChallenges),
		memoryTransaction,
		coordinator,
		logger,
	)
	if err != nil {
		return fmt.Errorf("initialize chat service: %w", err)
	}
	return runTransport(ctx, cfg, chatService, memoryStore, logger)
}

func runTransport(ctx context.Context, cfg config.Config, chatService *chat.Service, memoryStore *memory.Store, logger *slog.Logger) error {
	switch strings.ToLower(strings.TrimSpace(cfg.Transport)) {
	case "", config.TransportWhatsApp:
		client, err := whatsapp.NewClient(ctx, cfg.WhatsAppDB)
		if err != nil {
			return fmt.Errorf("initialize whatsapp client: %w", err)
		}
		allowedPhones, err := whatsapp.LoadAllowedPhones(cfg.AllowedPhonesFile)
		if err != nil {
			return fmt.Errorf("load allowed whatsapp phones: %w", err)
		}
		return whatsapp.Run(ctx, client, chatService, allowedPhones, os.Stdout, logger)
	case config.TransportTelegram:
		allowedUsers, err := telegram.LoadAllowedUsers(cfg.AllowedTelegramUsersFile)
		if err != nil {
			return fmt.Errorf("load allowed Telegram users: %w", err)
		}
		client, err := telegram.NewClient(cfg.TelegramBotToken)
		if err != nil {
			return fmt.Errorf("initialize Telegram client: %w", err)
		}
		bot, err := telegram.NewBotWithOnboarding(client, chatService, allowedUsers, cfg.TelegramAdminUserID, memoryStore, logger)
		if err != nil {
			return fmt.Errorf("initialize Telegram bot: %w", err)
		}
		return bot.Run(ctx)
	default:
		return fmt.Errorf("unsupported transport %q", cfg.Transport)
	}
}

func runMemoryCleanup(ctx context.Context, store *memory.Store, logger *slog.Logger) {
	ticker := time.NewTicker(6 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := store.CleanupExpired(ctx); err != nil && ctx.Err() == nil {
				logger.Warn("memory.cleanup.failed", "error", err)
			}
		}
	}
}

func appInstructions() string {
	return prompts.SystemPrompt()
}
