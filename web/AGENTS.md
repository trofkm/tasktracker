# web/AGENTS.md

Working rules for the `tt` web frontend (`web/`). The root `AGENTS.md` applies
first; these rules pin the frontend stack and are closer, so they win on
conflicts. Screens, hotkeys and API shape are defined by the Go handlers and
`src/api.ts`.

## Stack

Vite + React + TypeScript strict + TanStack Query + `@dnd-kit/core` +
`@dnd-kit/sortable` + `react-markdown` + `remark-gfm`. Styling is CSS modules
or Tailwind — pick one, do not mix. No new dependencies without asking; pin
every version. No UI kit is required; do not add one for convenience.

## TypeScript

- `strict` everywhere. No `any` — `unknown` plus narrowing. No `@ts-ignore`
  or `@ts-expect-error` to silence a real error.
- API request/response types live in `src/api.ts` and are hand-typed to match
  the Go model in `internal/store` (`Task`, `Attachment`, `Progress`) and the
  `{"error", "code"}` shape.
- `Status` is a string union (`'backlog' | 'todo' | 'in-progress' | 'done' | 'postponed'`),
  not an enum. `satisfies` over `as`; union types over enums.

## React

- Function components + hooks only. No class components, no `React.FC`, no
  HOCs. Props are typed interfaces.
- Effects exist for external systems only (EventSource, dnd sensors, clipboard,
  timers). Derived state is computed in render or `useMemo` — never synced
  through `useEffect`.
- Keys come from data (task ID, attachment name), never list indices.
- A component lives in the feature folder that uses it; shared code moves up
  only when the second consumer appears.
- No prop drilling past two levels — colocate state or lift it to the route.

## Data and API

- Every backend call goes through `src/api.ts`. Components never call `fetch`.
- All URLs are relative (`/api/board`, `/api/events`) — the same origin in
  production and through the `tt serve --dev` proxy to Vite in development.
  Never hardcode a host or port.
- Server state lives in TanStack Query. SSE events update the cache directly
  (`setQueryData` / `invalidateQueries`); never mirror server state in
  `useState` + `useEffect`.
- `PATCH /api/tasks/{id}` always sends `If-Match` with the task's current
  `version`. Treat `428` (missing header) as a bug in the caller, and `409`
  as a stale version: the response body carries the fresh task — put it into
  the cache and show the "Задача изменилась на диске" flow (load new version /
  overwrite with the new `If-Match`). Never retry a `409` blindly.
- After a successful write, take the returned `Task` (and its new `version`)
  from the response — do not refetch and do not recompute `order` client-side.
- Errors surface in the UI; no swallowed `catch`, no errors left only in the
  console.

## SSE

- One `EventSource` per board, created in an effect and closed on unmount. A
  leaked listener doubles event handling on every remount.
- Event names and payloads: `task.upserted` (Task without `body`),
  `task.deleted` (`{id}`), `board.reload` (`{}`).
- `task.upserted` carries no `body`. Merge by ID: never overwrite the body of
  the task currently open in the editor with a body-less payload.
- On connect and on every reconnect, refetch `/api/board`. There is no event
  replay — the server does not buffer missed events.
- `board.reload` means "refetch the whole board"; do not try to diff.

## Drag and drop

- `@dnd-kit` only. Sensors are configured once at the board level.
- The whole card starts a pointer drag; the `⋮⋮` button is the keyboard
  activator and the visible affordance. A plain click still opens the task.
- Collision is lane-based (`boardCollision`): the column whose horizontal span
  is under the pointer wins, even below a short column's content, and only its
  cards compete for the insert position. `closestCorners` alone keeps the
  drag's own column because the card hangs left of the pointer.
- The card under the pointer is the `DragOverlay` clone (`TaskCardPreview`), not
  the sortable item: a sortable item loses its transform once the pointer leaves
  its column, so the drag would show nothing over the target column. The source
  item stays as a dimmed placeholder.
- Move is optimistic: update the query cache on drop, then call
  `POST /api/tasks/{id}/move`. On `404`/`409` (the folder moved on disk under
  a drag) reload the board and drop the optimistic change.
- Confirm before dropping a blocked task into `in-progress` or `done`, and
  before dropping a parent with open children into `done`. The confirmation
  lists the blockers / child tasks.
- Deleting a task shows the `delete-impact` result first (which tasks will lose
  a `blockedBy` / `parent` reference).

## Markdown and attachments

- `react-markdown` + `remark-gfm` only. Do not enable `rehype-raw` — raw HTML
  in `desc.md` must never execute.
- Attachment links in the body are relative (`screenshot-01.png`). Resolve them
  to `/api/tasks/{id}/files/{name}` in one place for rendering; never rewrite
  the stored body on load.
- External links (`http`/`https`) open in a new tab with `rel="noreferrer"`.
- Unknown or broken links render as text — no crash, no silent drop.
- Clipboard paste and file drop upload through `api.ts`; for images insert the
  relative markdown link at the cursor, not an absolute API URL.
- Files attached in the create dialog are staged through `/api/uploads/{token}`
  and the token rides the create request. `TaskAttachments` takes `urlFor(name)`
  so previews work before the task exists.

## State and URL

- Filters (text, type, priority, label, "ready to work", "subtasks of X") live
  in the URL, so a board state is shareable and survives reload.
- The task modal has its own route (`/task/TASK-0007`) so links open it over
  the board.
- The Done column shows the last 50 by default behind a "Показать все" toggle.

## Styling

- Colors, spacing and radii come from theme tokens defined once. No hex
  literals scattered through components.
- `cn(`'backlog' | 'todo' | 'in-progress' | 'done' | 'postponed'`)` (or the CSS-module equivalent) for conditional classes; no class-soup
  ternaries.
- No inline `style` except values that are genuinely dynamic (progress width,
  drag transform).
- No native `<select>`: the opened list is drawn by the OS and ignores the dark
  theme. Use `src/Select.tsx` (button + `role="listbox"` popup) for every
  dropdown; it keeps the keyboard and ARIA contract.

## Security

- Never `dangerouslySetInnerHTML`. Everything rendered is React-escaped.
- Markdown never renders raw HTML (no `rehype-raw`, no `innerHTML`).
- Attachment URLs are built by the server from validated IDs and sanitized
  names. The frontend never constructs file paths or names.
- The SPA ships inside the binary with no CDN, no remote assets, no `eval`.
- The UI holds no credentials; there is no auth in v1.

## Code quality

- Self-documenting names; comments say "why" only.
- No dead code, no commented-out code, no leftover `console.log`.
- Accessibility is part of done: semantic elements, labels on inputs,
  `focus-visible` rings, `aria-label` on icon-only buttons.
- Hotkeys are wired: `n` (new task in Todo), `/` (focus filter), `Esc` (close
  modal), `Ctrl+S` (save task).

## Testing

- Vitest + Testing Library; behavior, not implementation details.
- `api.ts` and `EventSource` are the mock boundary — stub them, never reach
  into component internals.
- Drag-and-drop is tested through the component's move callback, not by
  simulating pointer physics.

## Done means

- `npm run build` writes to `internal/web/dist` (the only path `//go:embed`
  reads) with no type or lint errors.
- `npm run typecheck`, `npm run lint`, and `npm test` are green; `task check`
  from the repository root runs them together with the Go gates.
