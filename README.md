# Run-O-Matic

A single-page app that displays and analyzes runs from GPS recordings, mostly from Garmin watches.

## Run it

Open <https://kelleymic.github.io/run-o-matic/>, or download `index.html` and open it in a browser. There is nothing to install or build. Run files (FIT, GPX, TCX and similar) are read in the browser.

Runs you choose to keep are saved in the browser, separately for the web address and for a downloaded copy.

Map tiles, weather, elevation, places, routing, and Garmin and Strava import need the network. They are off until **Online features** is switched on in Settings.

## Names and races

Any run can be renamed. The app suggests which runs were races, from Garmin's or Strava's race tag, the run's name, or a race distance run much faster than usual, and you accept, reject or change each one. The Races page lists them with official distance and time.

Names and race marks are kept in the browser. **Back up names, races and settings** in Settings saves them to a file.

## Import directly from Garmin or Strava

Garmin does not let a web page read your data, so something small has to sit in between. Choose one:

- **Helper** (Mac, Windows, Linux): a small program that runs on your own computer and holds your Garmin personal key.
- **Online relay**: the same thing in your own Cloudflare account, for use from any device.
- **Strava**: works from the app itself, but Strava requires a paid subscription for this kind of access.

Setup for the helper and the relay is in [garmin/README.md](garmin/README.md).

## Known issues

- Garmin import through the online relay works with a real account. The helper and Strava import have only been tested against simulated services.
- VO2 max is Garmin's own value where the files include it. Otherwise it is a rough estimate from pace, hills and heart rate.
