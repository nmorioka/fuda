package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"fuda/internal/auth"
	"fuda/internal/domain"
)

const (
	DefaultAddr         = "127.0.0.1:8080"
	DefaultDataDir      = "./data"
	DefaultQuotaMB      = 100
	DefaultMaxReadBytes = 2 << 20 // 2 MiB
)

type TokenConfig struct {
	Token     string   `json:"token"`
	Name      string   `json:"name"`
	ActorType string   `json:"actor_type,omitempty"` // "agent" (default) or "human"
	Scopes    []string `json:"scopes"`
	Boards    []string `json:"boards,omitempty"` // Optional list of allowed board IDs (empty = all boards)
}

type FileConfig struct {
	Addr            string        `json:"addr,omitempty"`
	DataDir         string        `json:"data_dir,omitempty"`
	QuotaMB         int64         `json:"quota_mb,omitempty"`
	RequireUIAuth   bool          `json:"require_ui_auth,omitempty"`
	Tokens          []TokenConfig `json:"tokens,omitempty"`
}

type Config struct {
	Addr            string
	DataDir         string
	TenantID        string
	QuotaBytes      int64
	MaxReadBytes    int64
	AllowLocalHuman bool
	Tokens          []auth.TokenRecord
	GeneratedToken  string // Non-empty only if auto-generated for quickstart
}

func (c Config) DBPath() string {
	return filepath.Join(c.DataDir, c.TenantID, "workspace.db")
}

func (c Config) StorageDir() string {
	return filepath.Join(c.DataDir, c.TenantID, "storage")
}

type CLIOptions struct {
	ConfigPath    string
	Addr          string
	DataDir       string
	QuotaMB       int64
	Token         string
	AgentName     string
	Scopes        string
	Boards        string
	RequireUIAuth bool
}

func Load(opts CLIOptions) (*Config, error) {
	fc := FileConfig{}
	if opts.ConfigPath != "" {
		raw, err := os.ReadFile(opts.ConfigPath)
		if err != nil {
			return nil, fmt.Errorf("read config file: %w", err)
		}
		if err := json.Unmarshal(raw, &fc); err != nil {
			return nil, fmt.Errorf("parse config file: %w", err)
		}
	}

	cfg := &Config{
		Addr:            DefaultAddr,
		DataDir:         DefaultDataDir,
		TenantID:        auth.DefaultTenantID,
		QuotaBytes:      DefaultQuotaMB * 1024 * 1024,
		MaxReadBytes:    DefaultMaxReadBytes,
		AllowLocalHuman: !fc.RequireUIAuth,
	}

	if fc.Addr != "" {
		cfg.Addr = fc.Addr
	}
	if fc.DataDir != "" {
		cfg.DataDir = fc.DataDir
	}
	if fc.QuotaMB > 0 {
		cfg.QuotaBytes = fc.QuotaMB * 1024 * 1024
	}

	// CLI flags override config file values when explicitly provided.
	if opts.Addr != "" {
		cfg.Addr = opts.Addr
	}
	if opts.DataDir != "" {
		cfg.DataDir = opts.DataDir
	}
	if opts.QuotaMB > 0 {
		cfg.QuotaBytes = opts.QuotaMB * 1024 * 1024
	}
	if opts.RequireUIAuth {
		cfg.AllowLocalHuman = false
	}

	for _, tc := range fc.Tokens {
		if tc.Token == "" {
			continue
		}
		scopes, err := auth.ParseScopes(tc.Scopes)
		if err != nil {
			return nil, fmt.Errorf("token %q: %w", tc.Name, err)
		}
		boards, err := auth.ParseBoards(tc.Boards)
		if err != nil {
			return nil, fmt.Errorf("token %q: %w", tc.Name, err)
		}
		actorType := domain.ActorAgent
		if tc.ActorType == string(domain.ActorHuman) {
			actorType = domain.ActorHuman
		}
		name := tc.Name
		if name == "" {
			name = "agent"
		}
		cfg.Tokens = append(cfg.Tokens, auth.TokenRecord{
			Token:     tc.Token,
			Name:      name,
			ActorType: actorType,
			TenantID:  cfg.TenantID,
			Scopes:    scopes,
			Boards:    boards,
		})
	}

	// Optional CLI token (adds to or creates token list).
	if opts.Token != "" {
		rawScopes := []string{opts.Scopes}
		if opts.Scopes == "" {
			rawScopes = []string{"kanban:read,kanban:write,storage:read,storage:write"}
		}
		scopes, err := auth.ParseScopes(rawScopes)
		if err != nil {
			return nil, fmt.Errorf("cli scopes: %w", err)
		}
		boards, err := auth.ParseBoards([]string{opts.Boards})
		if err != nil {
			return nil, fmt.Errorf("cli boards: %w", err)
		}
		agentName := opts.AgentName
		if agentName == "" {
			agentName = "ai-agent"
		}
		cfg.Tokens = append(cfg.Tokens, auth.TokenRecord{
			Token:     opts.Token,
			Name:      agentName,
			ActorType: domain.ActorAgent,
			TenantID:  cfg.TenantID,
			Scopes:    scopes,
			Boards:    boards,
		})
	}

	// If no token is configured anywhere, generate an ephemeral development token so MCP works out of the box.
	if len(cfg.Tokens) == 0 {
		gen, err := generateToken()
		if err != nil {
			return nil, fmt.Errorf("generate default token: %w", err)
		}
		scopes := auth.AllScopes
		if opts.Scopes != "" {
			parsed, err := auth.ParseScopes([]string{opts.Scopes})
			if err != nil {
				return nil, fmt.Errorf("cli scopes: %w", err)
			}
			scopes = parsed
		}
		boards, err := auth.ParseBoards([]string{opts.Boards})
		if err != nil {
			return nil, fmt.Errorf("cli boards: %w", err)
		}
		agentName := opts.AgentName
		if agentName == "" {
			agentName = "ai-agent"
		}
		cfg.GeneratedToken = gen
		cfg.Tokens = append(cfg.Tokens, auth.TokenRecord{
			Token:     gen,
			Name:      agentName,
			ActorType: domain.ActorAgent,
			TenantID:  cfg.TenantID,
			Scopes:    scopes,
			Boards:    boards,
		})
	}

	return cfg, nil
}

func generateToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "fuda_" + hex.EncodeToString(b), nil
}
