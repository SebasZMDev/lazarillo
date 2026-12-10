# Lazarillo

*Your night guide to the web.* An MCP server and Chrome extension that let an AI assistant read,
research and operate the web **in your own browser**, and ask you before doing anything that matters.

![Approval window](docs/confirm.png)

The repository and binary are called `lector-web`; Lazarillo is the name you see in Chrome.

## What it does

| Tool | What it is for |
|---|---|
| `leer` | Read a page as clean Markdown. Falls back to headless Chrome when the page needs JavaScript. |
| `investigar` | Search the web and return the relevant passages of several sources, with URL and date. |
| `navegar` | Drive a work tab in your Chrome: open, look, click, type, choose, screenshot, list downloads, upload. |

Before paying, sending, publishing, deleting or uploading, the extension opens its own window and
waits for you. Neither the page nor the assistant can press that button.

> The interface, tool descriptions and messages are in **Spanish**. Developed and tested on Windows.

## How it works

```
Assistant ──stdio──> lector-web (Go) ──127.0.0.1:47600──> Chrome extension ──> your tab
                        │
                        └── leer / investigar (no extension needed)
```

One binary is both the MCP server and the local bridge; the bridge starts on its own.

## Install

Requirements: [Go](https://go.dev/dl/) 1.27+, Google Chrome 121+, and an MCP client such as Claude Code.

```powershell
git clone https://github.com/SebasZMDev/lazarillo.git
cd lazarillo
go build -o lector-web.exe .
claude mcp add lector-web --scope user -- "$PWD\lector-web.exe"
```

`leer` and `investigar` work from here. For `navegar`:

1. Open `chrome://extensions`, turn on **Developer mode**, choose **Load unpacked** and pick the `extension/` folder.
2. Run `.\lector-web.exe clave` to print the pairing key.
3. Click the extension icon, paste the key and save. It shows *conectada* once a session uses `navegar`.

To upload files, put them in `lector-web-subidas` inside your user folder (or point
`LECTOR_WEB_SUBIDAS` somewhere else).

To update after pulling, run `.\compilar.ps1`: it keeps the previous binary and restores it if the build fails.

## Also from the terminal

```powershell
.\lector-web.exe leer https://example.com
.\lector-web.exe investigar "first question" "same question, other words"
```

## Safety

The pages you visit are untrusted, so the design assumes one of them will try to steer the assistant.

- Page content is labelled as external data and indented, so it cannot pose as tool output.
- The extension evaluates its script in an isolated world and re-checks the element right before clicking.
- `DELETE` requests are blocked until you approve them.
- Uploads only come from one folder, network paths are rejected before touching the disk, and they
  always ask, even on exempted sites.
- Pages opened by `investigar` cannot reach your machine or local network, redirects included.
- Screenshots mask password fields and blank out embedded frames.
- The assistant does not solve CAPTCHAs.

### Known limits

The approval window is a safety net, not a sandbox:

- It does **not** detect JavaScript buttons without risk words, `POST`/`PUT`/`PATCH` sent by
  `fetch` (these are reported after the click, not blocked), or `GET` links that delete things.
- It cannot act inside iframes or shadow DOM.
- Screenshots can show other personal data from your logged-in sessions.
- `leer` accepts local and intranet addresses on purpose.
- A program on your computer that takes port 47600 before the bridge could capture the pairing key.
- Chrome shows its debugging banner while the extension is in use.
- Two assistant sessions in the same window can take the active tab from each other.

## Development

```powershell
go test ./...                              # includes tests that open Chrome
go test -short ./...                       # without Chrome
node --test extension/pruebas/*.test.js    # extension logic
```

| Path | Contents |
|---|---|
| `internal/lector/` | Fetching, Markdown extraction, rendering, search |
| `internal/servidor/` | MCP tools |
| `internal/puente/` | Local bridge between server and extension |
| `extension/` | Manifest V3 extension |

## License

[MIT](LICENSE)
