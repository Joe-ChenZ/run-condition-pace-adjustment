# run-condition-pace-adjustment
Polling weather/humidity data for pace adjustment, calculated based on user's given run pace instead of giving them a percentage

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
  "locations": [
    { "name": "houston", "lat": 29.76, "lon": -95.37 }
  ]
}
```

Then run:

```sh
go run .
go test .
```

## Roadmap

### Version 1: a daily message on my phone

- [x] Pace adjustment from temperature + dew point
- [x] NWS hourly forecast client
- [x] Multiple locations
- [x] Rest-of-day pace ranges, grouped by hour
- [ ] `formatMessage`: build the output as a string, with tests
- [ ] Push notification through ntfy, behind a `Notifier` interface
- [ ] Client tests with `httptest` and a saved NWS response
- [ ] CI: formatting, lint, tests
- [ ] Daily schedule with a systemd timer

### Later

- [ ] WBGT from the NWS grid data, to account for sun and wind
- [ ] Docker and deployment
- [ ] Calibrate the slowdown with my own COROS runs and past weather
- [ ] Multiple users, each with their own base pace and locations
