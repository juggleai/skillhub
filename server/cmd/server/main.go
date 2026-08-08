package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/juggle/skillhub/server/internal/account"
	"github.com/juggle/skillhub/server/internal/auth"
	"github.com/juggle/skillhub/server/internal/governance"
	"github.com/juggle/skillhub/server/internal/mcp"
	namespaceService "github.com/juggle/skillhub/server/internal/namespace"
	"github.com/juggle/skillhub/server/internal/platform/config"
	"github.com/juggle/skillhub/server/internal/platform/httpserver"
	"github.com/juggle/skillhub/server/internal/platform/postgres"
	"github.com/juggle/skillhub/server/internal/skill"
	"github.com/juggle/skillhub/server/internal/storage"
	"github.com/juggle/skillhub/server/internal/token"
	"github.com/juggle/skillhub/server/migrations"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := config.Load()
	if err != nil {
		logger.Error("服务配置无效", "error", err)
		os.Exit(1)
	}

	startupCtx, startupCancel := context.WithTimeout(context.Background(), cfg.RequestTimeout)
	defer startupCancel()
	database, err := postgres.Open(startupCtx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("连接 PostgreSQL 失败", "error", err)
		os.Exit(1)
	}
	defer database.Close()
	if err := migrations.Run(startupCtx, database.Pool()); err != nil {
		logger.Error("执行数据库迁移失败", "error", err)
		os.Exit(1)
	}
	localStore, err := storage.NewLocalStore(cfg.StoragePath)
	if err != nil {
		logger.Error("初始化本地对象存储失败", "error", err)
		os.Exit(1)
	}
	authService := auth.NewService(auth.NewRepository(database.Pool()), cfg.SessionTTL)
	tokenService := token.NewService(token.NewRepository(database.Pool()))
	accountService := account.NewService(account.NewRepository(database.Pool()), nil)
	nsService := namespaceService.NewService(namespaceService.NewRepository(database.Pool()))
	skillService := skill.NewService(skill.NewRepository(database.Pool()), localStore)
	governanceService := governance.NewService(database.Pool(), localStore)
	mcpService := mcp.NewService(mcp.NewRepository(database.Pool()), mcp.NewRegistryClient(cfg.MCPRegistryBaseURL))

	server := &http.Server{
		Addr: cfg.HTTPAddr,
		Handler: httpserver.NewHandler(cfg, logger, httpserver.Services{
			Auth: authService, Token: tokenService, Account: accountService, Namespace: nsService, Skill: skillService, Governance: governanceService, MCP: mcpService,
		}, database.Ping),
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		IdleTimeout:       cfg.IdleTimeout,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		logger.Info("SkillHub Go 服务已启动", "addr", cfg.HTTPAddr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("HTTP 服务异常退出", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("HTTP 服务优雅关闭失败", "error", err)
		return
	}
	logger.Info("SkillHub Go 服务已关闭")
}
