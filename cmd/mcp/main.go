package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/GiaHuy83/Unified_Query_Search_Library/mcp"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	srv := mcp.NewServer(mcp.Config{
		GuidePath:    os.Getenv("UNIFIED_QUERY_GUIDE_PATH"),
		MCPGuidePath: os.Getenv("UNIFIED_QUERY_MCP_GUIDE_PATH"),
	})

	log.SetOutput(os.Stderr)
	if err := srv.ServeStdio(ctx, os.Stdin, os.Stdout); err != nil && err != context.Canceled {
		log.Fatalf("unified-query mcp error: %v", err)
	}
}
