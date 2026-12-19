package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"fuda/internal/auth"
	"fuda/internal/domain"
	"fuda/internal/service"
)

const ServerVersion = "0.2.0"

// Server wraps an MCPServer alongside Streamable HTTP and SSE transport handlers.
type Server struct {
	MCP            *server.MCPServer
	StreamableHTTP *server.StreamableHTTPServer
	SSE            *server.SSEServer
	kanban         *service.KanbanService
	storage        *service.StorageService
}

func New(kanban *service.KanbanService, storage *service.StorageService) *Server {
	mcpSrv := server.NewMCPServer(
		"fuda",
		ServerVersion,
		server.WithToolCapabilities(false),
		server.WithRecovery(),
	)

	s := &Server{
		MCP:     mcpSrv,
		kanban:  kanban,
		storage: storage,
	}
	s.registerTools()

	propagateAuth := func(ctx context.Context, r *http.Request) context.Context {
		return auth.Propagate(ctx, r.Context())
	}

	s.StreamableHTTP = server.NewStreamableHTTPServer(
		mcpSrv,
		server.WithEndpointPath("/mcp"),
		server.WithHTTPContextFunc(propagateAuth),
		server.WithStateLess(true),
		server.WithDisableLocalhostProtection(true),
	)

	s.SSE = server.NewSSEServer(
		mcpSrv,
		server.WithStaticBasePath("/mcp"),
		server.WithSSEEndpoint("/sse"),
		server.WithMessageEndpoint("/message"),
		server.WithSSEContextFunc(propagateAuth),
		server.WithSSEDisableLocalhostProtection(true),
	)

	return s
}

func (s *Server) registerTools() {
	// --- Kanban Tools (Note: tenant_id is intentionally omitted from tool arguments; it comes from auth context) ---

	s.MCP.AddTool(
		mcp.NewTool("kanban_list_boards",
			mcp.WithDescription("List Kanban boards accessible to this token. Requires kanban:read scope."),
			mcp.WithReadOnlyHintAnnotation(true),
		),
		s.handleListBoards,
	)

	s.MCP.AddTool(
		mcp.NewTool("kanban_create_board",
			mcp.WithDescription("Create a new Kanban board with its own isolated storage folder. Requires kanban:write scope and unrestricted board access."),
			mcp.WithString("name",
				mcp.Required(),
				mcp.Description("Display name of the board"),
			),
			mcp.WithString("id",
				mcp.Description("Optional URL-safe slug ID (lowercase letters, digits, '-' or '_'). Auto-generated if omitted."),
			),
			mcp.WithString("description",
				mcp.Description("Optional description of the board"),
			),
		),
		s.handleCreateBoard,
	)

	s.MCP.AddTool(
		mcp.NewTool("kanban_list_tasks",
			mcp.WithDescription("List Kanban tasks in a board, optionally filtered by status (todo, progress, review, done). Requires kanban:read scope."),
			mcp.WithReadOnlyHintAnnotation(true),
			mcp.WithString("board_id",
				mcp.Description("Optional board ID (defaults to the token's bound board or 'default')"),
			),
			mcp.WithString("status",
				mcp.Description("Optional status filter"),
				mcp.Enum("todo", "progress", "review", "done"),
			),
		),
		s.handleListTasks,
	)

	s.MCP.AddTool(
		mcp.NewTool("kanban_get_task",
			mcp.WithDescription("Get full details of a Kanban task including its comments and attached file paths. Requires kanban:read scope."),
			mcp.WithReadOnlyHintAnnotation(true),
			mcp.WithString("task_id",
				mcp.Required(),
				mcp.Description("ID of the task to fetch"),
			),
		),
		s.handleGetTask,
	)

	s.MCP.AddTool(
		mcp.NewTool("kanban_create_task",
			mcp.WithDescription("Create a new Kanban task in a board. Requires kanban:write scope."),
			mcp.WithString("board_id",
				mcp.Description("Optional board ID (defaults to the token's bound board or 'default')"),
			),
			mcp.WithString("title",
				mcp.Required(),
				mcp.Description("Short title of the task"),
			),
			mcp.WithString("description",
				mcp.Description("Detailed markdown or plain-text description"),
			),
			mcp.WithString("status",
				mcp.Description("Initial status column (default: todo)"),
				mcp.Enum("todo", "progress", "review", "done"),
			),
			mcp.WithString("priority",
				mcp.Description("Task priority (default: medium)"),
				mcp.Enum("low", "medium", "high"),
			),
			mcp.WithString("assignee",
				mcp.Description("Optional assignee name"),
			),
		),
		s.handleCreateTask,
	)

	s.MCP.AddTool(
		mcp.NewTool("kanban_update_task",
			mcp.WithDescription("Update an existing Kanban task's fields. Requires kanban:write scope."),
			mcp.WithString("task_id",
				mcp.Required(),
				mcp.Description("ID of the task to update"),
			),
			mcp.WithString("title", mcp.Description("Updated title")),
			mcp.WithString("description", mcp.Description("Updated description")),
			mcp.WithString("status",
				mcp.Description("Updated status"),
				mcp.Enum("todo", "progress", "review", "done"),
			),
			mcp.WithString("priority",
				mcp.Description("Updated priority"),
				mcp.Enum("low", "medium", "high"),
			),
			mcp.WithString("assignee", mcp.Description("Updated assignee")),
		),
		s.handleUpdateTask,
	)

	s.MCP.AddTool(
		mcp.NewTool("kanban_move_task",
			mcp.WithDescription("Move a Kanban task to another status column and optional position. Requires kanban:write scope."),
			mcp.WithString("task_id",
				mcp.Required(),
				mcp.Description("ID of the task to move"),
			),
			mcp.WithString("status",
				mcp.Required(),
				mcp.Description("Target status column"),
				mcp.Enum("todo", "progress", "review", "done"),
			),
			mcp.WithNumber("position",
				mcp.Description("Optional 1-based position within the target column"),
			),
		),
		s.handleMoveTask,
	)

	s.MCP.AddTool(
		mcp.NewTool("kanban_add_comment",
			mcp.WithDescription("Add a comment to a Kanban task. Requires kanban:write scope."),
			mcp.WithString("task_id",
				mcp.Required(),
				mcp.Description("ID of the task to comment on"),
			),
			mcp.WithString("content",
				mcp.Required(),
				mcp.Description("Comment text"),
			),
		),
		s.handleAddComment,
	)

	// --- Per-Board Sandboxed Storage Tools ---

	s.MCP.AddTool(
		mcp.NewTool("storage_list_files",
			mcp.WithDescription("List files and directories inside a board's sandboxed storage. Requires storage:read scope."),
			mcp.WithReadOnlyHintAnnotation(true),
			mcp.WithString("board_id",
				mcp.Description("Optional board ID (defaults to the token's bound board or 'default')"),
			),
			mcp.WithString("path",
				mcp.Description("Optional relative subdirectory path (defaults to board storage root)"),
			),
		),
		s.handleListFiles,
	)

	s.MCP.AddTool(
		mcp.NewTool("storage_read_file",
			mcp.WithDescription("Read the text content of a file inside a board's sandboxed storage. Requires storage:read scope."),
			mcp.WithReadOnlyHintAnnotation(true),
			mcp.WithString("board_id",
				mcp.Description("Optional board ID (defaults to the token's bound board or 'default')"),
			),
			mcp.WithString("path",
				mcp.Required(),
				mcp.Description("Relative path of the file inside board storage"),
			),
		),
		s.handleReadFile,
	)

	s.MCP.AddTool(
		mcp.NewTool("storage_write_file",
			mcp.WithDescription("Create or overwrite a file inside a board's sandboxed storage (subject to workspace quota). Requires storage:write scope."),
			mcp.WithString("board_id",
				mcp.Description("Optional board ID (defaults to the token's bound board or 'default')"),
			),
			mcp.WithString("path",
				mcp.Required(),
				mcp.Description("Relative path of the file to write"),
			),
			mcp.WithString("content",
				mcp.Required(),
				mcp.Description("File content to write"),
			),
		),
		s.handleWriteFile,
	)

	s.MCP.AddTool(
		mcp.NewTool("storage_delete_file",
			mcp.WithDescription("Delete a file or directory inside a board's sandboxed storage. Requires storage:write scope."),
			mcp.WithDestructiveHintAnnotation(true),
			mcp.WithString("board_id",
				mcp.Description("Optional board ID (defaults to the token's bound board or 'default')"),
			),
			mcp.WithString("path",
				mcp.Required(),
				mcp.Description("Relative path of the file or directory to delete"),
			),
		),
		s.handleDeleteFile,
	)
}

func (s *Server) handleListBoards(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if _, err := auth.RequireScope(ctx, auth.ScopeKanbanRead); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	boards, err := s.kanban.ListBoards(ctx)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return jsonResult(map[string]any{
		"boards": boards,
		"count":  len(boards),
	})
}

func (s *Server) handleCreateBoard(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if _, err := auth.RequireScope(ctx, auth.ScopeKanbanWrite); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	name, err := req.RequireString("name")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	board, err := s.kanban.CreateBoard(ctx, service.CreateBoardInput{
		ID:          req.GetString("id", ""),
		Name:        name,
		Description: req.GetString("description", ""),
	})
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return jsonResult(board)
}

func (s *Server) handleListTasks(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if _, err := auth.RequireScope(ctx, auth.ScopeKanbanRead); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	boardID := req.GetString("board_id", "")
	status := domain.TaskStatus(req.GetString("status", ""))
	tasks, err := s.kanban.ListTasks(ctx, boardID, status)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return jsonResult(map[string]any{
		"tasks": tasks,
		"count": len(tasks),
	})
}

func (s *Server) handleGetTask(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if _, err := auth.RequireScope(ctx, auth.ScopeKanbanRead); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	taskID, err := req.RequireString("task_id")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	task, err := s.kanban.GetTask(ctx, taskID)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return jsonResult(task)
}

func (s *Server) handleCreateTask(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if _, err := auth.RequireScope(ctx, auth.ScopeKanbanWrite); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	title, err := req.RequireString("title")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	task, err := s.kanban.CreateTask(ctx, service.CreateTaskInput{
		BoardID:     req.GetString("board_id", ""),
		Title:       title,
		Description: req.GetString("description", ""),
		Status:      domain.TaskStatus(req.GetString("status", "")),
		Priority:    domain.TaskPriority(req.GetString("priority", "")),
		Assignee:    req.GetString("assignee", ""),
	})
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return jsonResult(task)
}

func (s *Server) handleUpdateTask(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if _, err := auth.RequireScope(ctx, auth.ScopeKanbanWrite); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	taskID, err := req.RequireString("task_id")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	args := req.GetArguments()
	in := service.UpdateTaskInput{ID: taskID}
	if v, ok := args["title"].(string); ok {
		in.Title = &v
	}
	if v, ok := args["description"].(string); ok {
		in.Description = &v
	}
	if v, ok := args["status"].(string); ok {
		st := domain.TaskStatus(v)
		in.Status = &st
	}
	if v, ok := args["priority"].(string); ok {
		pr := domain.TaskPriority(v)
		in.Priority = &pr
	}
	if v, ok := args["assignee"].(string); ok {
		in.Assignee = &v
	}

	task, err := s.kanban.UpdateTask(ctx, in)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return jsonResult(task)
}

func (s *Server) handleMoveTask(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if _, err := auth.RequireScope(ctx, auth.ScopeKanbanWrite); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	taskID, err := req.RequireString("task_id")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	statusStr, err := req.RequireString("status")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	pos := req.GetInt("position", 0)
	task, err := s.kanban.MoveTask(ctx, taskID, domain.TaskStatus(statusStr), pos)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return jsonResult(task)
}

func (s *Server) handleAddComment(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if _, err := auth.RequireScope(ctx, auth.ScopeKanbanWrite); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	taskID, err := req.RequireString("task_id")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	content, err := req.RequireString("content")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	comment, err := s.kanban.AddComment(ctx, taskID, content)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return jsonResult(comment)
}

func (s *Server) handleListFiles(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if _, err := auth.RequireScope(ctx, auth.ScopeStorageRead); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	boardID := req.GetString("board_id", "")
	dir := req.GetString("path", "")
	files, err := s.storage.ListFiles(ctx, boardID, dir)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	stats, _ := s.storage.Stats(ctx, boardID)
	return jsonResult(map[string]any{
		"files": files,
		"stats": stats,
	})
}

func (s *Server) handleReadFile(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if _, err := auth.RequireScope(ctx, auth.ScopeStorageRead); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	boardID := req.GetString("board_id", "")
	p, err := req.RequireString("path")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	data, err := s.storage.ReadFile(ctx, boardID, p)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return mcp.NewToolResultText(string(data)), nil
}

func (s *Server) handleWriteFile(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if _, err := auth.RequireScope(ctx, auth.ScopeStorageWrite); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	boardID := req.GetString("board_id", "")
	p, err := req.RequireString("path")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	content, err := req.RequireString("content")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	entry, err := s.storage.WriteFile(ctx, boardID, p, []byte(content))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return jsonResult(entry)
}

func (s *Server) handleDeleteFile(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if _, err := auth.RequireScope(ctx, auth.ScopeStorageWrite); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	boardID := req.GetString("board_id", "")
	p, err := req.RequireString("path")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if err := s.storage.DeleteFile(ctx, boardID, p); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return jsonResult(map[string]any{
		"deleted": p,
	})
}

func jsonResult(v any) (*mcp.CallToolResult, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("marshal response: %v", err)), nil
	}
	return mcp.NewToolResultText(string(b)), nil
}
