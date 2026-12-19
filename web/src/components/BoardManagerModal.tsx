import { useState, type FormEvent } from 'react';
import { FolderKanban, Pencil, Plus, Trash2, X } from 'lucide-react';
import { api } from '../api';
import type { Board } from '../types';

interface BoardManagerModalProps {
  boards: Board[];
  activeBoardId: string;
  onSelectBoard: (boardId: string) => void;
  onChanged: () => Promise<void>;
  onClose: () => void;
}

export function BoardManagerModal({
  boards,
  activeBoardId,
  onSelectBoard,
  onChanged,
  onClose,
}: BoardManagerModalProps) {
  const [name, setName] = useState('');
  const [slug, setSlug] = useState('');
  const [description, setDescription] = useState('');
  const [creating, setCreating] = useState(false);

  const [editingId, setEditingId] = useState<string | null>(null);
  const [editName, setEditName] = useState('');
  const [editDesc, setEditDesc] = useState('');
  const [savingEdit, setSavingEdit] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const handleCreate = async (e: FormEvent) => {
    e.preventDefault();
    if (!name.trim()) return;
    setCreating(true);
    setError(null);
    try {
      const created = await api.createBoard({
        id: slug.trim() || undefined,
        name: name.trim(),
        description: description.trim(),
      });
      setName('');
      setSlug('');
      setDescription('');
      await onChanged();
      onSelectBoard(created.id);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to create board');
    } finally {
      setCreating(false);
    }
  };

  const startEdit = (b: Board) => {
    setEditingId(b.id);
    setEditName(b.name);
    setEditDesc(b.description);
    setError(null);
  };

  const handleUpdate = async (e: FormEvent) => {
    e.preventDefault();
    if (!editingId || !editName.trim()) return;
    setSavingEdit(true);
    setError(null);
    try {
      await api.updateBoard(editingId, {
        name: editName.trim(),
        description: editDesc.trim(),
      });
      setEditingId(null);
      await onChanged();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to update board');
    } finally {
      setSavingEdit(false);
    }
  };

  const handleDelete = async (b: Board) => {
    if (
      !window.confirm(
        `Delete board "${b.name}" (${b.id})? All tasks and files in storage/${b.id}/ will be permanently removed.`,
      )
    ) {
      return;
    }
    setError(null);
    try {
      await api.deleteBoard(b.id);
      await onChanged();
      if (activeBoardId === b.id) {
        onSelectBoard('default');
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to delete board');
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/40 p-4 backdrop-blur-xs"
      onClick={onClose}
    >
      <div
        className="flex max-h-[90vh] w-full max-w-2xl flex-col overflow-hidden rounded-2xl bg-white shadow-2xl"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between border-b border-slate-200 px-5 py-4">
          <div className="flex items-center gap-2">
            <FolderKanban className="h-5 w-5 text-indigo-600" />
            <div>
              <h2 className="text-base font-semibold text-slate-900">Boards &amp; Project Folders</h2>
              <p className="text-xs text-slate-500">
                Each board has its own Kanban tasks and isolated os.Root storage directory
              </p>
            </div>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg p-1 text-slate-400 hover:bg-slate-100 hover:text-slate-600"
          >
            <X className="h-5 w-5" />
          </button>
        </div>

        <div className="space-y-5 overflow-y-auto p-5">
          {error && (
            <div className="rounded-xl border border-rose-200 bg-rose-50 px-3 py-2 text-sm text-rose-700">
              {error}
            </div>
          )}

          <form
            onSubmit={(e) => void handleCreate(e)}
            className="space-y-3 rounded-xl border border-slate-200 bg-slate-50/70 p-4"
          >
            <div className="text-xs font-semibold text-slate-700">Create New Board</div>
            <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
              <input
                type="text"
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="Board name (e.g. Project Alpha)"
                className="rounded-xl border border-slate-200 bg-white px-3 py-2 text-sm text-slate-900 focus:border-indigo-500 focus:outline-none"
                required
              />
              <input
                type="text"
                value={slug}
                onChange={(e) => setSlug(e.target.value)}
                placeholder="Optional ID / folder (e.g. project-alpha)"
                className="rounded-xl border border-slate-200 bg-white px-3 py-2 font-mono text-xs text-slate-900 focus:border-indigo-500 focus:outline-none"
              />
            </div>
            <div className="flex gap-2">
              <input
                type="text"
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                placeholder="Optional short description"
                className="flex-1 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs text-slate-900 focus:border-indigo-500 focus:outline-none"
              />
              <button
                type="submit"
                disabled={creating || !name.trim()}
                className="inline-flex items-center gap-1.5 rounded-xl bg-indigo-600 px-4 py-2 text-xs font-medium text-white shadow-xs transition hover:bg-indigo-700 disabled:opacity-50"
              >
                <Plus className="h-3.5 w-3.5" />
                {creating ? 'Creating...' : 'Create'}
              </button>
            </div>
          </form>

          <div className="space-y-2">
            <div className="text-xs font-semibold text-slate-700">
              Existing Boards ({boards.length})
            </div>
            {boards.map((b) => {
              const isEditing = editingId === b.id;
              const isActive = activeBoardId === b.id;

              return (
                <div
                  key={b.id}
                  className={`rounded-xl border p-3 transition ${
                    isActive
                      ? 'border-indigo-300 bg-indigo-50/40'
                      : 'border-slate-200 bg-white'
                  }`}
                >
                  {isEditing ? (
                    <form onSubmit={(e) => void handleUpdate(e)} className="space-y-2">
                      <input
                        type="text"
                        value={editName}
                        onChange={(e) => setEditName(e.target.value)}
                        className="w-full rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-sm font-medium focus:border-indigo-500 focus:outline-none"
                        required
                      />
                      <input
                        type="text"
                        value={editDesc}
                        onChange={(e) => setEditDesc(e.target.value)}
                        placeholder="Description"
                        className="w-full rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs focus:border-indigo-500 focus:outline-none"
                      />
                      <div className="flex justify-end gap-2">
                        <button
                          type="button"
                          onClick={() => setEditingId(null)}
                          className="rounded-lg px-3 py-1 text-xs text-slate-600 hover:bg-slate-100"
                        >
                          Cancel
                        </button>
                        <button
                          type="submit"
                          disabled={savingEdit}
                          className="rounded-lg bg-indigo-600 px-3 py-1 text-xs font-medium text-white hover:bg-indigo-700"
                        >
                          Save
                        </button>
                      </div>
                    </form>
                  ) : (
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <button
                        type="button"
                        onClick={() => {
                          onSelectBoard(b.id);
                          onClose();
                        }}
                        className="min-w-0 flex-1 text-left"
                      >
                        <div className="flex items-center gap-2">
                          <span className="text-sm font-semibold text-slate-900">{b.name}</span>
                          <span className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[11px] text-slate-600">
                            {b.id}
                          </span>
                          <span className="rounded-full bg-white px-2 py-0.5 text-[11px] text-slate-500 shadow-2xs">
                            {b.task_count} tasks
                          </span>
                        </div>
                        <div className="mt-0.5 text-xs text-slate-500">
                          {b.description || `Storage folder: storage/${b.id}/`}
                        </div>
                      </button>

                      <div className="flex items-center gap-1">
                        <button
                          type="button"
                          onClick={() => startEdit(b)}
                          className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-100 hover:text-slate-700"
                          title="Rename board"
                        >
                          <Pencil className="h-3.5 w-3.5" />
                        </button>
                        {b.id !== 'default' && (
                          <button
                            type="button"
                            onClick={() => void handleDelete(b)}
                            className="rounded-lg p-1.5 text-slate-400 hover:bg-rose-50 hover:text-rose-600"
                            title="Delete board"
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </button>
                        )}
                      </div>
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        </div>
      </div>
    </div>
  );
}
