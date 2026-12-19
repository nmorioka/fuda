import { useCallback, useEffect, useState, type FormEvent } from 'react';
import { Bot, FolderKanban, KeyRound, Plus, User } from 'lucide-react';
import {
  APIError,
  api,
  getSavedActorName,
  getSavedBoardId,
  getSavedToken,
  saveActorName,
  saveBoardId,
  saveToken,
} from './api';
import { AuditLogView } from './components/AuditLogView';
import { BoardManagerModal } from './components/BoardManagerModal';
import { Header, type TabKey } from './components/Header';
import { KanbanBoard } from './components/KanbanBoard';
import { McpInfoModal } from './components/McpInfoModal';
import { StorageBrowser } from './components/StorageBrowser';
import { TaskModal } from './components/TaskModal';
import type {
  Board,
  FileEntry,
  RealtimeEvent,
  ServerInfo,
  StorageStats,
  Task,
  TaskStatus,
} from './types';

interface ToastItem {
  id: number;
  event: RealtimeEvent;
}

export default function App() {
  const [activeTab, setActiveTab] = useState<TabKey>('kanban');
  const [info, setInfo] = useState<ServerInfo | null>(null);
  const [boards, setBoards] = useState<Board[]>([]);
  const [activeBoardId, setActiveBoardId] = useState<string>(getSavedBoardId);
  const [tasks, setTasks] = useState<Task[]>([]);
  const [files, setFiles] = useState<FileEntry[]>([]);
  const [stats, setStats] = useState<StorageStats | null>(null);
  const [sseConnected, setSseConnected] = useState(false);
  const [refreshSignal, setRefreshSignal] = useState(0);

  const [actorName, setActorName] = useState(getSavedActorName);
  const [authRequired, setAuthRequired] = useState(false);
  const [tokenInput, setTokenInput] = useState(getSavedToken);
  const [globalError, setGlobalError] = useState<string | null>(null);

  const [modalState, setModalState] = useState<
    | { open: false }
    | { open: true; mode: 'create'; initialStatus: TaskStatus }
    | { open: true; mode: 'edit'; taskId: string }
  >({ open: false });
  const [boardsModalOpen, setBoardsModalOpen] = useState(false);
  const [mcpModalOpen, setMcpModalOpen] = useState(false);
  const [toasts, setToasts] = useState<ToastItem[]>([]);

  const handleSelectBoard = useCallback((boardId: string) => {
    setActiveBoardId(boardId);
    saveBoardId(boardId);
  }, []);

  const loadBoardData = useCallback(async (boardId: string) => {
    const [tasksRes, storageRes] = await Promise.all([
      api.listTasks(boardId),
      api.listFiles(boardId),
    ]);
    setTasks(tasksRes);
    setFiles(storageRes.files);
    setStats(storageRes.stats);
  }, []);

  const refreshBoards = useCallback(async (): Promise<Board[]> => {
    const list = await api.listBoards();
    setBoards(list);
    return list;
  }, []);

  const loadAll = useCallback(async () => {
    try {
      const [infoRes, boardsRes] = await Promise.all([api.getInfo(), api.listBoards()]);
      setInfo(infoRes);
      setBoards(boardsRes);

      let targetBoard = activeBoardId;
      if (!boardsRes.some((b) => b.id === targetBoard)) {
        targetBoard = boardsRes[0]?.id ?? 'default';
        setActiveBoardId(targetBoard);
        saveBoardId(targetBoard);
      }

      if (boardsRes.length > 0) {
        await loadBoardData(targetBoard);
      } else {
        setTasks([]);
        setFiles([]);
        setStats(null);
      }

      setAuthRequired(false);
      setGlobalError(null);
    } catch (err) {
      if (err instanceof APIError && err.status === 401) {
        setAuthRequired(true);
      } else {
        setGlobalError(err instanceof Error ? err.message : 'Failed to connect to server');
      }
    }
  }, [activeBoardId, loadBoardData]);

  const refreshStorage = useCallback(async () => {
    const res = await api.listFiles(activeBoardId);
    setFiles(res.files);
    setStats(res.stats);
  }, [activeBoardId]);

  const refreshTasks = useCallback(async () => {
    const [tasksRes, boardsRes] = await Promise.all([
      api.listTasks(activeBoardId),
      api.listBoards(),
    ]);
    setTasks(tasksRes);
    setBoards(boardsRes);
  }, [activeBoardId]);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  useEffect(() => {
    if (authRequired) return;
    const es = new EventSource(api.eventsUrl());

    es.addEventListener('connected', () => {
      setSseConnected(true);
    });

    es.addEventListener('update', (e) => {
      try {
        const evt = JSON.parse((e as MessageEvent).data) as RealtimeEvent;
        setRefreshSignal((n) => n + 1);

        if (evt.target_type === 'board') {
          void refreshBoards().then((list) => {
            if (evt.type === 'board.deleted' && evt.board_id === activeBoardId) {
              const fallback = list[0]?.id ?? 'default';
              handleSelectBoard(fallback);
            }
          });
        }

        if (evt.target_type === 'task' || evt.target_type === 'comment') {
          if (!evt.board_id || evt.board_id === activeBoardId) {
            void refreshTasks();
          } else {
            void refreshBoards();
          }
        }

        if (
          evt.target_type === 'file' ||
          evt.type === 'attachment.added' ||
          evt.type === 'attachment.deleted' ||
          evt.type === 'task.deleted'
        ) {
          if (!evt.board_id || evt.board_id === activeBoardId) {
            void refreshStorage();
          }
        }

        const toastId = Date.now() + Math.random();
        setToasts((prev) => [...prev.slice(-3), { id: toastId, event: evt }]);
        setTimeout(() => {
          setToasts((prev) => prev.filter((t) => t.id !== toastId));
        }, 4500);
      } catch {
        // ignore malformed event payload
      }
    });

    es.onerror = () => {
      setSseConnected(false);
    };

    return () => {
      es.close();
      setSseConnected(false);
    };
  }, [authRequired, activeBoardId, handleSelectBoard, refreshBoards, refreshStorage, refreshTasks]);

  const handleActorNameChange = (name: string) => {
    setActorName(name);
    saveActorName(name);
  };

  const handleTokenSubmit = (e: FormEvent) => {
    e.preventDefault();
    saveToken(tokenInput);
    void loadAll();
  };

  const handleMoveTask = async (taskId: string, status: TaskStatus) => {
    try {
      await api.moveTask(taskId, status);
      await refreshTasks();
    } catch (err) {
      setGlobalError(err instanceof Error ? err.message : 'Failed to move task');
    }
  };

  const activeBoard = boards.find((b) => b.id === activeBoardId) ?? null;

  if (authRequired) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-slate-50 p-4">
        <form
          onSubmit={handleTokenSubmit}
          className="w-full max-w-md space-y-4 rounded-2xl border border-slate-200 bg-white p-6 shadow-lg"
        >
          <div className="flex items-center gap-3">
            <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-indigo-600 text-white">
              <KeyRound className="h-5 w-5" />
            </div>
            <div>
              <h1 className="text-base font-semibold text-slate-900">fuda Authentication</h1>
              <p className="text-xs text-slate-500">Enter a valid Bearer API token to continue</p>
            </div>
          </div>
          <input
            type="password"
            value={tokenInput}
            onChange={(e) => setTokenInput(e.target.value)}
            placeholder="fuda_..."
            className="w-full rounded-xl border border-slate-200 px-3 py-2 font-mono text-sm focus:border-indigo-500 focus:outline-none"
            required
          />
          <button
            type="submit"
            className="w-full rounded-xl bg-indigo-600 py-2.5 text-sm font-medium text-white hover:bg-indigo-700"
          >
            Unlock Workspace
          </button>
        </form>
      </div>
    );
  }

  return (
    <div className="min-h-screen bg-slate-50 pb-16">
      <Header
        activeTab={activeTab}
        onSelectTab={setActiveTab}
        boards={boards}
        activeBoardId={activeBoardId}
        onSelectBoard={handleSelectBoard}
        onOpenBoardsModal={() => setBoardsModalOpen(true)}
        sseConnected={sseConnected}
        taskCount={tasks.length}
        fileCount={stats?.file_count ?? 0}
        actorName={actorName}
        onActorNameChange={handleActorNameChange}
        onOpenMcpModal={() => setMcpModalOpen(true)}
        info={info}
      />

      <main className="mx-auto max-w-7xl px-4 py-6 sm:px-6">
        {globalError && (
          <div className="mb-4 rounded-xl border border-rose-200 bg-rose-50 px-4 py-2.5 text-sm text-rose-700">
            {globalError}
          </div>
        )}

        {activeTab === 'kanban' && (
          <div className="space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <div className="flex items-center gap-2">
                  <h2 className="text-lg font-semibold tracking-tight text-slate-900">
                    {activeBoard?.name ?? 'Main Board'}
                  </h2>
                  <span className="rounded-md bg-slate-200/70 px-1.5 py-0.5 font-mono text-[11px] text-slate-600">
                    {activeBoardId}
                  </span>
                </div>
                <p className="text-xs text-slate-500">
                  {activeBoard?.description ||
                    'Drag tasks between columns or watch AI agents update them live via MCP'}
                </p>
              </div>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => setBoardsModalOpen(true)}
                  className="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3.5 py-2 text-xs font-medium text-slate-700 transition hover:bg-slate-50"
                >
                  <FolderKanban className="h-3.5 w-3.5 text-indigo-600" />
                  Boards
                </button>
                <button
                  type="button"
                  onClick={() =>
                    setModalState({ open: true, mode: 'create', initialStatus: 'todo' })
                  }
                  className="inline-flex items-center gap-1.5 rounded-xl bg-indigo-600 px-4 py-2 text-sm font-medium text-white shadow-xs transition hover:bg-indigo-700"
                >
                  <Plus className="h-4 w-4" />
                  New Task
                </button>
              </div>
            </div>

            <KanbanBoard
              tasks={tasks}
              onCreateTask={(status) =>
                setModalState({ open: true, mode: 'create', initialStatus: status })
              }
              onSelectTask={(task) =>
                setModalState({ open: true, mode: 'edit', taskId: task.id })
              }
              onMoveTask={handleMoveTask}
            />
          </div>
        )}

        {activeTab === 'storage' && (
          <StorageBrowser
            boardId={activeBoardId}
            boardName={activeBoard?.name ?? activeBoardId}
            files={files}
            stats={stats}
            refreshSignal={refreshSignal}
            onRefresh={refreshStorage}
          />
        )}

        {activeTab === 'audit' && (
          <AuditLogView
            activeBoardId={activeBoardId}
            boards={boards}
            refreshSignal={refreshSignal}
          />
        )}
      </main>

      {modalState.open && (
        <TaskModal
          mode={modalState.mode}
          boardId={activeBoardId}
          initialStatus={modalState.mode === 'create' ? modalState.initialStatus : undefined}
          taskId={modalState.mode === 'edit' ? modalState.taskId : undefined}
          refreshSignal={refreshSignal}
          onClose={() => setModalState({ open: false })}
          onChanged={() => {
            void refreshTasks();
            void refreshStorage();
            setRefreshSignal((n) => n + 1);
          }}
        />
      )}

      {boardsModalOpen && (
        <BoardManagerModal
          boards={boards}
          activeBoardId={activeBoardId}
          onSelectBoard={handleSelectBoard}
          onChanged={async () => {
            await refreshBoards();
            setRefreshSignal((n) => n + 1);
          }}
          onClose={() => setBoardsModalOpen(false)}
        />
      )}

      {mcpModalOpen && <McpInfoModal info={info} onClose={() => setMcpModalOpen(false)} />}

      {/* Real-time SSE activity toasts */}
      <div className="pointer-events-none fixed right-4 bottom-4 z-40 flex w-80 flex-col gap-2">
        {toasts.map(({ id, event }) => {
          const isAgent = event.actor_type === 'agent';
          return (
            <div
              key={id}
              className="pointer-events-auto flex items-start gap-2.5 rounded-xl border border-slate-200 bg-white/95 p-3 shadow-lg backdrop-blur"
            >
              <div
                className={`mt-0.5 flex h-6 w-6 shrink-0 items-center justify-center rounded-full ${
                  isAgent ? 'bg-violet-100 text-violet-700' : 'bg-sky-100 text-sky-700'
                }`}
              >
                {isAgent ? <Bot className="h-3.5 w-3.5" /> : <User className="h-3.5 w-3.5" />}
              </div>
              <div className="min-w-0 flex-1 text-xs">
                <div className="flex items-center gap-1.5">
                  <span className="font-semibold text-slate-900">{event.actor_name}</span>
                  {event.board_id && (
                    <span className="rounded bg-indigo-50 px-1 py-0.5 font-mono text-[10px] text-indigo-600">
                      {event.board_id}
                    </span>
                  )}
                  <span className="rounded bg-slate-100 px-1 py-0.5 font-mono text-[10px] text-slate-500">
                    {event.type}
                  </span>
                </div>
                <p className="mt-0.5 truncate text-slate-600">{event.summary}</p>
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
}
