import React, { useEffect, useState } from "react";
import { completeTask, createTask, deleteTask, listTasks, updateTask } from "./api.js";

const DEFAULT_SIM = {
  slowDb: false,
  slowService: false,
  fail: false,
  failNotify: false
};

export default function App() {
  const [tasks, setTasks] = useState([]);
  const [title, setTitle] = useState("");
  const [description, setDescription] = useState("");
  const [sim, setSim] = useState(DEFAULT_SIM);
  const [loading, setLoading] = useState(false);
  const [lastTrace, setLastTrace] = useState(null);
  const [copied, setCopied] = useState(false);

  const [editingId, setEditingId] = useState(null);
  const [editTitle, setEditTitle] = useState("");
  const [editDesc, setEditDesc] = useState("");
  const [editCompleted, setEditCompleted] = useState(false);

  async function runAction(actionName, fn) {
    setLoading(true);
    setCopied(false);
    try {
      const result = await fn();
      setLastTrace({
        action: actionName,
        ok: true,
        status: result.status,
        durationMs: result.durationMs,
        traceId: result.traceId,
        error: null
      });
      return result;
    } catch (err) {
      setLastTrace({
        action: actionName,
        ok: false,
        status: err.status || 500,
        durationMs: err.durationMs || 0,
        traceId: err.traceId || "",
        error: err.message
      });
      return null;
    } finally {
      setLoading(false);
    }
  }

  async function refreshTasks(activeSim = sim) {
    const res = await runAction("GET /tasks", () => listTasks(activeSim));
    if (res?.data?.tasks) {
      setTasks(res.data.tasks);
    }
  }

  useEffect(() => {
    refreshTasks(DEFAULT_SIM);
  }, []);

  async function handleCreate(e) {
    e.preventDefault();
    const res = await runAction("POST /tasks", () =>
      createTask({ title, description }, sim)
    );
    if (res?.data?.task) {
      setTasks((prev) => [res.data.task, ...prev]);
      setTitle("");
      setDescription("");
    }
  }

  async function handleComplete(task) {
    const res = await runAction(`PATCH /tasks/${task.id}/complete`, () =>
      completeTask(task.id, sim)
    );
    if (res?.data?.task) {
      setTasks((prev) => prev.map((t) => (t.id === task.id ? res.data.task : t)));
    }
  }

  function startEditing(task) {
    setEditingId(task.id);
    setEditTitle(task.title);
    setEditDesc(task.description);
    setEditCompleted(task.completed);
  }

  async function handleSaveEdit(id) {
    const res = await runAction(`PUT /tasks/${id}`, () =>
      updateTask(
        id,
        { title: editTitle, description: editDesc, completed: editCompleted },
        sim
      )
    );
    if (res?.data?.task) {
      setTasks((prev) => prev.map((t) => (t.id === id ? res.data.task : t)));
      setEditingId(null);
    }
  }

  async function handleDelete(id) {
    const res = await runAction(`DELETE /tasks/${id}`, () => deleteTask(id, sim));
    if (res) {
      setTasks((prev) => prev.filter((t) => t.id !== id));
    }
  }

  async function copyTraceId() {
    if (!lastTrace?.traceId) return;
    await navigator.clipboard.writeText(lastTrace.traceId);
    setCopied(true);
  }

  return (
    <div className="container">
      <header className="header">
        <div>
          <h1>To-Do List</h1>
          <p className="subtitle">OpenTelemetry Distributed Tracing Demo (React → Go → PostgreSQL → ClickHouse → Grafana)</p>
        </div>
        <a
          className="grafana-link"
          href="http://localhost:3000/explore"
          target="_blank"
          rel="noreferrer"
        >
          Open Grafana Explore ↗
        </a>
      </header>

      <section className="card sim-card">
        <h2>Tracing Simulation Controls</h2>
        <p className="hint">
          Toggle any option below, then create, update, complete, or delete a task to observe latency and errors in Grafana.
        </p>
        <div className="sim-grid">
          <label className="sim-option">
            <input
              type="checkbox"
              checked={sim.slowDb}
              onChange={(e) => setSim({ ...sim, slowDb: e.target.checked })}
            />
            <span>Slow PostgreSQL Query (1.5s)</span>
          </label>
          <label className="sim-option">
            <input
              type="checkbox"
              checked={sim.slowService}
              onChange={(e) => setSim({ ...sim, slowService: e.target.checked })}
            />
            <span>Slow Notification Service (1.2s)</span>
          </label>
          <label className="sim-option">
            <input
              type="checkbox"
              checked={sim.fail}
              onChange={(e) => setSim({ ...sim, fail: e.target.checked })}
            />
            <span>Simulate Task Service Error</span>
          </label>
          <label className="sim-option">
            <input
              type="checkbox"
              checked={sim.failNotify}
              onChange={(e) => setSim({ ...sim, failNotify: e.target.checked })}
            />
            <span>Simulate Notification Service Error</span>
          </label>
        </div>
      </section>

      {lastTrace && (
        <section className={`card trace-banner ${lastTrace.ok ? "trace-ok" : "trace-err"}`}>
          <div className="trace-meta">
            <strong>{lastTrace.action}</strong>
            <span>HTTP {lastTrace.status}</span>
            <span>{lastTrace.durationMs} ms</span>
            {lastTrace.error && <span className="error-text">Error: {lastTrace.error}</span>}
          </div>
          {lastTrace.traceId && (
            <div className="trace-id-row">
              <code>Trace ID: {lastTrace.traceId}</code>
              <button type="button" className="btn-secondary" onClick={copyTraceId}>
                {copied ? "Copied!" : "Copy Trace ID"}
              </button>
            </div>
          )}
        </section>
      )}

      <section className="card">
        <h2>Create Task</h2>
        <form className="task-form" onSubmit={handleCreate}>
          <input
            type="text"
            placeholder="Task title (leave empty to test validation error span)"
            value={title}
            onChange={(e) => setTitle(e.target.value)}
          />
          <input
            type="text"
            placeholder="Optional description"
            value={description}
            onChange={(e) => setDescription(e.target.value)}
          />
          <button type="submit" disabled={loading}>
            {loading ? "Working..." : "Add Task"}
          </button>
        </form>
      </section>

      <section className="card">
        <div className="list-header">
          <h2>Tasks ({tasks.length})</h2>
          <button type="button" className="btn-secondary" onClick={() => refreshTasks(sim)} disabled={loading}>
            Refresh
          </button>
        </div>

        {tasks.length === 0 ? (
          <p className="empty">No tasks yet. Create one above!</p>
        ) : (
          <ul className="task-list">
            {tasks.map((task) => (
              <li key={task.id} className={`task-item ${task.completed ? "completed" : ""}`}>
                {editingId === task.id ? (
                  <div className="edit-box">
                    <input
                      type="text"
                      value={editTitle}
                      onChange={(e) => setEditTitle(e.target.value)}
                    />
                    <input
                      type="text"
                      value={editDesc}
                      onChange={(e) => setEditDesc(e.target.value)}
                    />
                    <label className="sim-option">
                      <input
                        type="checkbox"
                        checked={editCompleted}
                        onChange={(e) => setEditCompleted(e.target.checked)}
                      />
                      <span>Completed</span>
                    </label>
                    <div className="actions">
                      <button type="button" onClick={() => handleSaveEdit(task.id)} disabled={loading}>
                        Save
                      </button>
                      <button type="button" className="btn-secondary" onClick={() => setEditingId(null)}>
                        Cancel
                      </button>
                    </div>
                  </div>
                ) : (
                  <>
                    <div className="task-info">
                      <div className="task-title">
                        #{task.id} {task.title}
                        {task.completed && <span className="badge">Completed</span>}
                      </div>
                      {task.description && <p className="task-desc">{task.description}</p>}
                    </div>
                    <div className="actions">
                      {!task.completed && (
                        <button type="button" onClick={() => handleComplete(task)} disabled={loading}>
                          Complete
                        </button>
                      )}
                      <button type="button" className="btn-secondary" onClick={() => startEditing(task)} disabled={loading}>
                        Edit
                      </button>
                      <button type="button" className="btn-danger" onClick={() => handleDelete(task.id)} disabled={loading}>
                        Delete
                      </button>
                    </div>
                  </>
                )}
              </li>
            ))}
          </ul>
        )}
      </section>
    </div>
  );
}

