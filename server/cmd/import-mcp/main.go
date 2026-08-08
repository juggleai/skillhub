// Package main 提供 Smithery MCP 目录批量导入工具。
//
// 读取 Smithery 拉取的 JSON 数据，将每条 MCP 转换为 server.json 结构，
// 通过 mcp.Repository.Upsert 写入 SkillHub 数据库。
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/juggle/skillhub/server/internal/mcp"
	"github.com/juggle/skillhub/server/internal/platform/postgres"
)

// smitheryCatalog 是 Smithery JSON 的顶层结构。
type smitheryCatalog struct {
	Source            string          `json:"source"`
	FetchedAt         string          `json:"fetched_at"`
	TotalServers      int             `json:"total_servers"`
	TotalTools        int             `json:"total_tools"`
	ServersWithTools  int             `json:"servers_with_tools"`
	Servers           []smitheryServer `json:"servers"`
}

// smitheryServer 是 Smithery 单条 MCP 的结构。
type smitheryServer struct {
	QualifiedName string             `json:"qualifiedName"`
	DisplayName   string             `json:"displayName"`
	Description   string             `json:"description"`
	UseCount      int                `json:"useCount"`
	Verified      bool               `json:"verified"`
	Remote        bool               `json:"remote"`
	DeploymentURL string             `json:"deploymentUrl"`
	Homepage      string             `json:"homepage"`
	Connections   []smitheryConnection `json:"connections"`
	Tools         []smitheryTool     `json:"tools"`
}

// smitheryConnection 描述 Smithery 的连接方式与配置 schema。
type smitheryConnection struct {
	Type           string         `json:"type"`
	DeploymentURL  string         `json:"deploymentUrl"`
	ConfigSchema   map[string]any `json:"configSchema"`
}

// smitheryTool 是 Smithery 单个工具的结构。
type smitheryTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	if len(os.Args) < 2 {
		fmt.Fprintf(os.Stderr, "用法: import-mcp <mcp-catalog.json>\n")
		os.Exit(1)
	}
	inputPath := os.Args[1]

	// TIPS：复用 server 的数据库连接配置，避免维护第二份连接参数。
	dbURL := os.Getenv("SKILLHUB_DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://skillhub:skillhub@localhost:5432/skillhub?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	database, err := postgres.Open(ctx, dbURL)
	if err != nil {
		logger.Error("连接 PostgreSQL 失败", "error", err)
		os.Exit(1)
	}
	defer database.Close()

	repo := mcp.NewRepository(database.Pool())
	service := mcp.NewService(repo, nil)

	// 读取 Smithery JSON
	raw, err := os.ReadFile(inputPath)
	if err != nil {
		logger.Error("读取输入文件失败", "error", err)
		os.Exit(1)
	}
	var catalog smitheryCatalog
	if err := json.Unmarshal(raw, &catalog); err != nil {
		logger.Error("解析 JSON 失败", "error", err)
		os.Exit(1)
	}
	logger.Info("已加载 Smithery 目录", "total", catalog.TotalServers, "tools", catalog.TotalTools)

	// 确保 smithery 数据源存在
	if err := service.EnsureSource(ctx, "smithery", "Smithery Registry", "https://registry.smithery.ai", "IMPORT"); err != nil {
		logger.Error("创建 smithery 数据源失败", "error", err)
		os.Exit(1)
	}

	// 记录同步开始
	runID, err := repo.StartSyncRun(ctx, "smithery")
	if err != nil {
		logger.Error("记录同步开始失败", "error", err)
		os.Exit(1)
	}

	imported := 0
	skipped := 0
	var failures []string

	for _, s := range catalog.Servers {
		name := strings.TrimSpace(s.QualifiedName)
		if name == "" {
			skipped++
			continue
		}

		// 构造 server.json 文档
		doc, rawJSON := buildServerJSON(s)
		if doc.Name == "" {
			skipped++
			failures = append(failures, name+": empty name")
			continue
		}

		// 派生目录判定结果
		derived := mcp.Derive(doc)
		// TIPS：Derive 无法从 server.json 推导 OAuth（官方注释明确说
		// "OAUTH 仅由探针或平台规则得出"）。Smithery 托管的 Gmail/Slack 等
		// identity-scoped 服务需要用户 OAuth 授权，这里按平台规则补标。
		overrideOAuth(&derived, doc)
		labels := mcp.ClassifyLabels(doc.Name, doc.Title, doc.Description)

		// 构造工具清单
		tools := buildTools(s.Tools)

		// 写入数据库
		_, err := repo.Upsert(ctx, mcp.UpsertInput{
			SourceSlug:     "smithery",
			Document:       doc,
			Derived:        derived,
			RawJSON:        rawJSON,
			Labels:         labels,
			UpstreamStatus: "active",
			Curation:       mcp.CurationApproved,
			Tools:          tools,
		})
		if err != nil {
			skipped++
			failures = append(failures, name+": "+err.Error())
			logger.Warn("写入 MCP 失败", "name", name, "error", err)
			continue
		}
		imported++
		if imported%50 == 0 {
			logger.Info("导入进度", "imported", imported, "skipped", skipped, "total", len(catalog.Servers))
		}
	}

	status := "OK"
	if skipped > 0 {
		status = "PARTIAL"
	}
	errMsg := strings.Join(failures, "; ")
	if len(errMsg) > 1024 {
		errMsg = errMsg[:1024]
	}
	_ = repo.FinishSyncRun(ctx, runID, status, imported, skipped, "", errMsg)

	logger.Info("导入完成",
		"imported", imported,
		"skipped", skipped,
		"status", status,
	)
}
