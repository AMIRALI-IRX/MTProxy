# tools/dev

Throwaway scripts used while building the panel — **not** part of the product
and not needed for installs, upgrades or normal operation.

All of them drive a headless Chrome over the DevTools protocol
(`http://127.0.0.1:9333`, then `Page.navigate` / `Runtime.evaluate` /
`Page.captureScreenshot`) against a panel running locally on `127.0.0.1:18085`.
They were used to check layout gaps and to capture the panel screenshots that
live in `docs/screenshots/`.

| Script | What it does |
|---|---|
| `gapcheck.js` | Measures vertical gaps between link rows and the action bar on the subscription modal; scrolls the monitoring page to confirm the ambient layer. |
| `copytap.js` | Clicks the "copy link" affordance and reads back the clipboard/state. |
| `glass32.js` | Captures UI details at a 360×780 mobile viewport with device scale factor 2. |
| `headshot.js` | One-shot screenshot of the current page. |
| `gapall.js` | Runs the gap check across several modal states in sequence. |

They contain **demo values only** (placeholder proxy names and a fake
`dd0011…` secret). To run one:

```bash
# Chrome must already be listening on 9333 with --remote-debugging-port
node tools/dev/gapcheck.js
```

The paths inside assume a Linux dev box (`/home/...`); adjust them if you run
them elsewhere.
