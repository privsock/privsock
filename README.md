# Privilege Socket (privsock)

A connection manager to reach your servers **through the PAM access gateway**, without
handling connection strings or tokens.

- Sign in once to the PAM platform (password, mobile push, OTP code, SMS, e-mail, phone
  call or your company's identity provider).
- All the machines you are entitled to are listed automatically.
- Double-click: the session opens in a tab.

| | |
|---|---|
| **RDP** (Windows) | Remote desktop in a tab, side by side with other sessions, detachable into its own window, full screen, file drag and drop, shared folders; a domain account connects to the machine you choose |
| **SSH** (Linux, Unix) | Built-in terminal, detachable into its own window |
| **SFTP** | Two-pane file transfer (your computer / the server) |
| **PostgreSQL** | Database explorer, SQL editor, data editing, role management, `psql` console |
| **MySQL / MariaDB** | The same database tab: explorer, SQL editor, data editing, account management, `mysql` console |
| **Oracle** | The same database tab: schemas, PL/SQL, `DBMS_OUTPUT`, users and roles, `sqlplus` console |
| **PSM** | Vaulted accounts through the session manager, including accounts that only open there (websites, applications…): the platform's HTML5 gateway in a session window of its own, isolated from the application; the connection component is chosen when the account has several, and the machine for a domain account |
| **Access requests** | Request access to targets that need an approval, follow and cancel the requests, give a justification |

Available for **macOS**, **Windows** and **Linux**, in English, French, German, Spanish and
Italian. Website and downloads: **https://privsock.gitlab.io/privsock/** (mirrored on
GitHub: https://github.com/privsock/privsock, https://privsock.github.io/privsock/; issues
and contributions go to GitLab).

## Installation

Download the archive for your system from the **[website](https://privsock.gitlab.io/privsock/)** or the project's
**Releases** page.

### Windows

1. Extract `privsock-<version>-windows-amd64.zip`.
2. Run `privsock.exe`.

The application is not signed: if Windows SmartScreen blocks it, click **More info**, then
**Run anyway**. Windows 10 or 11 is required (the WebView2 component, already present on
these systems, renders the interface).

### macOS (Apple Silicon, macOS 12 or later)

1. Extract `privsock-<version>-macos-arm64.zip`.
2. Drag **Privilege Socket** into the **Applications** folder.

The application is not notarized by Apple, so macOS refuses to open it the first time. Go to
**System Settings → Privacy & Security** and click **Open Anyway**. Or, in Terminal:

```bash
xattr -dr com.apple.quarantine "/Applications/Privilege Socket.app"
```

### Linux (x64, ARM64)

1. Extract `privsock-<version>-linux-amd64.tar.gz` (x64) or
   `privsock-<version>-linux-arm64.tar.gz` (ARM64).
2. Run `./privsock`.

Required libraries (Debian 12, Ubuntu 22.04 or later):

```bash
sudo apt install libgtk-3-0 libwebkit2gtk-4.1-0
```

## Getting started

1. Enter your PAM login (for example `first.last@company.com`). Your platform is found
   automatically; otherwise, enter its subdomain under **Advanced options**.
2. Complete the requested authentication (push notification, code…).
3. Your machines appear on the left, grouped by domain, platform, access method or network.
   **Double-click** one of them (or press Enter) to connect.
4. Right-click a machine for other actions: SFTP file transfer, `psql` console, favorites…

The PAM session is not kept: you authenticate again each time the application starts.

### Tiles and windows

Sessions can sit side by side in the main window: drag a tab to an edge of the session area
(left, right, top, bottom) to split it, or into another tile to move it there; drag the
separators to resize (double-click: equal sizes). Right-click a tab for **Split right**,
**Split down**, **Move to tile**, **Detach**. Drag a tab out of the window, or click its
**Detach** button, to open the session in its own window (RDP, SSH, CLI consoles, database
tabs) — it keeps running, nothing reconnects; closing that window brings it back.
Shortcuts: `⌘/Ctrl + \` split right, `⌘⌥/Ctrl+Alt + arrows` move between tiles.

### Custom views and networks

Above the search, choose **All targets** or a custom view: your own lists of machines in the
order you want, in sections (drag and drop, `Alt + ↑/↓`). Right-click a machine → **Add to
view**. When a target has no PAM network, choose one for it (detail panel → Network, saved on
this computer only), or a default network per tenant (**Settings → PAM networks**).

### Notifications

The bell (top right) keeps the history of the messages shown during the session, with
filters and search. The connection progress (authentication, PAM gateway, session) is shown
in the tab while it opens.

### System tray

The application stays available in the menu bar (macOS) or the notification area (Windows,
Linux): show the window, jump to an open session, open a favorite, or quit. Closing the
window keeps the application running there, with its sessions; use **Quit** to close
everything. When you close the window, a message reminds you of it: choose **Don't show
again**, or **Quit on close** to quit whenever the window is closed. Both options are
also under **Settings → General**.

### Several tenants

You can be signed in to several PAM tenants at once: click the **Add a tenant** button
(next to your name, top right) and sign in to the other tenant. Each tenant's machines get
their own branch in the tree ("PAM · acme", "PAM · globex"), and their sessions open side by
side. Click the tenant list next to your name to sign out of one of them: its tabs are
closed, the others stay open. A local entry can be tied to a tenant in its edit dialog
(**PAM tenant**); otherwise it uses the only tenant signed in.

### Shortcuts

| Shortcut | Action |
|---|---|
| `⌘/Ctrl + F` | Search for a machine |
| `F5` | Refresh the list |
| `⌘/Ctrl + N` | New local entry |
| `⌘/Ctrl + Shift + W` | Close the current tab |
| `⌘/Ctrl + \` | Split right with the current tab |
| `⌘⌥/Ctrl+Alt + arrows` | Move between tiles |
| `Ctrl + Alt + Enter` | Full screen (detached RDP session) |

Tabs can be reordered by drag and drop.

## Remote desktop (RDP)

- **Detach**: this button in the session bar moves the session into its own window, without
  reconnecting. It can then go **Full screen**; the toolbar slides in when the pointer
  reaches the top edge.
- **Keyboard**: if the characters you type come out wrong (for example a French keyboard on
  a US server), switch the **Keyboard** button of the session bar to **Characters** mode and
  pick the server's layout. The default mode, **Physical keys**, expects the same layout on
  both sides.
- **Copy and paste**: text copied on your computer can be pasted in the session, and text
  copied in the session can be pasted on your computer (**Settings → RDP → Shared
  clipboard**, on by default; the server policy must allow it). Where the clipboard is
  blocked, the **Type clipboard** button types the content of your clipboard instead.
- **Files**: drag files from Finder or Explorer onto the session. They land in the
  **exchange folder**, available in the session as `\\tsclient\Transferts` (and on your
  computer as `Privsock Transferts` in your home folder). Other folders can be shared under
  **Settings → RDP → Drives and files**.
- **Sharpness and smoothness**: on high-density displays (Retina…), the session uses the full
  resolution. When the server has no graphics acceleration, the application switches by
  itself to a lighter resolution to stay smooth. Setting: **Settings → RDP → Embedded
  session resolution**. The **Resolution** button of the session bar fits the session to the window
  again if it did not follow a resize.
- Sound is not available in the embedded session yet. An external RDP client can be used
  instead (Settings → RDP).

## Terminal and file transfer (SSH / SFTP)

- The terminal uses your system's OpenSSH client (included in macOS, Linux and Windows
  10/11). A built-in engine, without OpenSSH, is available in the settings.
- **Terminal theme**: **Settings → SSH → Terminal theme**. Pick a built-in theme (Darcula,
  Monokai, Dracula, One Dark, Nord, Solarized, high contrast…) or click **Customize** to
  create your own from the one shown and adjust each color, with a live preview. Themes can
  be shared: **Export** copies a theme as JSON, **Import** reads one from the clipboard
  (also accepts Windows Terminal color schemes).
- **File transfer**: right-click an SSH machine → **File transfer (SFTP)**. Your computer is
  on the left, the server on the right.
  - drag files from one pane to the other, or from Finder / Explorer;
  - right-click to rename, delete, create a folder, download or upload;
  - folders are copied with their content, and the application asks before overwriting a
    file.

## Databases (PostgreSQL, MySQL, MariaDB, Oracle)

Double-clicking a PostgreSQL, MySQL, MariaDB or Oracle database opens a tab with:

- the **explorer**: databases, schemas (PostgreSQL), tables, views, functions and
  procedures, columns, indexes, roles or accounts… Right-click for administration actions;
  the SQL is always shown before it runs;
- **SQL consoles** with syntax highlighting, completion and results in a grid, in
  auto-commit or manual transaction mode;
- the **data editor**: filter, sort, edit cells, add or delete rows, then save everything at
  once (MySQL: tables with a primary key; Oracle: by primary key or `ROWID`);
- the **command-line console** (right-click → psql / mysql / sqlplus console), if `psql` 16
  or later, the `mysql` client of MySQL 5.7+ or MariaDB, or `sqlplus` (Instant Client) /
  `sql` (SQLcl) is installed.

MySQL accounts (`user@host`) are edited with their password, lock, global privileges and
roles. MySQL has no schemas, sequences or materialized views: those actions are only offered
for PostgreSQL.

Oracle needs the **service name** of the database (for example `FREEPDB1`): it is asked the
first time and remembered for the connection (local entries have a "Service name" field; the
"Service name…" button of the tab changes it). The console runs SQL and PL/SQL scripts the
SQL*Plus way (`;` ends a SQL statement, a line holding only `/` ends a PL/SQL block),
shows `DBMS_OUTPUT` and compilation errors, and EXPLAIN shows the `DBMS_XPLAN` plan. Schemas
are users: users and roles are edited with their password, lock, system privileges, granted
roles and the DBA role.

## MFA caching

Right-click a machine → **PAM connection string**: besides the connection strings, it shows
or copies the platform's temporary secret for that protocol (RDP password, database token)
or exports the temporary SSH key, so that other tools (RDP, SSH or database clients) can be
used without authenticating again. Secrets are fetched only when you ask for them.

## Network proxy

**Settings → Proxy** (also on the sign-in page, under Advanced options): every connection of
the application — PAM platform, RDP, SSH and SFTP, databases, PSM sessions and command-line
clients — goes through:

- **the system proxy** (default): macOS and Windows network settings, automatic
  configuration script included; on Linux the `HTTPS_PROXY`, `HTTP_PROXY` and `NO_PROXY`
  variables;
- **a manual proxy**: `http://host:port`, or `https://host:port` to reach the proxy over
  TLS, with a list of exceptions (domains, addresses, networks) reached directly;
- **no proxy**.

Proxy authentication is not supported. RDP and PSM sessions use port 443; SSH uses port 22,
or 443 when 22 does not answer (blocked by the network or the proxy); PostgreSQL (5432),
MySQL (3306) and Oracle (2484) need the proxy to allow those ports. The
**Test the connection** button checks the settings shown before you save them (add `:22`,
`:5432`… to test another port). PSM session windows follow the manual proxy from macOS 14.

## Useful settings

- **Language**: Settings → General → Language (the system language by default).
- **Theme**: dark or light.
- **Local entries**: add machines that are not in the PAM portal (`⌘/Ctrl + N`), organize
  them in folders, mark your favorites.

## Reporting a problem

1. **Settings → General → Diagnostics**: check **Enable diagnostic logs**.
2. Reproduce the problem.
3. Click **Create a report…**: a `.zip` file is saved (in Downloads by default).
4. Attach it to your report, then disable the logs.

The report contains no password or key, but it does contain user, machine and gateway
names.

## Security at a glance

- Temporary passwords and keys are never written to disk, except the SSH key used by
  OpenSSH: it is stored in a file readable only by you and deleted when the session ends.
- RDP connections are refused when the gateway does not present a certificate trusted by
  your system (macOS, Linux). SSH gateway keys are remembered: an unexpected change blocks
  the connection.
- Only the exchange folder and the folders you chose are visible from RDP sessions.

## Development

Building, architecture, CI and technical choices are described in [`AGENTS.md`](AGENTS.md).

## License

Copyright © 2026 Jérôme Coste (Kalybus).

Privilege Socket is free software: you can redistribute it and/or modify it under the
terms of the [GNU General Public License](LICENSE) as published by the Free Software
Foundation, either version 3 of the License, or (at your option) any later version. It is
distributed in the hope that it will be useful, but **without any warranty**; without even
the implied warranty of merchantability or fitness for a particular purpose.

The application includes third-party components (FreeRDP, OpenSSL, OpenH264, Go modules,
npm packages) under their own licenses, listed in
[`THIRD_PARTY_NOTICES.txt`](THIRD_PARTY_NOTICES.txt) and shipped with every release.
