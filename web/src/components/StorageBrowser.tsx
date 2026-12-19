import { useEffect, useRef, useState, type ChangeEvent, type FormEvent } from 'react';
import {
  Download,
  FileCode2,
  FilePlus2,
  Folder,
  HardDrive,
  RefreshCw,
  Save,
  Trash2,
  Upload,
} from 'lucide-react';
import { api, formatBytes, formatRelativeTime } from '../api';
import type { FileEntry, StorageStats } from '../types';

interface StorageBrowserProps {
  boardId: string;
  boardName: string;
  files: FileEntry[];
  stats: StorageStats | null;
  refreshSignal: number;
  onRefresh: () => Promise<void>;
}

export function StorageBrowser({
  boardId,
  boardName,
  files,
  stats,
  refreshSignal,
  onRefresh,
}: StorageBrowserProps) {
  const [selectedPath, setSelectedPath] = useState<string | null>(null);
  const [content, setContent] = useState('');
  const [savedContent, setSavedContent] = useState('');
  const [isText, setIsText] = useState(true);
  const [fileSize, setFileSize] = useState(0);
  const [loadingFile, setLoadingFile] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const [creating, setCreating] = useState(false);
  const [newFilePath, setNewFilePath] = useState('');
  const [search, setSearch] = useState('');
  const fileInputRef = useRef<HTMLInputElement | null>(null);

  const isDirty = selectedPath !== null && isText && content !== savedContent;

  useEffect(() => {
    // Clear selected file when switching boards.
    setSelectedPath(null);
    setContent('');
    setSavedContent('');
    setError(null);
  }, [boardId]);

  const loadFile = async (path: string) => {
    setLoadingFile(true);
    setError(null);
    const isImageOrPdf = /\.(png|jpe?g|gif|webp|avif|bmp|pdf)$/i.test(path);
    if (isImageOrPdf) {
      const entry = files.find((f) => f.path === path);
      setSelectedPath(path);
      setIsText(false);
      setFileSize(entry?.size ?? 0);
      setContent('');
      setSavedContent('');
      setLoadingFile(false);
      return;
    }
    try {
      const data = await api.readFile(boardId, path);
      setSelectedPath(path);
      setIsText(data.is_text);
      setFileSize(data.size);
      const text = data.content ?? '';
      setContent(text);
      setSavedContent(text);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load file');
    } finally {
      setLoadingFile(false);
    }
  };

  useEffect(() => {
    if (!selectedPath) return;
    const stillExists = files.some((f) => !f.is_dir && f.path === selectedPath);
    if (!stillExists) {
      setSelectedPath(null);
      setContent('');
      setSavedContent('');
      return;
    }
    if (!isDirty) {
      void loadFile(selectedPath);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [refreshSignal]);

  const handleSave = async () => {
    if (!selectedPath) return;
    setSaving(true);
    setError(null);
    try {
      const entry = await api.writeFile(boardId, selectedPath, content);
      setSavedContent(content);
      setFileSize(entry.size);
      await onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save file');
    } finally {
      setSaving(false);
    }
  };

  const handleCreateFile = async (e: FormEvent) => {
    e.preventDefault();
    const cleaned = newFilePath.trim().replace(/^\/+/, '');
    if (!cleaned) return;
    setError(null);
    try {
      await api.writeFile(boardId, cleaned, '');
      setNewFilePath('');
      setCreating(false);
      await onRefresh();
      await loadFile(cleaned);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to create file');
    }
  };

  const handleUpload = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    setError(null);
    try {
      const entry = await api.uploadFile(boardId, file);
      await onRefresh();
      await loadFile(entry.path);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to upload file');
    }
  };

  const handleDelete = async (targetPath: string) => {
    if (!window.confirm(`Delete "${targetPath}"?`)) return;
    setError(null);
    try {
      await api.deleteFile(boardId, targetPath);
      if (selectedPath === targetPath) {
        setSelectedPath(null);
        setContent('');
        setSavedContent('');
      }
      await onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to delete');
    }
  };

  const workspaceUsed = stats?.total_used_bytes ?? stats?.used_bytes ?? 0;
  const usedPct =
    stats && stats.quota_bytes > 0
      ? Math.min(100, (workspaceUsed / stats.quota_bytes) * 100)
      : 0;

  const visibleFiles = files.filter((f) =>
    search.trim() ? f.path.toLowerCase().includes(search.trim().toLowerCase()) : true,
  );

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-4 rounded-2xl border border-slate-200 bg-white p-4 shadow-2xs">
        <div className="flex items-center gap-3">
          <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-indigo-50 text-indigo-600">
            <HardDrive className="h-5 w-5" />
          </div>
          <div>
            <div className="flex flex-wrap items-center gap-2 text-sm font-semibold text-slate-900">
              <span>{boardName} Storage</span>
              <span className="rounded bg-indigo-50 px-1.5 py-0.5 font-mono text-[11px] font-medium text-indigo-700">
                storage/{boardId}/
              </span>
              <span className="rounded bg-emerald-50 px-1.5 py-0.5 font-mono text-[11px] font-medium text-emerald-700">
                os.Root
              </span>
            </div>
            <p className="text-xs text-slate-500">
              {stats
                ? `Board: ${formatBytes(stats.used_bytes)} (${stats.file_count} files) · Workspace: ${formatBytes(workspaceUsed)} / ${formatBytes(stats.quota_bytes)}`
                : 'Loading storage stats...'}
            </p>
          </div>
        </div>

        <div className="flex flex-1 items-center gap-4 sm:max-w-xs">
          <div className="h-2.5 flex-1 overflow-hidden rounded-full bg-slate-100">
            <div
              className={`h-full rounded-full transition-all ${
                usedPct > 90 ? 'bg-rose-500' : usedPct > 70 ? 'bg-amber-500' : 'bg-indigo-600'
              }`}
              style={{ width: `${Math.max(usedPct, stats && stats.used_bytes > 0 ? 2 : 0)}%` }}
            />
          </div>
          <span className="w-12 text-right font-mono text-xs text-slate-600">
            {usedPct.toFixed(1)}%
          </span>
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => setCreating((v) => !v)}
            className="inline-flex items-center gap-1.5 rounded-xl bg-indigo-600 px-3 py-2 text-xs font-medium text-white shadow-xs transition hover:bg-indigo-700"
          >
            <FilePlus2 className="h-3.5 w-3.5" />
            New File
          </button>
          <button
            type="button"
            onClick={() => fileInputRef.current?.click()}
            className="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-700 transition hover:bg-slate-50"
          >
            <Upload className="h-3.5 w-3.5" />
            Upload
          </button>
          <input ref={fileInputRef} type="file" className="hidden" onChange={(e) => void handleUpload(e)} />
          <button
            type="button"
            onClick={() => void onRefresh()}
            className="rounded-xl border border-slate-200 bg-white p-2 text-slate-500 transition hover:bg-slate-50 hover:text-slate-900"
            title="Refresh file list"
          >
            <RefreshCw className="h-3.5 w-3.5" />
          </button>
        </div>
      </div>

      {error && (
        <div className="rounded-xl border border-rose-200 bg-rose-50 px-4 py-2.5 text-sm text-rose-700">
          {error}
        </div>
      )}

      {creating && (
        <form
          onSubmit={(e) => void handleCreateFile(e)}
          className="flex flex-wrap items-center gap-2 rounded-2xl border border-indigo-200 bg-indigo-50/50 p-3"
        >
          <input
            type="text"
            value={newFilePath}
            onChange={(e) => setNewFilePath(e.target.value)}
            placeholder="Relative path, e.g. notes/spec.md"
            className="min-w-[16rem] flex-1 rounded-xl border border-slate-200 bg-white px-3 py-2 font-mono text-xs text-slate-900 focus:border-indigo-500 focus:outline-none"
            autoFocus
          />
          <button
            type="submit"
            className="rounded-xl bg-indigo-600 px-4 py-2 text-xs font-medium text-white hover:bg-indigo-700"
          >
            Create
          </button>
          <button
            type="button"
            onClick={() => setCreating(false)}
            className="rounded-xl px-3 py-2 text-xs font-medium text-slate-600 hover:bg-white"
          >
            Cancel
          </button>
        </form>
      )}

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-12">
        <div className="flex flex-col overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-2xs lg:col-span-4">
          <div className="border-b border-slate-100 p-3">
            <input
              type="text"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Filter files..."
              className="w-full rounded-xl border border-slate-200 bg-slate-50 px-3 py-1.5 text-xs text-slate-800 focus:border-indigo-400 focus:bg-white focus:outline-none"
            />
          </div>

          <div className="max-h-[32rem] flex-1 divide-y divide-slate-100 overflow-y-auto">
            {visibleFiles.length === 0 ? (
              <div className="p-8 text-center text-xs text-slate-400">
                No files in sandbox yet. Create a file or let an AI agent write via MCP.
              </div>
            ) : (
              visibleFiles.map((entry) => {
                const selected = selectedPath === entry.path;
                return (
                  <div
                    key={entry.path}
                    onClick={() => {
                      if (!entry.is_dir) void loadFile(entry.path);
                    }}
                    className={`group flex items-center justify-between gap-2 px-3.5 py-2.5 text-xs transition ${
                      entry.is_dir
                        ? 'bg-slate-50/70 text-slate-500'
                        : selected
                          ? 'cursor-pointer bg-indigo-50/80 text-indigo-900'
                          : 'cursor-pointer hover:bg-slate-50'
                    }`}
                  >
                    <div className="flex min-w-0 items-center gap-2">
                      {entry.is_dir ? (
                        <Folder className="h-4 w-4 shrink-0 text-amber-500" />
                      ) : (
                        <FileCode2 className="h-4 w-4 shrink-0 text-slate-400" />
                      )}
                      <div className="min-w-0">
                        <div className="truncate font-mono text-xs font-medium">{entry.path}</div>
                        <div className="text-[11px] text-slate-400">
                          {entry.is_dir ? 'Directory' : formatBytes(entry.size)} ·{' '}
                          {formatRelativeTime(entry.mod_time)}
                        </div>
                      </div>
                    </div>

                    <button
                      type="button"
                      onClick={(e) => {
                        e.stopPropagation();
                        void handleDelete(entry.path);
                      }}
                      className="rounded-lg p-1 text-slate-400 opacity-0 transition hover:bg-rose-50 hover:text-rose-600 group-hover:opacity-100"
                      title={`Delete ${entry.path}`}
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  </div>
                );
              })
            )}
          </div>
        </div>

        <div className="flex min-h-[32rem] flex-col overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-2xs lg:col-span-8">
          {!selectedPath ? (
            <div className="flex flex-1 flex-col items-center justify-center p-10 text-center text-sm text-slate-400">
              <FileCode2 className="mb-2 h-8 w-8 text-slate-300" />
              <p>Select a file from the sandbox to view or edit</p>
            </div>
          ) : (
            <>
              <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-200 px-4 py-3">
                <div className="flex items-center gap-2">
                  <span className="font-mono text-xs font-semibold text-slate-800">
                    {selectedPath}
                  </span>
                  <span className="rounded bg-slate-100 px-1.5 py-0.5 text-[11px] text-slate-500">
                    {formatBytes(fileSize)}
                  </span>
                  {isDirty && (
                    <span className="rounded bg-amber-100 px-1.5 py-0.5 text-[11px] font-medium text-amber-800">
                      Unsaved
                    </span>
                  )}
                </div>

                <div className="flex items-center gap-2">
                  <a
                    href={api.downloadUrl(boardId, selectedPath)}
                    className="inline-flex items-center gap-1 rounded-lg border border-slate-200 px-2.5 py-1.5 text-xs font-medium text-slate-600 hover:bg-slate-50"
                  >
                    <Download className="h-3.5 w-3.5" />
                    Download
                  </a>
                  {isText && (
                    <button
                      type="button"
                      onClick={() => void handleSave()}
                      disabled={saving || !isDirty}
                      className="inline-flex items-center gap-1 rounded-lg bg-indigo-600 px-3 py-1.5 text-xs font-medium text-white transition hover:bg-indigo-700 disabled:opacity-40"
                    >
                      <Save className="h-3.5 w-3.5" />
                      {saving ? 'Saving...' : 'Save'}
                    </button>
                  )}
                </div>
              </div>

              {loadingFile ? (
                <div className="flex flex-1 items-center justify-center text-sm text-slate-400">
                  Loading file...
                </div>
              ) : isText ? (
                <textarea
                  value={content}
                  onChange={(e) => setContent(e.target.value)}
                  spellCheck={false}
                  className="flex-1 resize-none bg-slate-50/40 p-4 font-mono text-xs leading-relaxed text-slate-800 focus:bg-white focus:outline-none"
                />
              ) : /\.(png|jpe?g|gif|webp|avif|bmp)$/i.test(selectedPath) ? (
                <div className="flex flex-1 items-center justify-center bg-slate-50/70 p-6">
                  <img
                    src={api.previewUrl(boardId, selectedPath)}
                    alt={selectedPath}
                    className="max-h-[28rem] max-w-full rounded-xl border border-slate-200 object-contain shadow-xs"
                  />
                </div>
              ) : /\.pdf$/i.test(selectedPath) ? (
                <iframe
                  src={api.previewUrl(boardId, selectedPath)}
                  title={selectedPath}
                  className="h-[32rem] w-full flex-1 border-0 bg-slate-100"
                />
              ) : (
                <div className="flex flex-1 flex-col items-center justify-center p-8 text-center text-sm text-slate-500">
                  <p>Binary file ({formatBytes(fileSize)}) — preview not available.</p>
                  <a
                    href={api.downloadUrl(boardId, selectedPath)}
                    className="mt-3 inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800"
                  >
                    <Download className="h-3.5 w-3.5" />
                    Download File
                  </a>
                </div>
              )}
            </>
          )}
        </div>
      </div>
    </div>
  );
}
