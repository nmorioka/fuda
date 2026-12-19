package auth

import (
	"context"
	"crypto/subtle"
	"fmt"
	"strings"

	"fuda/internal/domain"
)

const DefaultTenantID = "default"

type Scope string

const (
	ScopeKanbanRead   Scope = "kanban:read"
	ScopeKanbanWrite  Scope = "kanban:write"
	ScopeStorageRead  Scope = "storage:read"
	ScopeStorageWrite Scope = "storage:write"
)

var AllScopes = []Scope{
	ScopeKanbanRead,
	ScopeKanbanWrite,
	ScopeStorageRead,
	ScopeStorageWrite,
}

func ValidScope(s Scope) bool {
	for _, valid := range AllScopes {
		if s == valid {
			return true
		}
	}
	return false
}

func ParseScopes(raw []string) ([]Scope, error) {
	seen := make(map[Scope]struct{}, len(raw))
	out := make([]Scope, 0, len(raw))
	for _, item := range raw {
		for _, part := range strings.Split(item, ",") {
			s := Scope(strings.TrimSpace(part))
			if s == "" {
				continue
			}
			if !ValidScope(s) {
				return nil, fmt.Errorf("%w: unknown scope %q", domain.ErrInvalidInput, s)
			}
			if _, ok := seen[s]; !ok {
				seen[s] = struct{}{}
				out = append(out, s)
			}
		}
	}
	return out, nil
}

func ParseBoards(raw []string) ([]string, error) {
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		for _, part := range strings.Split(item, ",") {
			b := strings.TrimSpace(part)
			if b == "" {
				continue
			}
			if b == "*" {
				// Wildcard means unrestricted access to all boards.
				return nil, nil
			}
			if !domain.ValidBoardID(b) {
				return nil, fmt.Errorf("%w: invalid board id %q (use lowercase letters, digits, '-' or '_')", domain.ErrInvalidInput, b)
			}
			if _, ok := seen[b]; !ok {
				seen[b] = struct{}{}
				out = append(out, b)
			}
		}
	}
	return out, nil
}

// Principal represents the authenticated identity injected into request context.
type Principal struct {
	TenantID      string
	ActorType     domain.ActorType
	ActorName     string
	Scopes        map[Scope]struct{}
	AllowedBoards []string // Empty means all boards are accessible.
}

func (p Principal) HasScope(s Scope) bool {
	if p.Scopes == nil {
		return false
	}
	_, ok := p.Scopes[s]
	return ok
}

func (p Principal) ScopeList() []Scope {
	out := make([]Scope, 0, len(p.Scopes))
	for _, s := range AllScopes {
		if p.HasScope(s) {
			out = append(out, s)
		}
	}
	return out
}

func (p Principal) HasAllBoardsAccess() bool {
	return len(p.AllowedBoards) == 0
}

func (p Principal) CanAccessBoard(boardID string) bool {
	if len(p.AllowedBoards) == 0 {
		return true
	}
	for _, b := range p.AllowedBoards {
		if b == "*" || b == boardID {
			return true
		}
	}
	return false
}

// DefaultBoardID returns the sole allowed board for a single-board token, or "default".
func (p Principal) DefaultBoardID() string {
	if len(p.AllowedBoards) == 1 && p.AllowedBoards[0] != "*" {
		return p.AllowedBoards[0]
	}
	return domain.DefaultBoardID
}

func NewPrincipal(tenantID string, actorType domain.ActorType, actorName string, scopes []Scope, allowedBoards ...string) Principal {
	if tenantID == "" {
		tenantID = DefaultTenantID
	}
	scopeSet := make(map[Scope]struct{}, len(scopes))
	for _, s := range scopes {
		scopeSet[s] = struct{}{}
	}
	var boards []string
	for _, b := range allowedBoards {
		if b == "*" {
			boards = nil
			break
		}
		if b != "" {
			boards = append(boards, b)
		}
	}
	return Principal{
		TenantID:      tenantID,
		ActorType:     actorType,
		ActorName:     actorName,
		Scopes:        scopeSet,
		AllowedBoards: boards,
	}
}

func LocalHumanPrincipal(name string) Principal {
	if name == "" {
		name = "Human"
	}
	return NewPrincipal(DefaultTenantID, domain.ActorHuman, name, AllScopes)
}

type contextKey struct{}

func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, contextKey{}, p)
}

func FromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(contextKey{}).(Principal)
	return p, ok
}

func TenantIDFromContext(ctx context.Context) string {
	if p, ok := FromContext(ctx); ok && p.TenantID != "" {
		return p.TenantID
	}
	return DefaultTenantID
}

// Propagate copies the Principal from src into dst when present.
func Propagate(dst, src context.Context) context.Context {
	if p, ok := FromContext(src); ok {
		return WithPrincipal(dst, p)
	}
	return dst
}

// RequireScope verifies that ctx carries a Principal possessing the required scope.
func RequireScope(ctx context.Context, scope Scope) (Principal, error) {
	p, ok := FromContext(ctx)
	if !ok {
		return Principal{}, domain.ErrUnauthorized
	}
	if !p.HasScope(scope) {
		return Principal{}, fmt.Errorf("%w: missing required scope %q", domain.ErrForbidden, scope)
	}
	return p, nil
}

// RequireBoardAccess verifies that ctx's Principal is allowed to access boardID.
func RequireBoardAccess(ctx context.Context, boardID string) (Principal, error) {
	p, ok := FromContext(ctx)
	if !ok {
		return Principal{}, domain.ErrUnauthorized
	}
	if !p.CanAccessBoard(boardID) {
		return Principal{}, fmt.Errorf("%w: token is not permitted to access board %q", domain.ErrForbidden, boardID)
	}
	return p, nil
}

// TokenRecord defines an API token and its associated identity, scopes, and optional board restrictions.
type TokenRecord struct {
	Token     string
	Name      string
	ActorType domain.ActorType
	TenantID  string
	Scopes    []Scope
	Boards    []string // Empty means access to all boards.
}

// Authenticator resolves Bearer tokens into Principals.
type Authenticator struct {
	tokens []TokenRecord
}

func NewAuthenticator(records []TokenRecord) *Authenticator {
	copied := make([]TokenRecord, len(records))
	copy(copied, records)
	return &Authenticator{tokens: copied}
}

// Authenticate validates a bearer token using constant-time comparison.
func (a *Authenticator) Authenticate(token string) (Principal, bool) {
	if token == "" {
		return Principal{}, false
	}
	tokenBytes := []byte(token)
	var matched *TokenRecord
	for i := range a.tokens {
		rec := &a.tokens[i]
		if len(rec.Token) > 0 && subtle.ConstantTimeCompare([]byte(rec.Token), tokenBytes) == 1 {
			matched = rec
		}
	}
	if matched == nil {
		return Principal{}, false
	}
	actorType := matched.ActorType
	if actorType == "" {
		actorType = domain.ActorAgent
	}
	tenantID := matched.TenantID
	if tenantID == "" {
		tenantID = DefaultTenantID
	}
	name := matched.Name
	if name == "" {
		name = "agent"
	}
	return NewPrincipal(tenantID, actorType, name, matched.Scopes, matched.Boards...), true
}

// TokenSummary exposes non-secret metadata for display in the local Web UI.
type TokenSummary struct {
	Name      string           `json:"name"`
	ActorType domain.ActorType `json:"actor_type"`
	Scopes    []Scope          `json:"scopes"`
	Boards    []string         `json:"boards"`
	Prefix    string           `json:"prefix"`
}

func (a *Authenticator) Summaries() []TokenSummary {
	out := make([]TokenSummary, 0, len(a.tokens))
	for _, t := range a.tokens {
		prefix := t.Token
		if len(prefix) > 8 {
			prefix = prefix[:8] + "..."
		}
		boards := t.Boards
		if boards == nil {
			boards = []string{}
		}
		out = append(out, TokenSummary{
			Name:      t.Name,
			ActorType: t.ActorType,
			Scopes:    t.Scopes,
			Boards:    boards,
			Prefix:    prefix,
		})
	}
	return out
}
