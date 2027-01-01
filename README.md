# run-condition-pace-adjustment
Polling weather/humidity data for pace adjustment, calculated based on user's given run pace instead of giving them a percentage

**Try it: https://heatpace.dev**

## Who it's for

Runners in hot, humid places who train outside with a target pace and want to know how to adjust it for the day: people training for a race, following a plan, or leading a pace group.

The problem: on a hot day the first few minutes feel fine, so you start at your usual pace. Then the heat builds up, and you end up exhausted or cutting the run short. By the time it feels hard, it's too late to fix.

This gives you an adjusted pace before you start, which you can also set as a pace alert on your watch.

It's less useful for short intervals, where it's usually better to keep the pace and take longer rests.

## Status

Live at https://heatpace.dev. The page shows the adjusted paces for a city over the next 24 hours, and people can turn on a daily heat alert. See the [roadmap](#roadmap) for what's next.

## How it works

The city and target paces are in the page's address, so there are no accounts and anyone can share their link:

```
/?city=Houston,TX&paces=8:00,10:00
```

1. When someone opens a link, fetch the city's hourly forecast from the [Open-Meteo API](https://open-meteo.com/en/docs) (worldwide, no key needed, free for non-commercial use up to 10,000 calls a day) and save it to Postgres. If the saved one is less than an hour old, or the server already made 8,000 calls that day, use that instead.
2. Add temperature and dew point (both °F) for each of the next 24 hours. The higher the sum, the bigger the slowdown, from 0% at 100 or below to 8-10% at 171-180. Above 180 it reports "too hot" instead of a pace.
3. Apply the slowdown to each target pace, and merge neighboring hours that have the same result. The slowdown is a range, so one target pace becomes a fast and a slow end.
4. For people with alerts, get a new forecast at the time they picked, and send the alert if it's warm (temperature + dew point above 120) in the next 24 hours. Cool days stay quiet.

The browser remembers the last city and paces someone chose. The server only saves something for people who turn on alerts.

Example for a hot day, with target paces of 8:00 and 10:00 per mile:

```
5 AM – 8 AM              8:00 → 8:14–8:22
76–78° · dew 68–69°     10:00 → 10:18–10:27

8 AM – 12 PM             8:00 → 8:22–8:29
84–88° · dew 69°        10:00 → 10:27–10:36
```

The percentages are a general rule of thumb for runners, not medical advice.

## Run it locally

You need Go and Docker.

1. Create `.env` (ignored by git):

   ```
   DATABASE_URL=postgres://postgres:dev@localhost:5432/heatpace?sslmode=disable
   TEST_DATABASE_URL=postgres://postgres:dev@localhost:5432/heatpace?sslmode=disable
   WEB_DIR=internal/web
   ```

   `WEB_DIR` is only for development: see [Web page](#web-page). For alerts, add keys too: see [Alerts](#alerts).

2. Load `.env` into your shell. With [direnv](https://direnv.net), run this once and it loads whenever you enter the folder:

   ```sh
   direnv allow
   ```

3. Start Postgres, then the server:

   ```sh
   docker compose up -d
   go run .
   ```

The server creates its tables, and adds the cities from `internal/store/cities.csv`. Open http://localhost:8080 to use the page, or set `PORT` to use another port. Forecasts are fetched when someone opens a city, and right before an alert is sent.

The list has 31,605 places with at least 15,000 people, 3,411 of them in the US, from [GeoNames](https://www.geonames.org) ([CC BY 4.0](https://creativecommons.org/licenses/by/4.0/)). Outside the US, the `state` column has the country, such as `Bangkok,Thailand`. To make the file again from the newest data:

```sh
go run ./cmd/cities > /tmp/cities.csv && mv /tmp/cities.csv internal/store/
```

Restart the server afterwards. It adds new places and updates the population, but it never removes a place, because someone could have an alert for it.

To look at the saved forecasts:

```sh
docker compose exec db psql -U postgres heatpace -c "SELECT * FROM hourly_forecasts LIMIT 5"
```

## Tools

None of these are needed to run the server, but they help while working on it.

| Tool | What it's for | Install |
|---|---|---|
| [direnv](https://direnv.net) | loads `.env` when you enter the folder | `sudo apt install direnv`, then [hook it into your shell](https://direnv.net/docs/hook.html) |
| [air](https://github.com/air-verse/air) | restarts the server when you save a `.go` file | `go install github.com/air-verse/air@latest` |
| [golangci-lint](https://golangci-lint.run) | finds mistakes and formats the code | `go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0` |

**air:** run `air` instead of `go run .`. If a change doesn't show up, scroll up and look for a build error, because it keeps running the last version that worked. After changing `schema.sql` or `cities.csv`, stop it with Ctrl+C and start it again.

**golangci-lint:** the rules are in `.golangci.yml`, such as at most 120 characters per line.

```sh
golangci-lint run   # reports problems
golangci-lint fmt   # fixes the formatting
```

**Commit hook:** runs golangci-lint before each commit and fixes what it can. If it fixed something, it stops the commit, so you can check the change, `git add` it, and commit again. Turn it on once:

```sh
git config core.hooksPath .githooks
```

**Logs** show where each line was written, such as `source=internal/api/api.go:176`. In VS Code's terminal, Ctrl+click opens it. That's where the error was logged. To find where it started, search the code for the first words of its text, such as `get city`.

## Web page

The page is plain HTML, CSS and JavaScript in `internal/web`, with no build step. The files are built into the program.

For development, set `WEB_DIR=internal/web` in `.env` and start the server from the project's root folder. It then reads the files from that folder, so you only need to refresh the browser to see a change. Don't set it on a real server.

The API always uses miles and °F. The page converts to km and °C in `app.js`. It remembers the chosen units in the browser, and adds them to its address (`&units=km,F`), because on an iPhone, a new Home Screen icon only knows the address.

The table under "How is this calculated?" repeats the numbers of `tempDewBands` in `internal/pace/calculation_methods.go`. If you change one, change the other.

## Alerts

Alerts use web push: the server sends a message to the browser maker's push service (Google, Apple, Mozilla or Microsoft), which delivers it to the phone, even when the page is closed.

Turning alerts on sends a test alert and saves the browser, its city and the time in the `alerts` table. Every minute, the server looks for alerts that are due. If one can't be sent, it tries again after 5 minutes.

It needs a pair of keys. Without them, the server runs without alerts. Make them once per server and add them to `.env`:

```sh
go run ./cmd/pushkeys >> .env
```

Keep the private key secret. With new keys, everyone has to turn alerts on again. On a real server, also set `VAPID_SUBJECT` to its URL: the push services want to know who sends the alerts, and on an iPhone, a tap on an alert opens it.

Since iOS 18.4, iPhones show an alert without running `sw.js`, so it also arrives when the page hasn't been open for a while. For that, the alert has to be in the format of [Declarative Web Push](https://webkit.org/blog/16535/meet-declarative-web-push/).

Browsers only allow push on HTTPS or `localhost`. On an iPhone, the page also has to be added to the Home Screen and opened from there.

An icon on the Home Screen always opens the link it was made with. After a change, the page opened from the icon shows the newer settings that the browser remembers. For that, `manifest.json` must not have a `start_url`: the icon would open that page instead of the link. An iPhone uses the address that the page was loaded with, so after someone fills in the form, the page really opens the link instead of only changing the address.

## API

| Route | Does | Success |
|---|---|---|
| `GET /cities?q=aus` | returns up to 10 cities whose name contains the text | 200 and `[{"name": ..., "state": ...}]` |
| `GET /paces?city=Houston,TX&paces=8:00,10:00` | returns the adjusted paces for the next 24 hours | 200 and the paces |
| `GET /push/key` | returns the public key for push subscriptions | 200 and `{"key": ...}` |
| `POST /alerts` | sends a test alert to a browser and turns on alerts for it | 200, no body |
| `PUT /alerts` | changes the city and time | 200, no body |
| `DELETE /alerts` | turns alerts off; the body is `{"endpoint": ...}` | 200, no body |

Invalid input or an unknown city returns 400. Errors are plain text.

### Paces

- `city` is the name and state, as in `GET /cities`. Upper and lower case don't matter.
- `paces` is 1 to 5 target paces per mile, each from 3:00 to 30:00.

```sh
curl 'localhost:8080/paces?city=Houston,TX&paces=8:00'
```

```json
{
  "city": "Houston, TX",
  "forecast_at": "2026-07-01T04:12:00-05:00",
  "adjustments": [
    {
      "target_secs": 480,
      "blocks": [
        {
          "start": "2026-07-01T05:00:00-05:00",
          "end": "2026-07-01T07:00:00-05:00",
          "fast_secs": 494,
          "slow_secs": 502,
          "too_hot": false,
          "warm": true,
          "temp_low": 76,
          "temp_high": 78,
          "dew_point_low": 68,
          "dew_point_high": 69
        }
      ]
    }
  ]
}
```

- Times are in the city's time zone. `end` is the start of the last hour, so this block runs until 8 AM.
- `forecast_at` is when the forecast was fetched. It can be older if Open-Meteo is down, and it's null if there never was one. Then `blocks` is empty.
- `warm` is false when temperature + dew point is 120 or less, so the slowdown is only a few seconds per mile. The page leaves those hours out and says so.
- When `too_hot` is true, `fast_secs` and `slow_secs` are 0.
- The temperatures and dew points are in °F, rounded: the lowest and highest in the block.
- Every target pace has blocks with the same hours, because only the weather splits them.

### Alerts

`POST /alerts` takes this body. `subscription` is the browser's `PushSubscription`:

```json
{
  "subscription": {"endpoint": "...", "keys": {"p256dh": "...", "auth": "..."}},
  "city": "Houston, TX",
  "notify_at": "06:00",
  "timezone": "America/Chicago"
}
```

`PUT /alerts` takes the same with `"endpoint": "..."` instead of `subscription`, and returns 404 if alerts are off for that browser. `timezone` is the person's, which can differ from the city's.

The endpoint is secret: whoever has it can change that browser's alert. It's only sent in the body, so it doesn't end up in logs of addresses.

## Deployment

It runs on [Railway](https://railway.com), which builds the program from this repo without a Dockerfile. Merging to `main` deploys it. The domain goes through Cloudflare.

The server needs these variables:

| Variable | Value |
|---|---|
| `DATABASE_URL` | the address of the Postgres database |
| `VAPID_PUBLIC_KEY`, `VAPID_PRIVATE_KEY` | its own pair, not the one from your `.env`: see [Alerts](#alerts) |
| `VAPID_SUBJECT` | `https://heatpace.dev` |

- Railway sets `PORT`. Leave out `WEB_DIR` and `TEST_DATABASE_URL`, which are for development.
- Keep "Serverless" off: a sleeping server doesn't send alerts.
- Set the healthcheck path to `/`. Railway then waits until a new version answers before it replaces the old one.
- Keep the app and the database in the same region, because each request makes several queries.
- In Cloudflare, set Browser Cache TTL to "Respect Existing Headers". Otherwise browsers keep the old page for hours after a deploy.

To see the logs, with times in UTC:

```sh
railway logs --service web
```

## Tests

```sh
go test ./...
```

The database tests need Postgres running and `TEST_DATABASE_URL` set. **Without it they're skipped, and the run still passes**; add `-v` to see what was skipped. Each test uses its own temporary schema, so your local data isn't touched.

For the total coverage, or to see untested lines in the browser:

```sh
go test -coverprofile=coverage.out ./...
go tool cover -func=coverage.out | tail -1
go tool cover -html=coverage.out
```

CI runs the tests against its own Postgres and fails if total coverage is below 70%. It also runs golangci-lint, and `govulncheck`, which looks for known security problems in the code and its dependencies. To run golangci-lint before each commit, turn on the commit hook: see [Tools](#tools).

Once a month, Dependabot opens pull requests with updates for the dependencies.

## Branches

Work happens on short-lived branches, merged into `main` through a pull request once CI passes. Small fixes, such as a typo, can go straight to `main`.

Branch names are `type/short-description`, in lowercase with hyphens, such as `feat/settings-in-link`:

| Type | For |
|---|---|
| `feat` | something new the program can do |
| `fix` | a bug |
| `refactor` | same behavior, reorganized code |
| `chore` | everything else: CI, Docker, docs, dependencies |

## Roadmap

### Done

- [x] Pace adjustment from temperature + dew point
- [x] NWS hourly forecast client, with `httptest` tests
- [x] Rest-of-day pace ranges for multiple locations, grouped by hour
- [x] A rule for when it's warm enough to notify
- [x] CI: formatting, lint, tests, minimum coverage

### 1. Database

- [x] Postgres running locally with Docker Compose
- [x] Tables: `cities`, `hourly_forecasts`, `alerts`
- [x] Save forecasts: upsert by city and hour
- [x] Forecast tests against a real Postgres, locally and in CI
- [x] Read forecasts for a city between two times
- [x] Save, change, and delete alerts, with tests

### 2. Weather job

- [x] Fetch the forecast right before sending an alert
- [x] Forecasts from Open-Meteo instead of NWS, which only covers the US
- [x] Fetch the forecast for other cities when someone opens them
- [ ] Delete forecasts older than 30 days
- [x] Graceful shutdown: wait for requests in progress before exiting
- [x] Remove `config.json` and its code, now that cities come from the database

### 3. API

- [x] US city list from GeoNames
- [x] Cities from the rest of the world
- [x] Stop at 8,000 forecast calls a day, below the free limit
- [x] `GET /cities?q=`: search cities by name
- [x] `GET /paces`: adjusted paces for the next 24 hours, in the city's time zone, with the settings in the address

### 4. Notifications

- [x] Turn on web push alerts from the page, with a test alert
- [x] Let people choose the notification time, in their own time zone
- [x] Send the daily alert: every minute, find who is due, send it if it's warm, and plan the next day
- [ ] Handle more than 100 due alerts per minute

### 5. Web page

- [x] Form with a city search, and a credit to GeoNames
- [x] See the paces for the next 24 hours, and edit them
- [x] Settings in the address, with a Share button
- [x] Remember them in the browser (`localStorage`), so returning visitors see their paces
- [x] Check on an iPhone that a Home Screen icon keeps the settings from the link
- [x] Show the temperature and dew point, and explain the calculation
- [x] Link to a feedback form
- [x] Switch between miles and km, and °F and °C

### 6. Deployment

- [ ] Replace the old ntfy topic before making the repo public or sharing it
- [ ] Docker image for the app
- [x] Host it with HTTPS
- [x] Move the database to the same region as the app
- [ ] Share it with testers and ask whether they used the numbers

### Later

- [ ] Alert on sudden warm-ups compared with the last few days, instead of every hot day
- [ ] WBGT from the NWS grid data, to account for sun and wind
- [ ] Check the slowdown against real runs, and adjust it per person from feedback
