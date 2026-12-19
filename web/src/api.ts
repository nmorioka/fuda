import type {
  Attachment,
  AuditLog,
  Board,
  Comment,
  FileContent,
  FileEntry,
  ServerInfo,
  StorageStats,
  Task,
  TaskPriority,
  TaskStatus,
  TaskWithComments,
} from './types';

const TOKEN_KEY = 'fuda_api_token';
const ACTOR_KEY = 'fuda_actor_name';
const BOARD_KEY = 'fuda_active_board';

export function getSavedToken(): string {
  return localStorage.getItem(TOKEN_KEY) ?? '';
}

export function saveToken(token: string): void {
  if (token.trim()) {
    localStorage.setItem(TOKEN_KEY, token.trim());
  } else {
    localStorage.removeItem(TOKEN_KEY);
  }
}

export function getSavedActorName(): string {
  return localStorage.getItem(ACTOR_KEY) ?? 'Human';
}

export function saveActorName(name: string): void {
  localStorage.setItem(ACTOR_KEY, name.trim() || 'Human');
}

export function getSavedBoardId(): string {
  return localStorage.getItem(BOARD_KEY) ?? 'default';
}

export function saveBoardId(boardId: string): void {
  localStorage.setItem(BOARD_KEY, boardId || 'default');
}

function buildHeaders(extra?: HeadersInit): Headers {
  const headers = new Headers(extra);
  const token = getSavedToken();
  if (token) {
    headers.set('Authorization', `Bearer ${token}`);
  }
  const actor = getSavedActorName();
  if (actor) {
    headers.set('X-Fuda-Actor', actor);
  }
  return headers;
}

export class APIError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const headers = buildHeaders(init?.headers);
  if (init?.body && !(init.body instanceof FormData) && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  const res = await fetch(url, { ...init, headers });
  if (!res.ok) {
    let msg = res.statusText;
    try {
      const data = await res.json();
      if (data?.error) msg = data.error;
    } catch {
      // ignore non-json error bodies
    }
    throw new APIError(res.status, msg);
  }
  return res.json() as Promise<T>;
}

export const api = {
  getInfo: () => request<ServerInfo>('/api/info'),

  listBoards: () => request<{ boards: Board[] }>('/api/boards').then((r) => r.boards),

  createBoard: (input: { id?: string; name: string; description?: string }) =>
    request<Board>('/api/boards', {
      method: 'POST',
      body: JSON.stringify(input),
    }),

  updateBoard: (id: string, input: { name?: string; description?: string }) =>
    request<Board>(`/api/boards/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(input),
    }),

  deleteBoard: (id: string) =>
    request<{ deleted: string }>(`/api/boards/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),

  listTasks: (boardId: string, status?: TaskStatus) => {
    const sp = new URLSearchParams();
    if (boardId) sp.set('board_id', boardId);
    if (status) sp.set('status', status);
    const qs = sp.toString();
    return request<{ tasks: Task[] }>(`/api/tasks${qs ? `?${qs}` : ''}`).then((r) => r.tasks);
  },

  getTask: (id: string) => request<TaskWithComments>(`/api/tasks/${encodeURIComponent(id)}`),

  createTask: (input: {
    board_id: string;
    title: string;
    description?: string;
    status?: TaskStatus;
    priority?: TaskPriority;
    assignee?: string;
  }) =>
    request<Task>('/api/tasks', {
      method: 'POST',
      body: JSON.stringify(input),
    }),

  updateTask: (
    id: string,
    input: Partial<{
      title: string;
      description: string;
      status: TaskStatus;
      priority: TaskPriority;
      assignee: string;
    }>,
  ) =>
    request<Task>(`/api/tasks/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(input),
    }),

  moveTask: (id: string, status: TaskStatus, position = 0) =>
    request<Task>(`/api/tasks/${encodeURIComponent(id)}/move`, {
      method: 'POST',
      body: JSON.stringify({ status, position }),
    }),

  deleteTask: (id: string) =>
    request<{ deleted: string }>(`/api/tasks/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),

  addComment: (taskId: string, content: string) =>
    request<Comment>(`/api/tasks/${encodeURIComponent(taskId)}/comments`, {
      method: 'POST',
      body: JSON.stringify({ content }),
    }),

  uploadAttachments: (taskId: string, files: File[]) => {
    const form = new FormData();
    for (const file of files) {
      form.append('file', file);
    }
    return request<{ attachments: Attachment[] }>(
      `/api/tasks/${encodeURIComponent(taskId)}/attachments`,
      {
        method: 'POST',
        body: form,
      },
    ).then((r) => r.attachments);
  },

  deleteAttachment: (taskId: string, attachmentId: string) =>
    request<{ deleted: string }>(
      `/api/tasks/${encodeURIComponent(taskId)}/attachments/${encodeURIComponent(attachmentId)}`,
      {
        method: 'DELETE',
      },
    ),

  listAudit: (params?: {
    board_id?: string;
    actor_type?: string;
    target_type?: string;
    limit?: number;
  }) => {
    const sp = new URLSearchParams();
    if (params?.board_id) sp.set('board_id', params.board_id);
    if (params?.actor_type) sp.set('actor_type', params.actor_type);
    if (params?.target_type) sp.set('target_type', params.target_type);
    if (params?.limit) sp.set('limit', String(params.limit));
    const qs = sp.toString();
    return request<{ logs: AuditLog[] }>(`/api/audit${qs ? `?${qs}` : ''}`).then((r) => r.logs);
  },

  listFiles: (boardId: string, dir = '') => {
    const sp = new URLSearchParams();
    if (boardId) sp.set('board_id', boardId);
    if (dir) sp.set('path', dir);
    return request<{ files: FileEntry[]; stats: StorageStats }>(
      `/api/storage/files?${sp.toString()}`,
    );
  },

  readFile: (boardId: string, path: string) => {
    const sp = new URLSearchParams({ board_id: boardId, path });
    return request<FileContent>(`/api/storage/file?${sp.toString()}`);
  },

  writeFile: (boardId: string, path: string, content: string) =>
    request<FileEntry>('/api/storage/file', {
      method: 'PUT',
      body: JSON.stringify({ board_id: boardId, path, content }),
    }),

  uploadFile: (boardId: string, file: File, dir = '') => {
    const form = new FormData();
    form.append('board_id', boardId);
    form.append('file', file);
    if (dir) form.append('dir', dir);
    return request<FileEntry>('/api/storage/upload', {
      method: 'POST',
      body: form,
    });
  },

  deleteFile: (boardId: string, path: string) => {
    const sp = new URLSearchParams({ board_id: boardId, path });
    return request<{ deleted: string }>(`/api/storage/file?${sp.toString()}`, {
      method: 'DELETE',
    });
  },

  downloadUrl: (boardId: string, path: string) => {
    const token = getSavedToken();
    const sp = new URLSearchParams({ board_id: boardId, path, download: '1' });
    if (token) sp.set('token', token);
    return `/api/storage/file?${sp.toString()}`;
  },

  previewUrl: (boardId: string, path: string) => {
    const token = getSavedToken();
    const sp = new URLSearchParams({ board_id: boardId, path, inline: '1' });
    if (token) sp.set('token', token);
    return `/api/storage/file?${sp.toString()}`;
  },

  eventsUrl: () => {
    const token = getSavedToken();
    if (token) {
      return `/api/events?token=${encodeURIComponent(token)}`;
    }
    return '/api/events';
  },
};

export function formatBytes(bytes: number): string {
  if (bytes === 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB'];
  const i = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
  const val = bytes / Math.pow(1024, i);
  return `${val >= 10 || i === 0 ? val.toFixed(0) : val.toFixed(1)} ${units[i]}`;
}

export function formatRelativeTime(iso: string): string {
  const date = new Date(iso);
  const diffSec = Math.floor((Date.now() - date.getTime()) / 1000);
  if (diffSec < 5) return 'just now';
  if (diffSec < 60) return `${diffSec}s ago`;
  const diffMin = Math.floor(diffSec / 60);
  if (diffMin < 60) return `${diffMin}m ago`;
  const diffHr = Math.floor(diffMin / 60);
  if (diffHr < 24) return `${diffHr}h ago`;
  return date.toLocaleString();
}
