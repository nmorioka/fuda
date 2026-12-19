import { useState, type DragEvent } from 'react';
import {
  Bot,
  ChevronLeft,
  ChevronRight,
  MessageSquare,
  Paperclip,
  Plus,
  User,
} from 'lucide-react';
import { formatRelativeTime } from '../api';
import type { Task, TaskPriority, TaskStatus } from '../types';

const COLUMNS: Array<{ status: TaskStatus; label: string; dot: string; ring: string }> = [
  { status: 'todo', label: 'To Do', dot: 'bg-slate-400', ring: 'ring-slate-300' },
  { status: 'progress', label: 'In Progress', dot: 'bg-blue-500', ring: 'ring-blue-300' },
  { status: 'review', label: 'Review', dot: 'bg-amber-500', ring: 'ring-amber-300' },
  { status: 'done', label: 'Done', dot: 'bg-emerald-500', ring: 'ring-emerald-300' },
];

const PRIORITY_STYLES: Record<TaskPriority, string> = {
  high: 'bg-rose-50 text-rose-700 border-rose-200',
  medium: 'bg-amber-50 text-amber-700 border-amber-200',
  low: 'bg-slate-100 text-slate-600 border-slate-200',
};

interface KanbanBoardProps {
  tasks: Task[];
  onCreateTask: (status: TaskStatus) => void;
  onSelectTask: (task: Task) => void;
  onMoveTask: (taskId: string, status: TaskStatus) => Promise<void>;
}

export function KanbanBoard({
  tasks,
  onCreateTask,
  onSelectTask,
  onMoveTask,
}: KanbanBoardProps) {
  const [draggingId, setDraggingId] = useState<string | null>(null);
  const [dragOverCol, setDragOverCol] = useState<TaskStatus | null>(null);

  const handleDragStart = (e: DragEvent, taskId: string) => {
    setDraggingId(taskId);
    e.dataTransfer.setData('text/plain', taskId);
    e.dataTransfer.effectAllowed = 'move';
  };

  const handleDragOver = (e: DragEvent, status: TaskStatus) => {
    e.preventDefault();
    e.dataTransfer.dropEffect = 'move';
    if (dragOverCol !== status) setDragOverCol(status);
  };

  const handleDrop = async (e: DragEvent, targetStatus: TaskStatus) => {
    e.preventDefault();
    const taskId = e.dataTransfer.getData('text/plain') || draggingId;
    setDraggingId(null);
    setDragOverCol(null);
    if (!taskId) return;
    const task = tasks.find((t) => t.id === taskId);
    if (!task || task.status === targetStatus) return;
    await onMoveTask(taskId, targetStatus);
  };

  return (
    <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-4">
      {COLUMNS.map((col, colIdx) => {
        const colTasks = tasks.filter((t) => t.status === col.status);
        const isOver = dragOverCol === col.status;

        return (
          <section
            key={col.status}
            onDragOver={(e) => handleDragOver(e, col.status)}
            onDragLeave={() => setDragOverCol((cur) => (cur === col.status ? null : cur))}
            onDrop={(e) => void handleDrop(e, col.status)}
            className={`flex min-h-[28rem] flex-col rounded-2xl border bg-slate-100/70 p-3 transition ${
              isOver ? `border-indigo-400 ring-2 ${col.ring} bg-indigo-50/40` : 'border-slate-200/80'
            }`}
          >
            <div className="mb-3 flex items-center justify-between px-1">
              <div className="flex items-center gap-2">
                <span className={`h-2.5 w-2.5 rounded-full ${col.dot}`} />
                <h2 className="text-sm font-semibold text-slate-800">{col.label}</h2>
                <span className="rounded-full bg-white px-2 py-0.5 text-xs font-medium text-slate-500 shadow-2xs">
                  {colTasks.length}
                </span>
              </div>
              <button
                type="button"
                onClick={() => onCreateTask(col.status)}
                className="rounded-lg p-1 text-slate-500 transition hover:bg-white hover:text-indigo-600"
                title={`New task in ${col.label}`}
              >
                <Plus className="h-4 w-4" />
              </button>
            </div>

            <div className="flex flex-1 flex-col gap-2.5">
              {colTasks.length === 0 ? (
                <div className="flex flex-1 items-center justify-center rounded-xl border border-dashed border-slate-300/80 p-6 text-center text-xs text-slate-400">
                  Drop a task here or click + to add
                </div>
              ) : (
                colTasks.map((task) => {
                  const prevCol = colIdx > 0 ? COLUMNS[colIdx - 1].status : null;
                  const nextCol = colIdx < COLUMNS.length - 1 ? COLUMNS[colIdx + 1].status : null;
                  const isAgent = task.creator_type === 'agent';

                  return (
                    <article
                      key={task.id}
                      draggable
                      onDragStart={(e) => handleDragStart(e, task.id)}
                      onDragEnd={() => {
                        setDraggingId(null);
                        setDragOverCol(null);
                      }}
                      onClick={() => onSelectTask(task)}
                      className={`group cursor-pointer rounded-xl border border-slate-200/90 bg-white p-3.5 shadow-2xs transition hover:border-indigo-300 hover:shadow-sm ${
                        draggingId === task.id ? 'opacity-50' : ''
                      }`}
                    >
                      <div className="mb-2 flex items-center justify-between gap-2">
                        <span
                          className={`rounded-md border px-1.5 py-0.5 text-[11px] font-medium capitalize ${PRIORITY_STYLES[task.priority]}`}
                        >
                          {task.priority}
                        </span>
                        <span
                          className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium ${
                            isAgent
                              ? 'bg-violet-50 text-violet-700'
                              : 'bg-sky-50 text-sky-700'
                          }`}
                        >
                          {isAgent ? <Bot className="h-3 w-3" /> : <User className="h-3 w-3" />}
                          {task.created_by || (isAgent ? 'agent' : 'Human')}
                        </span>
                      </div>

                      <h3 className="text-sm font-semibold leading-snug text-slate-900 group-hover:text-indigo-700">
                        {task.title}
                      </h3>

                      {task.description && (
                        <p className="mt-1.5 line-clamp-2 text-xs leading-relaxed text-slate-500">
                          {task.description}
                        </p>
                      )}

                      <div className="mt-3 flex items-center justify-between border-t border-slate-100 pt-2.5 text-[11px] text-slate-400">
                        <div className="flex items-center gap-2.5">
                          <span className="inline-flex items-center gap-1 text-slate-500">
                            <MessageSquare className="h-3 w-3" />
                            {task.comment_count}
                          </span>
                          {task.attachment_count > 0 && (
                            <span className="inline-flex items-center gap-1 text-slate-500">
                              <Paperclip className="h-3 w-3" />
                              {task.attachment_count}
                            </span>
                          )}
                          {task.assignee && (
                            <span className="max-w-[7rem] truncate rounded bg-slate-100 px-1.5 py-0.5 text-slate-600">
                              @{task.assignee}
                            </span>
                          )}
                          <span>{formatRelativeTime(task.updated_at)}</span>
                        </div>

                        <div
                          className="flex items-center gap-0.5 opacity-0 transition group-hover:opacity-100"
                          onClick={(e) => e.stopPropagation()}
                        >
                          {prevCol && (
                            <button
                              type="button"
                              onClick={() => void onMoveTask(task.id, prevCol)}
                              className="rounded p-1 text-slate-500 hover:bg-slate-100 hover:text-slate-900"
                              title={`Move to ${prevCol}`}
                            >
                              <ChevronLeft className="h-3.5 w-3.5" />
                            </button>
                          )}
                          {nextCol && (
                            <button
                              type="button"
                              onClick={() => void onMoveTask(task.id, nextCol)}
                              className="rounded p-1 text-slate-500 hover:bg-slate-100 hover:text-slate-900"
                              title={`Move to ${nextCol}`}
                            >
                              <ChevronRight className="h-3.5 w-3.5" />
                            </button>
                          )}
                        </div>
                      </div>
                    </article>
                  );
                })
              )}
            </div>
          </section>
        );
      })}
    </div>
  );
}
