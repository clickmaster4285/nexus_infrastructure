# Step 3b: Alert Rules page off mocks — Plan

**Goal:** Alert Rules page lists real `/api/alert-rules` (same pattern as Alerts Piece 3).

**Split:** Agent = frontend. Backend CRUD already exists (Piece 1); no migration required.

**Done when:** Page shows the real “VM CPU max high” rule (not 25 mocks); enable/disable and delete work against the API.

## Tasks

- [x] **1** `frontend/src/lib/alert-rules-api.ts` — list/create/patch/delete
- [x] **2** Swap `useAlertRules` to API; map to mock `AlertRule` shape (Threshold only; empty fire history / notifications)
- [x] **3** Browser check (real VM rules + create); disk evaluator device fix; docs
