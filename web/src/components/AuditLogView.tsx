import { useEffect, useState } from 'react';
import { Bot, RefreshCw, User } from 'lucide-react';
import { api, formatRelativeTime } from '../api';
import type { AuditLog, Board } from '../types';

interface AuditLogViewProps {
  activeBoardId: string;
  boards: Board[];
  refreshSignal: number;
}

const ACTION_BADGE: Record<string, string> = {
  'board.created': 'bg-emerald-50 text-emerald-700 border-emerald-200',
  'board.updated': 'bg-blue-50 text-blue-700 border-blue-200',
  'board.deleted': 'bg-rose-50 text-rose-700 border-rose-200',
  'task.created': 'bg-emerald-50 text-emerald-700 border-emerald-200',
  'task.updated': 'bg-blue-50 text-blue-700 border-blue-200',
  'task.moved': 'bg-indigo-50 text-indigo-700 border-indigo-200',
  'task.deleted': 'bg-rose-50 text-rose-700 border-rose-200',
  'comment.added': 'bg-amber-50 text-amber-700 border-amber-200',
  'attachment.added': 'bg-violet-50 text-violet-700 border-violet-200',
  'attachment.deleted': 'bg-rose-50 text-rose-700 border-rose-200',
  'storage.written': 'bg-cyan-50 text-cyan-700 border-cyan-200',
  'storage.deleted': 'bg-rose-50 text-rose-700 border-rose-200',
};

export function AuditLogView({ activeBoardId, boards, refreshSignal }: AuditLogViewProps) {
  const [logs, setLogs] = useState<AuditLog[]>([]);
  const [loading, setLoading] = useState(true);
  const [boardFilter, setBoardFilter] = useState<string>('current');
  const [actorFilter, setActorFilter] = useState('');
  const [targetFilter, setTargetFilter] = useState('');
  const [error, setError] = useState<string | null>(null);

  const resolvedBoardFilter = boardFilter === 'current' ? activeBoardId : boardFilter;

  const load = async () => {
    try {
      const data = await api.listAudit({
        board_id: resolvedBoardFilter || undefined,
        actor_type: actorFilter || undefined,
        target_type: targetFilter || undefined,
        limit: 150,
      });
      setLogs(data);
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load audit logs');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [resolvedBoardFilter, actorFilter, targetFilter, refreshSignal]);

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-slate-200 bg-white p-4 shadow-2xs">
        <div>
          <h2 className="text-sm font-semibold text-slate-900">Audit Trail</h2>
          <p className="text-xs text-slate-500">
            Immutable record of all Kanban and storage operations by humans and AI agents
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <select
            value={boardFilter}
            onChange={(e) => setBoardFilter(e.target.value)}
            className="rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs text-slate-700 focus:border-indigo-500 focus:outline-none"
          >
            <option value="current">Current Board ({activeBoardId})</option>
            <option value="">All Boards</option>
            {boards.map((b) => (
              <option key={b.id} value={b.id}>
                Board: {b.name} ({b.id})
              </option>
            ))}
          </select>

          <select
            value={actorFilter}
            onChange={(e) => setActorFilter(e.target.value)}
            className="rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs text-slate-700 focus:border-indigo-500 focus:outline-none"
          >
            <option value="">All Actors</option>
            <option value="agent">AI Agents Only</option>
            <option value="human">Humans Only</option>
          </select>

          <select
            value={targetFilter}
            onChange={(e) => setTargetFilter(e.target.value)}
            className="rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs text-slate-700 focus:border-indigo-500 focus:outline-none"
          >
            <option value="">All Targets</option>
            <option value="board">Boards</option>
            <option value="task">Tasks</option>
            <option value="comment">Comments</option>
            <option value="file">Storage Files</option>
          </select>

          <button
            type="button"
            onClick={() => void load()}
            className="rounded-xl border border-slate-200 bg-white p-1.5 text-slate-500 hover:bg-slate-50 hover:text-slate-900"
            title="Refresh audit logs"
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

      <div className="overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-2xs">
        <div className="overflow-x-auto">
          <table className="w-full text-left text-xs">
            <thead className="border-b border-slate-200 bg-slate-50/80 text-[11px] uppercase tracking-wider text-slate-500">
              <tr>
                <th className="px-4 py-3 font-semibold">Time</th>
                <th className="px-4 py-3 font-semibold">Board</th>
                <th className="px-4 py-3 font-semibold">Actor</th>
                <th className="px-4 py-3 font-semibold">Action</th>
                <th className="px-4 py-3 font-semibold">Summary</th>
                <th className="px-4 py-3 font-semibold">Target</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100">
              {loading ? (
                <tr>
                  <td colSpan={6} className="px-4 py-10 text-center text-slate-400">
                    Loading audit logs...
                  </td>
                </tr>
              ) : logs.length === 0 ? (
                <tr>
                  <td colSpan={6} className="px-4 py-10 text-center text-slate-400">
                    No audit entries match the current filter.
                  </td>
                </tr>
              ) : (
                logs.map((entry) => {
                  const isAgent = entry.actor_type === 'agent';
                  const badgeStyle =
                    ACTION_BADGE[entry.action] ?? 'bg-slate-100 text-slate-700 border-slate-200';
                  return (
                    <tr key={entry.id} className="hover:bg-slate-50/70">
                      <td
                        className="whitespace-nowrap px-4 py-3 text-slate-500"
                        title={new Date(entry.created_at).toLocaleString()}
                      >
                        {formatRelativeTime(entry.created_at)}
                      </td>
                      <td className="whitespace-nowrap px-4 py-3">
                        <span className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[11px] text-slate-600">
                          {entry.board_id}
                        </span>
                      </td>
                      <td className="whitespace-nowrap px-4 py-3">
                        <span
                          className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium ${
                            isAgent
                              ? 'bg-violet-50 text-violet-700'
                              : 'bg-sky-50 text-sky-700'
                          }`}
                        >
                          {isAgent ? <Bot className="h-3 w-3" /> : <User className="h-3 w-3" />}
                          {entry.actor_name}
                        </span>
                      </td>
                      <td className="whitespace-nowrap px-4 py-3">
                        <span
                          className={`rounded-md border px-2 py-0.5 font-mono text-[11px] font-medium ${badgeStyle}`}
                        >
                          {entry.action}
                        </span>
                      </td>
                      <td className="px-4 py-3 text-slate-800">{entry.summary}</td>
                      <td className="whitespace-nowrap px-4 py-3 font-mono text-[11px] text-slate-500">
                        {entry.target_type}:{entry.target_id.slice(0, 24)}
                      </td>
                    </tr>
                  );
                })
              )}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}
