# run-condition-pace-adjustment
Polling weather/humidity data for pace adjustment, calculated based on user's given run pace instead of giving them a percentage

## Who it's for

Runners in hot, humid places who train outside with a target pace and want to know how to adjust it for the day: people training for a race, following a plan, or leading a pace group.

The problem: on a hot day the first few minutes feel fine, so you start at your usual pace. Then the heat builds up, and you end up exhausted or cutting the run short. By the time it feels hard, it's too late to fix.

This gives you an adjusted pace before you start, which you can also set as a pace alert on your watch.

It's less useful for short intervals, where it's usually better to keep the pace and take longer rests.

## How it works

1. Fetch the hourly forecast for each location from the [National Weather Service API](https://www.weather.gov/documentation/services-web-api) (US only, no key needed).
2. Add temperature and dew point (both °F). The higher the sum, the bigger the slowdown, from 0% at 100 or below to 8-10% at 171-180. Above 180 it reports "too hot" instead of a pace.
3. Apply the slowdown to the base pace range, and merge neighboring hours that have the same result.

Example output on a hot day, with a base pace of 9:00-10:00 per mile:

```
houston
5 AM-7 AM    9:16-10:27
8 AM-10 AM   9:24-10:36
11 AM-5 PM   9:32-10:48
```

The percentages are a general rule of thumb for runners, not medical advice.

## Usage

Create `config.json` (ignored by git):

```json
{
  "title": "Run pace",
  "locations": [
    { "name": "houston", "lat": 29.76, "lon": -95.37 }
  ]
}
```

`title` is the notification title. A notification is sent only when temperature + dew point is above 120 in the first forecast hour, so cool days stay quiet.

Create `.env` (also ignored by git) with your [ntfy](https://ntfy.sh) topic. Anyone who knows the topic can read the messages, so make it long and random:

```
NTFY_TOPIC=runs-your-random-string
```

Then run (the first command is for bash, the second for fish):

```sh
env $(cat .env) go run .
env (cat .env) go run .
```

## Roadmap

### Done

- [x] Pace adjustment from temperature + dew point
- [x] NWS hourly forecast client, with `httptest` tests
- [x] Rest-of-day pace ranges for multiple locations, grouped by hour
- [x] Push notification through ntfy
- [x] Notify only when it's warm enough to matter
- [x] Settings in `config.json`, ntfy topic in an env var
- [x] CI: formatting, lint, tests

### Version 1: one page per city, no server

Goal: get it in front of a few Houston runners by the next warm morning, and see if they come back to it.

- [ ] Pace chart: common target paces by time of day, replacing the hardcoded range
- [ ] Write the chart to an HTML page for each city
- [ ] One ntfy topic per city, with a link to the page in the notification
- [ ] Replace the old ntfy topic, then make the repo public (needed for free GitHub Pages)
- [ ] GitHub Actions schedule: rebuild the pages, notify on warm mornings
- [ ] Remember a visitor's pace in their browser and highlight its row
- [ ] Share it with testers and ask whether they used the number

### Version 2: personal profiles, with a running service

Start this when people want their own pace or location, or as a server-side learning project.

- [ ] SQLite `profiles` table: random ID, location, target pace, ntfy topic
- [ ] Form to create a profile, and a private page (`/p/{id}`) to check today's pace, edit, or delete
- [ ] Cookie so returning visitors land on their own page
- [ ] Cache forecasts per location
- [ ] Daily send inside the program, with graceful shutdown
- [ ] Docker and deployment to a small VPS, with HTTPS
- [ ] Web push, so people don't need the ntfy app

### Later

- [ ] Alert on sudden warm-ups compared with the last few days, instead of every hot day
- [ ] WBGT from the NWS grid data, to account for sun and wind
- [ ] Check the slowdown against real runs, and adjust it per person from feedback
