// JSON helpers for the local API. Only same-origin requests.
async function call(method, path, body) {
  const opts = { method, headers: {} };
  if (body !== undefined) {
    opts.headers["Content-Type"] = "application/json";
    opts.body = JSON.stringify(body);
  }
  const r = await fetch(path, opts);
  let data = null;
  try { data = await r.json(); } catch { /* not JSON */ }
  if (!r.ok) {
    const err = new Error((data && data.error) || `HTTP ${r.status}`);
    err.status = r.status;
    throw err;
  }
  return data;
}

export const api = {
  health: () => call("GET", "api/health"),
  ask: (question) => call("POST", "api/ask", { question }),
  library: () => call("GET", "api/library"),
  pages: (id) => call("GET", `api/library/${encodeURIComponent(id)}/pages`),
  search: (q, k = 10) => call("GET", `api/search?q=${encodeURIComponent(q)}&k=${k}`),
  stats: () => call("GET", "api/stats"),
  resetStats: () => call("DELETE", "api/stats"),
  evalLatest: () => call("GET", "api/eval/latest"),
  syncStatus: () => call("GET", "api/sync/status"),
};

export const fileURL = (id, page) =>
  `api/library/${encodeURIComponent(id)}/file?p=${page || 1}#page=${page || 1}`;
