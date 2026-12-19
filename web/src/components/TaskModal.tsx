import {
  useEffect,
  useRef,
  useState,
  type ChangeEvent,
  type ClipboardEvent,
  type DragEvent,
  type FormEvent,
} from 'react';
import {
  Bot,
  Download,
  ExternalLink,
  FileText,
  Paperclip,
  Send,
  Trash2,
  UploadCloud,
  User,
  X,
} from 'lucide-react';
import { api, formatBytes, formatRelativeTime } from '../api';
import type { Attachment, TaskPriority, TaskStatus, TaskWithComments } from '../types';

interface TaskModalProps {
  mode: 'create' | 'edit';
  boardId: string;
  initialStatus?: TaskStatus;
  taskId?: string;
  refreshSignal: number;
  onClose: () => void;
  onChanged: () => void;
}

function isImageMime(mime: string, name: string): boolean {
  if (mime.startsWith('image/') && mime !== 'image/svg+xml') return true;
  return /\.(png|jpe?g|gif|webp|avif|bmp)$/i.test(name);
}

function isPdfMime(mime: string, name: string): boolean {
  return mime === 'application/pdf' || /\.pdf$/i.test(name);
}

export function TaskModal({
  mode,
  boardId,
  initialStatus = 'todo',
  taskId,
  refreshSignal,
  onClose,
  onChanged,
}: TaskModalProps) {
  const [loading, setLoading] = useState(mode === 'edit');
  const [saving, setSaving] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [draggingFiles, setDraggingFiles] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const [detail, setDetail] = useState<TaskWithComments | null>(null);
  const [title, setTitle] = useState('');
  const [description, setDescription] = useState('');
  const [status, setStatus] = useState<TaskStatus>(initialStatus);
  const [priority, setPriority] = useState<TaskPriority>('medium');
  const [assignee, setAssignee] = useState('');

  // Pending files queued during task creation (uploaded right after task is created).
  const [pendingFiles, setPendingFiles] = useState<File[]>([]);
  const fileInputRef = useRef<HTMLInputElement | null>(null);

  const [commentText, setCommentText] = useState('');
  const [postingComment, setPostingComment] = useState(false);

  const refreshDetail = async (id: string) => {
    const fresh = await api.getTask(id);
    setDetail(fresh);
    return fresh;
  };

  useEffect(() => {
    if (mode !== 'edit' || !taskId) return;
    let active = true;
    api
      .getTask(taskId)
      .then((data) => {
        if (!active) return;
        setDetail(data);
        setTitle(data.title);
        setDescription(data.description);
        setStatus(data.status);
        setPriority(data.priority);
        setAssignee(data.assignee);
        setLoading(false);
      })
      .catch((err) => {
        if (!active) return;
        setError(err instanceof Error ? err.message : 'Failed to load task');
        setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [mode, taskId, refreshSignal]);

  const handleFilesSelected = async (incoming: File[]) => {
    if (incoming.length === 0) return;
    setError(null);

    if (mode === 'create') {
      setPendingFiles((prev) => [...prev, ...incoming]);
      return;
    }

    if (!taskId) return;
    setUploading(true);
    try {
      await api.uploadAttachments(taskId, incoming);
      await refreshDetail(taskId);
      onChanged();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to upload file');
    } finally {
      setUploading(false);
    }
  };

  const handleFileInput = (e: ChangeEvent<HTMLInputElement>) => {
    const list = e.target.files ? Array.from(e.target.files) : [];
    e.target.value = '';
    void handleFilesSelected(list);
  };

  const handleDrop = (e: DragEvent) => {
    e.preventDefault();
    e.stopPropagation();
    setDraggingFiles(false);
    const list = e.dataTransfer.files ? Array.from(e.dataTransfer.files) : [];
    void handleFilesSelected(list);
  };

  const handleDragOver = (e: DragEvent) => {
    e.preventDefault();
    e.stopPropagation();
    if (!draggingFiles) setDraggingFiles(true);
  };

  const handleDragLeave = (e: DragEvent) => {
    e.preventDefault();
    e.stopPropagation();
    setDraggingFiles(false);
  };

  const handlePaste = (e: ClipboardEvent) => {
    const items = e.clipboardData?.items;
    if (!items) return;
    const files: File[] = [];
    for (const item of Array.from(items)) {
      if (item.kind === 'file') {
        const f = item.getAsFile();
        if (f) files.push(f);
      }
    }
    if (files.length > 0) {
      void handleFilesSelected(files);
    }
  };

  const handleDeleteAttachment = async (att: Attachment) => {
    if (!taskId) return;
    if (!window.confirm(`Remove attachment "${att.file_name}"?`)) return;
    setError(null);
    try {
      await api.deleteAttachment(taskId, att.id);
      await refreshDetail(taskId);
      onChanged();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to delete attachment');
    }
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (!title.trim()) {
      setError('Title is required');
      return;
    }
    setSaving(true);
    setError(null);
    try {
      if (mode === 'create') {
        const created = await api.createTask({
          board_id: boardId,
          title: title.trim(),
          description,
          status,
          priority,
          assignee: assignee.trim(),
        });
        if (pendingFiles.length > 0) {
          await api.uploadAttachments(created.id, pendingFiles);
        }
        onChanged();
        onClose();
      } else if (taskId) {
        await api.updateTask(taskId, {
          title: title.trim(),
          description,
          status,
          priority,
          assignee: assignee.trim(),
        });
        onChanged();
        onClose();
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save task');
    } finally {
      setSaving(false);
    }
  };

  const handleDelete = async () => {
    if (!taskId) return;
    if (!window.confirm('Delete this task, its comments, and its attachments?')) return;
    setSaving(true);
    try {
      await api.deleteTask(taskId);
      onChanged();
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to delete task');
      setSaving(false);
    }
  };

  const handleAddComment = async (e: FormEvent) => {
    e.preventDefault();
    if (!taskId || !commentText.trim()) return;
    setPostingComment(true);
    setError(null);
    try {
      await api.addComment(taskId, commentText.trim());
      setCommentText('');
      await refreshDetail(taskId);
      onChanged();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to add comment');
    } finally {
      setPostingComment(false);
    }
  };

  const attachments = detail?.attachments ?? [];

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/40 p-4 backdrop-blur-xs"
      onClick={onClose}
    >
      <div
        className="flex max-h-[90vh] w-full max-w-2xl flex-col overflow-hidden rounded-2xl bg-white shadow-2xl"
        onClick={(e) => e.stopPropagation()}
        onPaste={handlePaste}
      >
        <div className="flex items-center justify-between border-b border-slate-200 px-5 py-4">
          <div className="flex items-center gap-2">
            <h2 className="text-base font-semibold text-slate-900">
              {mode === 'create' ? 'New Task' : 'Task Details'}
            </h2>
            {detail && (
              <span className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[11px] text-slate-500">
                {detail.id.slice(0, 8)}
              </span>
            )}
          </div>
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg p-1 text-slate-400 hover:bg-slate-100 hover:text-slate-600"
          >
            <X className="h-5 w-5" />
          </button>
        </div>

        <div className="overflow-y-auto px-5 py-4">
          {error && (
            <div className="mb-4 rounded-xl border border-rose-200 bg-rose-50 px-3 py-2 text-sm text-rose-700">
              {error}
            </div>
          )}

          {loading ? (
            <div className="py-12 text-center text-sm text-slate-400">Loading task...</div>
          ) : (
            <form onSubmit={(e) => void handleSubmit(e)} className="space-y-4">
              <div>
                <label className="mb-1 block text-xs font-medium text-slate-600">Title</label>
                <input
                  type="text"
                  value={title}
                  onChange={(e) => setTitle(e.target.value)}
                  placeholder="e.g. Implement parser for incoming reports"
                  className="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm text-slate-900 focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
                  required
                />
              </div>

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                <div>
                  <label className="mb-1 block text-xs font-medium text-slate-600">Status</label>
                  <select
                    value={status}
                    onChange={(e) => setStatus(e.target.value as TaskStatus)}
                    className="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-sm text-slate-900 focus:border-indigo-500 focus:outline-none"
                  >
                    <option value="todo">To Do</option>
                    <option value="progress">In Progress</option>
                    <option value="review">Review</option>
                    <option value="done">Done</option>
                  </select>
                </div>

                <div>
                  <label className="mb-1 block text-xs font-medium text-slate-600">Priority</label>
                  <select
                    value={priority}
                    onChange={(e) => setPriority(e.target.value as TaskPriority)}
                    className="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-sm text-slate-900 focus:border-indigo-500 focus:outline-none"
                  >
                    <option value="low">Low</option>
                    <option value="medium">Medium</option>
                    <option value="high">High</option>
                  </select>
                </div>

                <div>
                  <label className="mb-1 block text-xs font-medium text-slate-600">Assignee</label>
                  <input
                    type="text"
                    value={assignee}
                    onChange={(e) => setAssignee(e.target.value)}
                    placeholder="e.g. claude-agent"
                    className="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm text-slate-900 focus:border-indigo-500 focus:outline-none"
                  />
                </div>
              </div>

              <div>
                <label className="mb-1 block text-xs font-medium text-slate-600">Description</label>
                <textarea
                  rows={4}
                  value={description}
                  onChange={(e) => setDescription(e.target.value)}
                  placeholder="Context, acceptance criteria, or file references..."
                  className="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm text-slate-900 focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
                />
              </div>

              {/* Attachments section (available in both create & edit modes) */}
              <div>
                <div className="mb-1.5 flex items-center justify-between">
                  <label className="inline-flex items-center gap-1.5 text-xs font-medium text-slate-600">
                    <Paperclip className="h-3.5 w-3.5" />
                    Attachments
                    {mode === 'edit'
                      ? ` (${attachments.length})`
                      : pendingFiles.length > 0
                        ? ` (${pendingFiles.length} queued)`
                        : ''}
                  </label>
                  <span className="text-[11px] text-slate-400">
                    Images, PDFs, or any file · paste screenshots with Ctrl/Cmd+V
                  </span>
                </div>

                <div
                  onDragOver={handleDragOver}
                  onDragLeave={handleDragLeave}
                  onDrop={handleDrop}
                  onClick={() => fileInputRef.current?.click()}
                  className={`flex cursor-pointer flex-col items-center justify-center rounded-xl border-2 border-dashed px-4 py-4 text-center transition ${
                    draggingFiles
                      ? 'border-indigo-500 bg-indigo-50/70 text-indigo-700'
                      : 'border-slate-200 bg-slate-50/60 text-slate-500 hover:border-indigo-300 hover:bg-indigo-50/30'
                  }`}
                >
                  <UploadCloud className="mb-1 h-5 w-5 text-indigo-500" />
                  <p className="text-xs font-medium">
                    {uploading
                      ? 'Uploading...'
                      : 'Drag & drop files here, or click to select'}
                  </p>
                  <input
                    ref={fileInputRef}
                    type="file"
                    multiple
                    className="hidden"
                    onChange={handleFileInput}
                  />
                </div>

                {mode === 'create' && pendingFiles.length > 0 && (
                  <div className="mt-2 space-y-1.5">
                    {pendingFiles.map((f, idx) => (
                      <div
                        key={`${f.name}-${idx}`}
                        className="flex items-center justify-between rounded-lg border border-slate-200 bg-slate-50 px-3 py-1.5 text-xs"
                      >
                        <div className="flex min-w-0 items-center gap-2">
                          <Paperclip className="h-3.5 w-3.5 shrink-0 text-slate-400" />
                          <span className="truncate font-medium text-slate-700">{f.name}</span>
                          <span className="text-slate-400">{formatBytes(f.size)}</span>
                        </div>
                        <button
                          type="button"
                          onClick={() =>
                            setPendingFiles((prev) => prev.filter((_, i) => i !== idx))
                          }
                          className="rounded p-0.5 text-slate-400 hover:text-rose-600"
                        >
                          <X className="h-3.5 w-3.5" />
                        </button>
                      </div>
                    ))}
                  </div>
                )}

                {mode === 'edit' && attachments.length > 0 && (
                  <div className="mt-2.5 grid grid-cols-1 gap-2 sm:grid-cols-2">
                    {attachments.map((att) => {
                      const attBoardId = detail?.board_id ?? boardId;
                      const img = isImageMime(att.mime_type, att.file_name);
                      const pdf = isPdfMime(att.mime_type, att.file_name);
                      const previewHref = api.previewUrl(attBoardId, att.file_path);
                      const downloadHref = api.downloadUrl(attBoardId, att.file_path);

                      return (
                        <div
                          key={att.id}
                          className="group overflow-hidden rounded-xl border border-slate-200 bg-white shadow-2xs"
                        >
                          {img && (
                            <a
                              href={previewHref}
                              target="_blank"
                              rel="noreferrer"
                              className="block h-32 w-full overflow-hidden bg-slate-100"
                            >
                              <img
                                src={previewHref}
                                alt={att.file_name}
                                className="h-full w-full object-cover transition group-hover:scale-[1.02]"
                              />
                            </a>
                          )}

                          <div className="flex items-center justify-between gap-2 p-2.5">
                            <div className="flex min-w-0 items-center gap-2">
                              {!img && (
                                <div
                                  className={`flex h-8 w-8 shrink-0 items-center justify-center rounded-lg ${
                                    pdf
                                      ? 'bg-rose-50 text-rose-600'
                                      : 'bg-slate-100 text-slate-500'
                                  }`}
                                >
                                  <FileText className="h-4 w-4" />
                                </div>
                              )}
                              <div className="min-w-0">
                                <div
                                  className="truncate text-xs font-medium text-slate-800"
                                  title={att.file_name}
                                >
                                  {att.file_name}
                                </div>
                                <div className="text-[11px] text-slate-400">
                                  {formatBytes(att.size)} · {att.uploaded_by}
                                </div>
                              </div>
                            </div>

                            <div className="flex shrink-0 items-center gap-0.5">
                              {(img || pdf) && (
                                <a
                                  href={previewHref}
                                  target="_blank"
                                  rel="noreferrer"
                                  className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-100 hover:text-indigo-600"
                                  title={pdf ? 'Open PDF in new tab' : 'Open full image'}
                                >
                                  <ExternalLink className="h-3.5 w-3.5" />
                                </a>
                              )}
                              <a
                                href={downloadHref}
                                className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-100 hover:text-slate-800"
                                title="Download"
                              >
                                <Download className="h-3.5 w-3.5" />
                              </a>
                              <button
                                type="button"
                                onClick={() => void handleDeleteAttachment(att)}
                                className="rounded-lg p-1.5 text-slate-400 hover:bg-rose-50 hover:text-rose-600"
                                title="Remove attachment"
                              >
                                <Trash2 className="h-3.5 w-3.5" />
                              </button>
                            </div>
                          </div>
                        </div>
                      );
                    })}
                  </div>
                )}
              </div>

              <div className="flex items-center justify-between pt-1">
                {mode === 'edit' ? (
                  <button
                    type="button"
                    onClick={() => void handleDelete()}
                    disabled={saving}
                    className="inline-flex items-center gap-1.5 rounded-xl border border-rose-200 px-3 py-2 text-xs font-medium text-rose-600 transition hover:bg-rose-50"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                    Delete Task
                  </button>
                ) : (
                  <span />
                )}

                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={onClose}
                    className="rounded-xl px-4 py-2 text-sm font-medium text-slate-600 hover:bg-slate-100"
                  >
                    Cancel
                  </button>
                  <button
                    type="submit"
                    disabled={saving || uploading}
                    className="rounded-xl bg-indigo-600 px-4 py-2 text-sm font-medium text-white shadow-xs transition hover:bg-indigo-700 disabled:opacity-50"
                  >
                    {saving ? 'Saving...' : mode === 'create' ? 'Create Task' : 'Save Changes'}
                  </button>
                </div>
              </div>
            </form>
          )}

          {mode === 'edit' && detail && (
            <div className="mt-6 border-t border-slate-200 pt-5">
              <h3 className="mb-3 text-sm font-semibold text-slate-800">
                Comments ({detail.comments.length})
              </h3>

              <div className="mb-4 space-y-2.5">
                {detail.comments.length === 0 ? (
                  <p className="text-xs text-slate-400">No comments yet.</p>
                ) : (
                  detail.comments.map((c) => {
                    const isAgent = c.author_type === 'agent';
                    return (
                      <div
                        key={c.id}
                        className={`rounded-xl border p-3 text-sm ${
                          isAgent
                            ? 'border-violet-100 bg-violet-50/40'
                            : 'border-slate-200/80 bg-slate-50/70'
                        }`}
                      >
                        <div className="mb-1 flex items-center justify-between text-xs">
                          <span
                            className={`inline-flex items-center gap-1 font-medium ${
                              isAgent ? 'text-violet-700' : 'text-sky-700'
                            }`}
                          >
                            {isAgent ? <Bot className="h-3.5 w-3.5" /> : <User className="h-3.5 w-3.5" />}
                            {c.author_name}
                            <span className="rounded bg-white/80 px-1 py-0.5 text-[10px] uppercase tracking-wide text-slate-500">
                              {c.author_type}
                            </span>
                          </span>
                          <span className="text-slate-400">{formatRelativeTime(c.created_at)}</span>
                        </div>
                        <p className="whitespace-pre-wrap text-slate-700">{c.content}</p>
                      </div>
                    );
                  })
                )}
              </div>

              <form onSubmit={(e) => void handleAddComment(e)} className="flex gap-2">
                <input
                  type="text"
                  value={commentText}
                  onChange={(e) => setCommentText(e.target.value)}
                  placeholder="Write a comment or instruction for the AI agent..."
                  className="flex-1 rounded-xl border border-slate-200 px-3 py-2 text-sm text-slate-900 focus:border-indigo-500 focus:outline-none"
                />
                <button
                  type="submit"
                  disabled={postingComment || !commentText.trim()}
                  className="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-sm font-medium text-white transition hover:bg-slate-800 disabled:opacity-40"
                >
                  <Send className="h-3.5 w-3.5" />
                  Send
                </button>
              </form>
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
