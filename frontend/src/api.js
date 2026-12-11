const API_BASE = import.meta.env.VITE_API_URL || "/api";

function buildQuery(sim = {}) {
  const params = new URLSearchParams();
  if (sim.slowDb) params.set("slow_db", "true");
  if (sim.slowService) params.set("slow_service", "true");
  if (sim.fail) params.set("fail", "true");
  if (sim.failNotify) params.set("fail_notify", "true");
  const qs = params.toString();
  return qs ? `?${qs}` : "";
}

async function apiRequest(path, options = {}, sim = {}) {
  const start = performance.now();
  const res = await fetch(`${API_BASE}${path}${buildQuery(sim)}`, {
    headers: {
      "Content-Type": "application/json",
      ...(options.headers || {})
    },
    ...options
  });

  const durationMs = Math.round(performance.now() - start);
  const data = await res.json().catch(() => ({}));
  const traceId = res.headers.get("X-Trace-ID") || data.trace_id || "";

  if (!res.ok) {
    const err = new Error(data.error || `HTTP ${res.status}`);
    err.traceId = traceId;
    err.status = res.status;
    err.durationMs = durationMs;
    throw err;
  }

  return { data, traceId, status: res.status, durationMs };
}

export function listTasks(sim) {
  return apiRequest("/tasks", { method: "GET" }, sim);
}

export function createTask(payload, sim) {
  return apiRequest("/tasks", { method: "POST", body: JSON.stringify(payload) }, sim);
}

export function updateTask(id, payload, sim) {
  return apiRequest(`/tasks/${id}`, { method: "PUT", body: JSON.stringify(payload) }, sim);
}

export function completeTask(id, sim) {
  return apiRequest(`/tasks/${id}/complete`, { method: "PATCH" }, sim);
}

export function deleteTask(id, sim) {
  return apiRequest(`/tasks/${id}`, { method: "DELETE" }, sim);
}

