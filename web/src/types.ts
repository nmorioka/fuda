export type TaskStatus = 'todo' | 'progress' | 'review' | 'done';
export type TaskPriority = 'low' | 'medium' | 'high';
export type ActorType = 'human' | 'agent';

export interface Board {
  id: string;
  name: string;
  description: string;
  task_count: number;
  created_at: string;
  updated_at: string;
}

export interface Task {
  id: string;
  board_id: string;
  title: string;
  description: string;
  status: TaskStatus;
  priority: TaskPriority;
  assignee: string;
  position: number;
  created_by: string;
  creator_type: ActorType;
  comment_count: number;
  attachment_count: number;
  created_at: string;
  updated_at: string;
}

export interface Comment {
  id: string;
  task_id: string;
  author_type: ActorType;
  author_name: string;
  content: string;
  created_at: string;
}

export interface Attachment {
  id: string;
  task_id: string;
  file_path: string;
  file_name: string;
  mime_type: string;
  size: number;
  uploaded_by: string;
  uploader_type: ActorType;
  created_at: string;
}

export interface TaskWithComments extends Task {
  comments: Comment[];
  attachments: Attachment[];
}

export interface AuditLog {
  id: number;
  board_id: string;
  actor_type: ActorType;
  actor_name: string;
  action: string;
  target_type: string;
  target_id: string;
  summary: string;
  metadata: string;
  created_at: string;
}

export interface FileEntry {
  path: string;
  name: string;
  is_dir: boolean;
  size: number;
  mod_time: string;
}

export interface StorageStats {
  board_id: string;
  used_bytes: number;
  total_used_bytes: number;
  quota_bytes: number;
  file_count: number;
}

export interface FileContent {
  path: string;
  size: number;
  is_text: boolean;
  content?: string;
}

export interface TokenSummary {
  name: string;
  actor_type: ActorType;
  scopes: string[];
  boards: string[];
  prefix: string;
}

export interface ServerInfo {
  name: string;
  version: string;
  tenant_id: string;
  actor: {
    name: string;
    type: ActorType;
    scopes: string[];
    boards?: string[];
  };
  mcp: {
    streamable_http: string;
    sse: string;
  };
  tokens: TokenSummary[];
}

export interface RealtimeEvent {
  type: string;
  tenant_id: string;
  board_id: string;
  actor_type: ActorType;
  actor_name: string;
  target_type: string;
  target_id: string;
  summary: string;
  timestamp: string;
}
