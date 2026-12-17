// Shared in-memory state. Nothing here is persisted: question text stays in
// this tab only.
export const store = {
  health: null,
  history: [],          // [{id, q, resp}] this session only
  current: null,        // id of the shown history item
  pendingHighlight: null, // {doc, page, text} for the reader
  listeners: new Set(),
  emit() { for (const f of this.listeners) f(); },
};
