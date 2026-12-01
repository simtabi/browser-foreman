# Security

What Browser Foreman protects, and how. Report a weakness privately: see [SECURITY.md](../SECURITY.md).

## The server

- **Local by default.** `local` mode listens on a loopback address and refuses to start on any other; the loader
  enforces it. Every request whose Host header is not localhost is refused, so a web page cannot reach the server
  through DNS rebinding.
- **No cross-site requests.** A browser request whose Origin is another site is refused.
- **Every private request needs a caller.** Bookmarks, events, tokens, users and webhooks need a token or a signed-in
  session; only health, version and sign-in are open. Tokens are compared in constant time (the configured one) or by
  their SHA-256 (a person's). In `local` mode with no token configured, the API is refused rather than left open.
- **Roles.** viewer reads, editor changes bookmarks, owner manages people, tokens, webhooks, this computer's browsers
  and AI jobs.
- **The web page.** Its Content Security Policy allows scripts from the server and inline scripts carrying that
  response's nonce, nothing from other hosts. It needs `'unsafe-eval'` for Alpine, which compiles the page's own
  `x-*` attributes. Bookmark data is embedded as JSON with `<`, `>`, `&`, U+2028 and U+2029 escaped, so a title cannot
  end the script it sits in. In `local` mode the page carries the API token, but only for a browser signed in
  through a one-time link: `serve` and `browser-foreman open` make one (the second asks with the token from `.env`),
  it works once within two minutes, and it sets an `HttpOnly`, `SameSite=Strict` cookie signed with the token, good
  for 30 days and void once the token changes. Another program or person on this computer that loads the page gets
  only how to open it (the Host and Origin checks keep other sites out); in `accounts` mode it needs a session and
  carries only its CSRF token. One limit: browsers send a cookie to every port of a host, so a page you open from
  another server on `127.0.0.1` (any port) receives this one, and a hostile server could replay it to read the token.
  A program running as you can already read `.env`, so this adds exposure only toward another user's server you
  visit there. Changing the token (`BROFO_API_TOKEN` in `.env`, or Settings › Server settings) voids every such
  cookie.
- **Other sites' pages get nothing.** Besides the Origin check, a request a browser marks `Sec-Fetch-Site:
  cross-site` is refused unless it is following a link, so another site cannot even load an image from here.
- **This computer's browsers.** Opening links, restoring a session and closing tabs need the owner role, open only
  `http` and `https` addresses, and run only `open(1)` and the browsers' own automation. Reading tabs never starts a
  browser; private windows' pages are not kept or published unless the owner turns that on.
- **Which running browser** (macOS). To open *Set it up* in the browser copy a page is in, the server runs `lsof` and
  `ps` to find the process behind that page's connection (loopback only), then runs that browser's own executable,
  inside its `.app`, with its own profile folder and the fixed extensions page. Nothing from the request becomes a
  path, an address or an argument.
- **Browser extensions** connect when the owner approves their request in the page (matching the letters the
  extension shows) or pair with a one-time code that works once, for ten minutes, behind the sign-in limiter, and
  get their own revocable token. Only an extension's own origin may ask, and only from this computer. One copy of each
  browser is connected at a time: approving a copy revokes the other copies' keys, and the page can ask only its own
  browser's extension, through a content script that passes two questions and checks the page's real origin. They only talk to a server on this computer. Writing a workspace into a
  browser's bookmarks saves the browser's current bookmarks to the server first, refuses a workspace not read from
  that browser, and never moves or removes the browser's own top folders.
- **Headers.** Every response carries `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`,
  `Referrer-Policy: no-referrer` and a Content Security Policy limited to the server itself.

## Secrets

- The API token is read only from `.env` or the environment, never from JSON config files.
- `.env` must be `0600`; a file other users can read is refused. `config init` creates it `0600`.
- Tokens and webhook secrets are never printed, logged or returned by the API.

## AI and MCP

- **Off until configured, quiet until asked.** No bookmark leaves this computer until the owner creates an AI job.
  A job sends titles, addresses, folders and tags to the provider the owner chose: Anthropic's or OpenAI's API (keys
  from `.env` or the environment only), or a local Ollama. An assistant can answer jobs with its own model instead.
- **Answers are checked, not trusted.** A provider's answer must be the JSON the job asked for and may only name
  the bookmarks the job sent; tags are cleaned and capped in length and number. Applying them is a normal workspace change, undoable.
- **MCP is read-only by default.** The server speaks only stdio, to the client that started it. Write tools appear
  only with `mcp.writes`, can be limited to folders (`mcp.folders`) and clients (`mcp.clients`), and trash and
  rollback also need `confirm: true`. Everything returned from bookmarks, tabs and pages is wrapped as untrusted
  data, since a title can hold text written to steer an assistant.

## Webhooks

- Targets must be `http` or `https`, with no credentials in the URL. Link-local, multicast, unspecified and cloud
  metadata addresses are refused. Loopback is allowed, for local callbacks.
- Every delivery is signed: `X-Brofo-Signature: t=<unix>,v1=<HMAC-SHA256 of "t.body">`. Receivers should compare in
  constant time and refuse a timestamp more than five minutes old: [receive a webhook](recipes/receive-a-webhook.md).
- Secrets are at least 16 characters and live in `webhooks.json` (`0600`) in the state folder.

## Accounts

`server.mode: accounts` turns on sign-in. It is the mode to use when the server listens beyond loopback.

- **Host names.** Accounts mode is reached by names this program cannot know in advance, so it answers any Host
  unless `server.hosts` lists them; set it, and a request through any other name (DNS rebinding) is refused, loopback
  names excepted. Without it, a rebinding page still cannot act as anyone: sessions are cookies bound to the real
  name and tokens are never sent on their own, so it can read only what is open to everybody (health, version and
  the sign-in page).

- **Encrypt the traffic.** Over plain `http`, passwords, session cookies and tokens cross the network in clear text.
  Serve `https` directly with `server.tls_cert` and `server.tls_key`, or put a TLS proxy in front and list it in
  `server.trusted_proxy`: only from those addresses are `X-Forwarded-Proto` (which makes the cookie `Secure`) and
  `X-Forwarded-For` (which keys sign-in limits per client, not per proxy) believed. `serve` warns when `accounts` mode
  listens beyond this computer with neither.

- **Passwords** are hashed with argon2id (64 MiB, 3 passes, 2 lanes, 16-byte random salt) and stored as a PHC string;
  at least 12 characters. The CLI reads them without echo, or from `--password-stdin`, never from an argument.
- **Sign-in** costs the same time for an unknown name as for a wrong password. Five failures in 15 minutes lock that
  name from that address, and that address, out for 15 minutes (`429` with `Retry-After`); a name is never locked
  for everyone, so failing with the owner's name elsewhere cannot lock the owner out.
- **Sessions** are 256-bit random ids in an `HttpOnly`, `SameSite=Strict` cookie (`Secure` over TLS, served here or through a trusted proxy); only their
  SHA-256 is stored. They last `auth.session_ttl` (24 hours by default) and end at sign-out.
- **CSRF.** A change made with a session must send the session's `X-CSRF-Token`.
- **API tokens** are `brofo_` plus 256 random bits, shown once and stored as SHA-256. Disabling a person stops their
  tokens and sessions at once; removing them deletes both.
- **The last owner stays.** The API and the CLI refuse to demote, disable or remove the last owner who can sign in.
- In `accounts` mode the configured `BROFO_API_TOKEN` grants nothing; only people's own tokens count.
- **A new password signs the person out everywhere else.** Setting it through the API keeps only the session that
  set it (when it is theirs); `browser-foreman user passwd` signs them out everywhere.

## Locked workspaces and backups

- A locked workspace refuses every change in the store itself (`423`): edits, undo and redo, imports, rollback, and
  renaming or archiving it. Only unlocking is accepted.
- Backups hold no accounts, tokens, sessions or webhook secrets ([backup](tools/backup.md)), and restoring never
  replaces an existing workspace.
- Settings are changed through the API only by the owner, only from this computer (a loopback connection), and only
  within `settings.edit`, which the API itself cannot change. With the default `safe`, the server's mode, address,
  storage and token stay file-only, because a token that could change them could open the server to the network.
  With `all`, each of those needs an explicit confirmation. Secrets are write-only: no answer contains them.

## Releases

Binary releases run only on a pushed `vX.Y.Z` tag or a request naming one, and publish to the GitHub release only. A
test fails if the workflow gains any other trigger, stops calling the shared release workflow, or if
`src/.goreleaser.yaml` gains a block that publishes anywhere else.

---
[← Docs index](../README.md#documentation)
