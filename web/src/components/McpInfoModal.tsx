import { useState } from 'react';
import { Check, Copy, KeyRound, ShieldCheck, X } from 'lucide-react';
import type { ServerInfo } from '../types';

interface McpInfoModalProps {
  info: ServerInfo | null;
  onClose: () => void;
}

export function McpInfoModal({ info, onClose }: McpInfoModalProps) {
  const [copied, setCopied] = useState(false);

  const streamableUrl = info?.mcp.streamable_http ?? `${window.location.origin}/mcp`;
  const sseUrl = info?.mcp.sse ?? `${window.location.origin}/mcp/sse`;

  const snippet = JSON.stringify(
    {
      mcpServers: {
        fuda: {
          type: 'http',
          url: streamableUrl,
          headers: {
            Authorization: 'Bearer <YOUR_API_TOKEN>',
          },
        },
      },
    },
    null,
    2,
  );

  const handleCopy = async () => {
    await navigator.clipboard.writeText(snippet);
    setCopied(true);
    setTimeout(() => setCopied(false), 1800);
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/40 p-4 backdrop-blur-xs"
      onClick={onClose}
    >
      <div
        className="w-full max-w-2xl overflow-hidden rounded-2xl bg-white shadow-2xl"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between border-b border-slate-200 px-5 py-4">
          <div className="flex items-center gap-2">
            <ShieldCheck className="h-5 w-5 text-indigo-600" />
            <h2 className="text-base font-semibold text-slate-900">MCP Agent Connection</h2>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg p-1 text-slate-400 hover:bg-slate-100 hover:text-slate-600"
          >
            <X className="h-5 w-5" />
          </button>
        </div>

        <div className="space-y-5 p-5">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="rounded-xl border border-slate-200 bg-slate-50 p-3">
              <div className="text-[11px] font-medium uppercase tracking-wider text-slate-400">
                Streamable HTTP Endpoint
              </div>
              <div className="mt-1 break-all font-mono text-xs text-slate-800">{streamableUrl}</div>
            </div>
            <div className="rounded-xl border border-slate-200 bg-slate-50 p-3">
              <div className="text-[11px] font-medium uppercase tracking-wider text-slate-400">
                SSE Transport Endpoint
              </div>
              <div className="mt-1 break-all font-mono text-xs text-slate-800">{sseUrl}</div>
            </div>
          </div>

          <div>
            <div className="mb-1.5 flex items-center justify-between">
              <span className="text-xs font-semibold text-slate-700">MCP Client Config Snippet</span>
              <button
                type="button"
                onClick={() => void handleCopy()}
                className="inline-flex items-center gap-1 rounded-lg border border-slate-200 px-2.5 py-1 text-xs font-medium text-slate-600 hover:bg-slate-50"
              >
                {copied ? <Check className="h-3.5 w-3.5 text-emerald-600" /> : <Copy className="h-3.5 w-3.5" />}
                {copied ? 'Copied' : 'Copy JSON'}
              </button>
            </div>
            <pre className="overflow-x-auto rounded-xl bg-slate-900 p-4 font-mono text-xs leading-relaxed text-slate-100">
              {snippet}
            </pre>
          </div>

          {info && info.tokens.length > 0 && (
            <div>
              <div className="mb-2 flex items-center gap-1.5 text-xs font-semibold text-slate-700">
                <KeyRound className="h-3.5 w-3.5 text-slate-400" />
                Configured API Tokens
              </div>
              <div className="space-y-2">
                {info.tokens.map((t, i) => (
                  <div
                    key={`${t.name}-${i}`}
                    className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-200 px-3 py-2 text-xs"
                  >
                    <div className="flex items-center gap-2">
                      <span className="font-semibold text-slate-800">{t.name}</span>
                      <span className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[11px] text-slate-500">
                        {t.prefix}
                      </span>
                    </div>
                    <div className="flex flex-wrap items-center gap-1">
                      {t.boards && t.boards.length > 0 ? (
                        t.boards.map((b) => (
                          <span
                            key={`board-${b}`}
                            className="rounded-md bg-emerald-50 px-1.5 py-0.5 font-mono text-[11px] text-emerald-700"
                          >
                            board:{b}
                          </span>
                        ))
                      ) : (
                        <span className="rounded-md bg-slate-100 px-1.5 py-0.5 font-mono text-[11px] text-slate-600">
                          all boards
                        </span>
                      )}
                      {t.scopes.map((s) => (
                        <span
                          key={s}
                          className="rounded-md bg-indigo-50 px-1.5 py-0.5 font-mono text-[11px] text-indigo-700"
                        >
                          {s}
                        </span>
                      ))}
                    </div>
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
