import {
  Activity,
  FolderOpen,
  Kanban,
  Plug,
  Radio,
  User,
} from 'lucide-react';
import type { ServerInfo } from '../types';

export type TabKey = 'kanban' | 'storage' | 'audit';

interface HeaderProps {
  activeTab: TabKey;
  onSelectTab: (tab: TabKey) => void;
  sseConnected: boolean;
  taskCount: number;
  fileCount: number;
  actorName: string;
  onActorNameChange: (name: string) => void;
  onOpenMcpModal: () => void;
  info: ServerInfo | null;
}

export function Header({
  activeTab,
  onSelectTab,
  sseConnected,
  taskCount,
  fileCount,
  actorName,
  onActorNameChange,
  onOpenMcpModal,
  info,
}: HeaderProps) {
  const tabs: Array<{ key: TabKey; label: string; icon: typeof Kanban; badge?: number }> = [
    { key: 'kanban', label: 'Kanban', icon: Kanban, badge: taskCount },
    { key: 'storage', label: 'Storage', icon: FolderOpen, badge: fileCount },
    { key: 'audit', label: 'Audit Log', icon: Activity },
  ];

  return (
    <header className="sticky top-0 z-30 border-b border-slate-200/80 bg-white/90 backdrop-blur">
      <div className="mx-auto flex max-w-7xl flex-wrap items-center justify-between gap-3 px-4 py-3 sm:px-6">
        <div className="flex items-center gap-3">
          <div className="flex h-9 w-9 items-center justify-center rounded-xl bg-indigo-600 text-white shadow-sm shadow-indigo-600/20">
            <span className="text-base font-bold tracking-tight">札</span>
          </div>
          <div>
            <div className="flex items-center gap-2">
              <h1 className="text-base font-semibold tracking-tight text-slate-900">fuda</h1>
              <span className="rounded-md bg-slate-100 px-1.5 py-0.5 font-mono text-[11px] text-slate-600">
                {info?.tenant_id ?? 'default'}
              </span>
            </div>
            <p className="text-xs text-slate-500">AI Agent Kanban &amp; Sandboxed Storage</p>
          </div>
        </div>

        <nav className="flex items-center gap-1 rounded-xl bg-slate-100 p-1">
          {tabs.map(({ key, label, icon: Icon, badge }) => {
            const active = activeTab === key;
            return (
              <button
                key={key}
                type="button"
                onClick={() => onSelectTab(key)}
                className={`flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-sm font-medium transition ${
                  active
                    ? 'bg-white text-indigo-700 shadow-xs'
                    : 'text-slate-600 hover:text-slate-900'
                }`}
              >
                <Icon className="h-4 w-4" />
                <span>{label}</span>
                {typeof badge === 'number' && (
                  <span
                    className={`rounded-full px-1.5 py-0.5 text-[11px] leading-none ${
                      active ? 'bg-indigo-50 text-indigo-700' : 'bg-slate-200/80 text-slate-600'
                    }`}
                  >
                    {badge}
                  </span>
                )}
              </button>
            );
          })}
        </nav>

        <div className="flex items-center gap-2.5">
          <div
            className={`flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs font-medium ${
              sseConnected
                ? 'border-emerald-200 bg-emerald-50 text-emerald-700'
                : 'border-amber-200 bg-amber-50 text-amber-700'
            }`}
            title="Server-Sent Events real-time stream"
          >
            <Radio className={`h-3.5 w-3.5 ${sseConnected ? 'animate-pulse' : ''}`} />
            <span>{sseConnected ? 'Live' : 'Connecting'}</span>
          </div>

          <label className="hidden items-center gap-1.5 rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1 text-xs text-slate-600 sm:flex">
            <User className="h-3.5 w-3.5 text-slate-400" />
            <input
              type="text"
              value={actorName}
              onChange={(e) => onActorNameChange(e.target.value)}
              aria-label="Human actor name"
              className="w-20 bg-transparent font-medium text-slate-700 focus:outline-none"
              placeholder="Human"
            />
          </label>

          <button
            type="button"
            onClick={onOpenMcpModal}
            className="flex items-center gap-1.5 rounded-lg border border-indigo-200 bg-indigo-50 px-3 py-1.5 text-xs font-medium text-indigo-700 transition hover:bg-indigo-100"
          >
            <Plug className="h-3.5 w-3.5" />
            <span>MCP Setup</span>
          </button>
        </div>
      </div>
    </header>
  );
}
