# User manual

This folder is the end-user manual for Knowcelium. The web UI shows it on its help page, and the chat uses it to answer how-to questions, so every page has to read well on its own and link by section.

The design drafts in [`docs/ux/`](../ux/) are for contributors; this manual is for the people using the tool.

## Rules

- **Audience: the end user.** Describe what they see and do in the UI. No internals: no code, APIs, services, module names, databases or configuration.
- **Current behaviour only.** Describe the tool as it is on `main`. No changelog, no "new in", no "previously", no planned features. When behaviour changes, rewrite the description; when a feature is removed, remove its description.
- **Write the product name as "Knowcelium".** A deployment with its own branding shows its own name instead; the web UI replaces "Knowcelium" at display time (also in possessives such as "Knowcelium's"). Don't spell the name any other way and don't use it in a URL or a code sample.
- **One page per area** of the UI (for example documents, search, chat). A task belongs to the area where the user starts it.
- **Kept up to date with the code.** A pull request that adds or changes a user-facing feature updates the matching page; see [CONTRIBUTING.md](../../CONTRIBUTING.md#pull-requests).

## Pages

- File name: the area in lower-case kebab case, `<area>.md` (`getting-started.md`, `documents.md`). The file name is the page's address on the help page (`/help/<area>`), so don't rename a page without updating links to it.
- One `#` heading: the area's name as the UI shows it (`# Documents`), followed by one or two sentences on what the area is for.
- One `##` heading per task, phrased as what the user wants to do ("Upload a document", "Stop an answer"). Each `##` section is a link target (`/help/<area>#<section>`) and a unit the chat cites, so it must make sense without the rest of the page. Keep headings unique within a page and change them only with their links.
- Use `###` only to split a long task; don't go deeper.
- Inside a section: a short explanation, then numbered steps for procedures. Name buttons and labels exactly as the UI shows them, in **bold**. Mention what the user sees when something goes wrong and what to do about it.
- Plain Markdown only: no HTML, no screenshots (they go stale), relative links between pages (`[search](search.md#search-your-documents)`).
- Every page is listed in the index below.

## Index

<!-- One line per page: [Title](file.md) — what it covers. -->

- [Getting started](getting-started.md) — the areas of Knowcelium, your first documents and question, light and dark mode, using it on a phone
- [Sign in](sign-in.md) — signing in, coming back to the page you asked for, expired sessions, seeing who is signed in, signing out
- [Upload](ingestion.md) — uploading files, choosing the teams to share them with, following their processing, retrying failed uploads and processing, and for platform admins the health of connectors
- [Connectors](connectors.md) — what connected systems add to chat, which answers come from synced documents and which live, for platform admins registering services and setting connectors up, and a first walk-through with the showcase
- [Documents](documents.md) — browsing, opening and reading documents, their status, renaming, metadata, downloading, replacing, deleting
- [Sharing documents](sharing-documents.md) — who can see a document, sharing it with teams, the Shared with me filter, a team admin stopping sharing
- [Search](search.md) — one search, from the box in the sidebar or the Search page: documents by their best matching passage, conversations, pages and help sections, and opening a document at that passage
- [Chat](chat.md) — asking questions, sources, the searches the model chooses, choosing the model, restricting to documents, changing the prompt, stopping and retrying answers, managing conversations
- [Models](models.md) — whether the chat and embedding providers are available, which models are installed, how many tokens were used, and for platform admins pulling and deleting models
- [Document checks](document-checks.md) — findings about documents that repeat, replace or contradict each other or are due for review, and closing them with keep, replace or ignore
- [Teams](teams.md) — creating teams, adding and removing members by email, admin and member roles, leaving, renaming and deleting a team
- [Users](users.md) — the user list for platform admins, making someone a platform admin and taking the role away
- [Notifications](notifications.md) — the bell with unread notifications, opening what one is about, marking them as read, clearing them, and how long they are kept
