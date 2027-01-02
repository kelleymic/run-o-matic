# Garmin import

Garmin gives each person a free, read-only personal key for their own data. Run-O-Matic never sees the key: a helper on your computer, or a relay you run online, holds it and passes on only your activity list, your activity files and your VO2 max.

Create the key in [Garmin Connect settings](https://connect.garmin.com/app/settings/personalApiToken). Garmin shows it once, and it expires after the time you choose (up to a year).

Load your older runs from a Garmin account export first. The import then adds what is new since your latest run.

## Helper on your computer

1. Unzip the helper for your computer and open it. It isn't signed by Apple or Microsoft, so the first time:
   - **Mac:** macOS blocks it. Open System Settings → Privacy & Security, scroll down, and choose Open Anyway.
   - **Windows:** choose More info, then Run anyway.
   - **Linux:** run `./run-o-matic-garmin-helper` in a terminal.
2. A page opens. Paste your Garmin key there and save it.
3. In Run-O-Matic, turn on Online features in Settings, open Garmin import, enter the code from the helper's page, and choose Connect.

The helper must be running when the app looks for new runs. It listens only on your own computer (127.0.0.1:8642). The key is kept in a file in your user settings folder, under `run-o-matic`.

To build it yourself, install [Go](https://go.dev) and run `go build` in `garmin/helper`. `go test` runs its tests.

## Your own online relay

Garmin's personal keys are meant for tools you run yourself, so each person needs their own relay. Do not share one.

1. In a [Cloudflare](https://dash.cloudflare.com) account, go to Workers & Pages → Create application → Start with Hello World!, and deploy it. Don't use the file uploader; it asks for `wrangler deploy`.
2. Open the Worker, choose Edit code, replace everything with `garmin/relay/worker.js`, and deploy.
3. In the Worker's Settings, under Variables and Secrets, add two secrets: `GARMIN_KEY` (your Garmin key) and `ACCESS_CODE` (a long random code, at least 16 characters).
4. In Run-O-Matic, open Garmin import, enter the access code and the Worker's address (`https://….workers.dev`), and choose Connect.
