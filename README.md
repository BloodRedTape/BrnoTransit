# Brno Transit

A small, server-rendered journey planner for Brno public transport (IDS JMK).
It finds the connection that gets you to your destination **as early as
possible**, starting from right now.

The official DPMB app sorts connections by time spent on board, which helps
with time-limited tickets. This app sorts by **earliest arrival** instead.

## Features

- **Search screen:** from/to stop inputs with an accent-insensitive
  autocomplete. `Kra`, `Krá` and `kralovo` all find *Královo Pole*; the
  server also accepts names without diacritics.
  - **My location:** the 📍 button in the From field uses the browser's
    geolocation as the start. Journeys then begin with a walk from your
    position to a nearby station (see [Starting from your location](#starting-from-your-location)).
    Coordinates are rounded to 4 decimals (~11 m) before they go into the URL.
  - **Search mode:** a red dropdown next to the Search button picks
    **Fastest** (arrival) or **Shortest** (trip, see [Shortest trip](#shortest-trip)).
    The choice is kept when going back from results.
- **Results screen:** every distinct combination of trips (~6 by default, up to 30 via `n`;
  "Show more connections" adds 6; it and the ↻ refresh button in the header
  reload the list in place, without a page reload), sorted by arrival time; on equal
  arrival, the one departing earlier comes first. A Fastest | Shortest switch
  changes between **Fastest arrival** and **Shortest trip** (see
  [Shortest trip](#shortest-trip)). Each card
  shows line badges in official colours, platforms, intermediate stop count,
  walking transfers and guaranteed connections. See
  [Which connections are shown](#which-connections-are-shown).
- **Map screen** (`/map`): the route on a vector map, coloured per line, with
  start/end markers and transfer points. Rides follow the real street/track
  geometry from the city's route layer (see [Route shapes](#route-shapes)).
  - The whole journey is encoded in the link, so map links keep working after
    a server restart.
  - Optional **Live** switch shows the real-time position of the **exact
    vehicles you will ride** in this plan, one per leg. It also shows a status
    line per leg: delay, "trip hasn't started yet, leaves X at HH:MM", or "no
    live position yet". While a vehicle is still on its way to your boarding
    stop, its remaining path is drawn at 40 % opacity. Updates are pushed via
    Server-Sent Events (see [Live vehicles](#live-vehicles)).
- **PWA:** installable, with a service worker, an offline fallback page and
  cache-busted assets.
- **Light/dark theme** following the system setting, including the map style.

## Running

Requires Go 1.27+.

```sh
go run ./cmd/server
```

Then open <http://localhost:8080>.

On first start two files are downloaded:
- the GTFS feed (~6 MB) to `data/gtfs.zip`;
- the route geometry (~2 MB) to `data/routes.geojson`.

| Flag            | Default                               | Description                                                   |
|-----------------|---------------------------------------|---------------------------------------------------------------|
| `-addr`         | `:8080`                               | HTTP listen address                                           |
| `-cache`        | `data/gtfs.zip`                       | Path of the cached GTFS feed                                  |
| `-gtfs-url`     | `https://kordis-jmk.cz/gtfs/gtfs.zip` | GTFS feed URL                                                 |
| `-ttl`          | `4h`                                  | GTFS cache lifetime                                           |
| `-shapes-url`   | city `transit_routes` layer (GeoJSON) | Route geometry source; empty string disables real shapes      |
| `-shapes-cache` | `data/routes.geojson`                 | Path of the cached route geometry                             |
| `-shapes-ttl`   | `168h` (7 days)                       | Route geometry cache lifetime                                 |
| `-live-url`     | KORDIS stream (see below)             | Real-time vehicle stream; empty string disables it            |
| `-mock`         | `false`                               | Use the mock planner with fake data (UI work offline)         |

Service workers need HTTPS except on `localhost`. To test the PWA on a phone,
put the server behind HTTPS (a reverse proxy or a tunnel).

### Docker

The image is a static binary on `gcr.io/distroless/static` (non-root). It
listens on plain HTTP `:8080` and keeps both caches in the `/data` volume.

With Compose (publishes the app on port **23461**):

```sh
docker compose up -d --build
```

Or plain Docker:

```sh
docker build -t brno-transit .
docker run -d --name brno-transit -p 23461:8080 -v brno-transit-data:/data brno-transit
```

To pass extra flags, override the entrypoint arguments (e.g. append
`-live-url ""` to disable live positions). The server shuts down cleanly on
`SIGTERM`, so `docker stop` closes SSE connections immediately.

Behind Caddy, which provides HTTPS and needs no special settings for SSE:

```
transit.example.com {
	reverse_proxy 127.0.0.1:23461
}
```

## Data sources

| What                    | Source                                                                                          |
|-------------------------|-------------------------------------------------------------------------------------------------|
| Timetables              | GTFS feed from KORDIS JMK (also listed on data.brno.cz)                                          |
| Real-time positions     | ArcGIS GeoEvent WebSocket `wss://gis.brno.cz/geoevent/ws/services/Kordis_stream/StreamServer/subscribe` |
| Route geometry          | City of Brno ArcGIS layer `transit_routes` (`services6.arcgis.com/fUWVlHWZNxUvTUh8/.../transit_routes/FeatureServer/0`), listed on data.brno.cz |
| Base map                | [VersaTiles](https://versatiles.org) vector tiles (`colorful` / `colorful-dark`), © OpenStreetMap contributors |
| Map renderer            | MapLibre GL JS 5.24.1 from unpkg (loaded with SRI)                                              |

Notes:
- The GTFS feed has no `shapes.txt`. Ride geometry therefore comes from the
  city's `transit_routes` layer and is matched to stops (see
  [Route shapes](#route-shapes)).
- The real-time stream sends every vehicle's position once every **~10
  seconds**, in batches. Live markers update at that rate.
- `LastStopID` / `FinalStopID` in the stream are the numeric part of GTFS stop
  IDs (`U1559Z2` → `1559`, i.e. the station). This is what links a live
  vehicle to a GTFS trip.
- The stream's `Course` (vehicle duty) cannot be linked to trips because
  `block_id` is empty in the GTFS feed. A vehicle can therefore only be
  identified once it is actually running the trip.

## Which connections are shown

**Terms.**
- A **trip** is one concrete run of a vehicle (a GTFS `trip_id`), e.g. the
  N92 leaving Haškova at 00:10. The line number alone is not a trip: the N92 at
  00:10 and the N92 at 00:40 are different trips.
- A **connection** is a set of trips plus the walks between them.

**Rules.**
1. **Earliest arrival first.** The goal is to reach the destination as early
   as possible, starting now. Arrival time is always the main criterion.
2. **Same trips → one connection.** If several connections ride exactly the
   same set of trips, only the best one is kept:
   1. earlier arrival;
   2. then less walking;
   3. then later departure.

   This drops pointless walks, such as getting off to walk to a stop that
   the same tram passes anyway (Slavíčkova → Čertova rokle instead of
   changing at Halasovo náměstí).

   Rule 2 applies per start station. When starting from your location, the
   same trips boarded at different stations are different connections (see
   rule 7).
3. **Different trips → show each.** Every distinct set of trips gets its own
   best connection, and all of them are shown, even with the same arrival
   time. For example, 57 → tram 9 at 11:09 and 46 → tram 9 at 11:13, which
   uses the same tram trip but a different bus, are both listed (arriving at
   11:36). The exception is rule 8: the same first vehicle arriving within a
   minute.

   With Alternatives on this also holds when one of them arrives later: bus
   46 at 11:13 → tram 9 (arrives 11:26) and the same bus 46 at 11:13 → tram 5
   (arrives 11:29) are both shown.
4. **Line numbers do not matter** for grouping; only the trips do. They are
   only used to look for alternatives: an alternative changes to a different
   line, not to a later vehicle of the same line. Waiting at the transfer for
   the next tram 9 is not offered, because a later first bus does the same.
5. **Sorting.** The final list is sorted by arrival at the destination; on
   equal arrival, the earlier departure comes first.
6. **No walk at the start from a station.** When you start from a station,
   every connection boards right there, on any of its platforms. Walking to
   another station first (Jugoslávská → Trávníčkova, Haškova → Loosova) is not
   offered. Walks after a ride (changing platforms, walking to a transfer stop
   or to the destination) are unaffected.
7. **From your location, every nearby station is a start.** Each station
   with a platform within 400 m is searched as its own start, and the results
   are merged. A connection from one station is dropped when another one:
   - rides the same set of trips, leaves later, walks no more and arrives no
     later. Example: the same bus 57 can be caught at Haškova (2 min walk) or
     at Loosova (6 min walk, so you leave earlier); only Haškova is shown. The
     same goes for walking 10 min to Šilingrovo náměstí for a tram 5 that
     then passes Česká, 4 min away;
   - or rides a strict subset of its trips, arrives no later and leaves no
     earlier. Example: walk to Loosova, ride 57 one stop to Haškova and change
     to 46 is dropped, because you can walk to Haškova and take the same 46.

   If leaving later means walking more (or the other way round), both are
   shown. With Alternatives on, the first check is off and the same trips
   are shown from every station.
8. **Same first vehicle, within a minute → the calmer one.** Connections
   that start with the same trip and arrive within 1 minute of the earliest
   of them count as equally fast; only one is shown, chosen by: fewer rides,
   then less walking, then less waiting at transfers (then earlier arrival,
   later departure). Example: bus 46 at 20:01 → tram 5 (20:22, waits 10 min
   at Štefánikova čtvrť) and the same bus → tram 9 (20:23, waits 8 min at
   Zemědělská): tram 9 is shown. Equal arrival counts too: 57 at 11:09 →
   tram 9 beats 57 at 11:09 → S3 with a 397 m walk. With Alternatives on this
   rule is off and both are shown.

   The candidates come from the alternatives search (see Planner below),
   which always runs; only groups that contain a main connection are kept,
   and N is counted after the merge.
9. **No transfer waits longer than 30 minutes.** A connection that waits
   more than 30 minutes between two legs is never shown, in any mode. The
   wait before the first ride does not count (you are still at home or at
   your stop). Example: at 00:27, the night bus N92 at 00:40 reaches
   Rosického náměstí at 01:11, but the first bus 67 leaves at 05:23. That is
   dropped; N92 at 04:40 (12 min wait) to the same 67 is shown instead.
10. **Long walk to a point destination, when it pays off.** When the
    destination is a point on the map, the last walk may start at any stop
    within 2.5 km (estimated: 1.3 m/s, detour factor 1.25; not routed via
    Mapy). Such a connection is shown only if it arrives at least 15 minutes
    earlier than the best usual connection (last walk up to 400 m) you can
    catch leaving no earlier. Example: at 00:27 the usual way arrives at
    05:31 (rule 9), while N92 → N98 to Jundrovský most and a 579 m walk
    arrives at 01:20. In the daytime the next tram is minutes away, so long
    walks practically never show up. They count towards N. If no stop is
    within 400 m of the destination, the 2.5 km radius is used for all
    connections.

    These come from a separate search pass (otherwise RAPTOR would prune
    "tram to the door" in favour of a walk one minute faster), over
    departures up to the last one among the usual connections.

**Limits.** The list covers connections arriving no later than the last of
the ~N main ones (N = `n`, default 6, max 30; see Planner below), departing
within 3 hours of the first connection shown, with at most 6 rides each.
Until a first connection is found, departures up to 12 hours ahead are
searched (at night the first usable one may be hours away). With the default N = 6
that is up to 11 main connections, plus alternatives when they are on. From your location these limits apply per start station, and
the merged list is cut at the N-th earliest arrival (see
[Starting from your location](#starting-from-your-location)).

### Shortest trip

The rules above are for **Fastest arrival** (the default): you are already
on your way and want to arrive as early as possible. **Shortest trip**
(`by=shortest`) is for when you can choose when to leave and want to spend as
little time travelling as possible.

- A connection is dropped if another one leaves no earlier, arrives no later
  and has no more rides, and is strictly better in at least one of them. So
  bus 57 at 09:00 → trolleybus 25 via Tomkovo náměstí (arrives 09:27) is
  dropped, because bus 46 at 09:08 catches the same 25 at Provazníkova.
  Connections leaving and arriving at the same time with the same number of
  rides are all kept (46 → S3 and 46 → tram 9, both 11:13 → 11:36).
- This applies to the main connections from every start, and across start
  stations from your location. N counts only the remaining connections, so
  the list reaches further into the future than with Fastest arrival.
- On the same trips, the shorter one wins; then the rule 2 order.
- With Alternatives on, alternatives are not filtered this way (only
  detours are dropped, as in rule 7).
- Sorting is the same as for Fastest arrival.

## How routing works

Routing uses **RAPTOR** (Round-bAsed Public Transit Optimized Router).

- **Feed loading** (`internal/gtfs`)
  - The cached zip is reused while it is younger than the TTL.
  - A new download is parsed first and only then replaces the old file.
  - If a download fails, the stale cache is used.
  - A background loop checks the TTL every 10 minutes and hot-swaps the
    dataset.
- **Network** (`internal/raptor/network.go`)
  - Trips are grouped into *patterns*: same route, same stop sequence, same
    pickup/drop-off flags.
  - Footpaths come from `transfers.txt` (stop-to-stop rows only), plus
    generated walks between any stops within 400 m. Walking speed is 1.3 m/s
    with a 1.25 detour factor, minimum 60 s.
- **Daily timetable** (`timetable.go`) is built per service date and cached.
  - It includes the previous day's trips that run past midnight (times ≥ 24:00)
    and next-day trips departing before 08:00.
  - Patterns are split into FIFO routes, so that trips never overtake each
    other.
- **Search** (`search.go`) runs standard RAPTOR rounds with target pruning. It
  returns a Pareto set of (arrival time, number of rides) for one departure
  time.
  - Up to 6 rides per journey.
  - The sources are all platforms of the start station, at the departure
    time. No footpaths are relaxed from them in round 0, so a journey never
    starts by walking to another station (rule 6).
  - **Origin overlay.** `Options.Origin` adds a virtual stop (index = number
    of GTFS stops) whose only edges are the given footpaths. It becomes the
    single source; round 0 relaxes its footpaths, and `reconstruct` turns
    that into the first walk leg. The shared per-day network is not modified,
    so concurrent searches are safe.
  - Connections reaching different stops of the destination at the same time
    are all returned (e.g. a train at platform 98 and a tram at platform 2).
  - When the same trip can be boarded in two ways in one round:
    - if both come from the same previous trip (or both from the origin), the
      one with less walking wins (same trips, rule 2);
    - otherwise the one leaving the origin earlier wins. The other one is a
      different set of trips and is found by a later planner iteration
      (rule 3).
  - A **transfer slack of 1 minute** is required on top of walking time. It
    applies only after a ride; the first boarding has no slack.
  - **Guaranteed connections.** `transfers.txt` also has ~100k trip-to-trip
    rows (`from_trip_id` → `to_trip_id`, with `min_transfer_time` and
    `max_waiting_time`, i.e. how long the next vehicle waits for a late one).
    When the trip you ride has such a row, the connecting trip can be boarded
    if it departs at least `min_transfer_time` after you arrive, with no slack
    and no walking minimum. Results show these as "Guaranteed connection ·
    waits up to N min" (or "Timed connection" when the wait is 0).
- **Planner** (`internal/planner/generate.go`, `gtfs.go`). Pipeline:
  **generate everything → filter by criterion and the Alternatives toggle →
  cut at N → sort.** The toggle never changes what is searched, only what is
  shown.
  1. **Main connections.** Repeats the search, each time departing one
     minute after the earliest departure found in the previous search.
     Search time is truncated to the current minute, so a vehicle departing
     this minute is still offered.
  2. **Alternatives, first level, for every new main connection** (no
     budget). Each ride except the first is replaced in turn: the search is
     repeated from the same departure with that ride's line excluded, at
     most the same number of rides, arriving at most 5 minutes later.
     Example: from 46 → tram 9 this finds 46 → tram 5.
  3. Everything goes into one pool, grouped by set of trips (rule 2) and
     marked *main* or *alternative* (a set found as both is main).
     Connections waiting more than 30 minutes at a transfer (rule 9) never
     enter the pool.
  4. **Counting N** uses what would be shown with Alternatives off (step 6).
     Once N are there, it keeps searching while new connections arrive no
     later than the latest one already shown, so the tail is cut by arrival,
     not by departure. Example: bus 57 at 11:39 and bus 46 at 11:43 both
     arrive at 11:56, and both are shown. Guardrails: N + 5 connections,
     14 + N searches, departures within 3 hours of the first connection
     shown. While nothing usable is found yet, the search goes up to 12 hours
     ahead with up to 3·(14 + N) searches.
  5. **Deeper alternatives.** The alternatives found are explored the same
     way, with their exclusions accumulated, until the budget runs out
     (5·N/3 new connections, 5·N searches). These arrive no later than the
     last connection shown.
  6. **What is shown** (`pool.shown`):
     - Alternatives off, `Fastest`: groups by rule 8 (same first trip,
       within 1 minute) over main connections and alternatives; a group is
       kept only if it contains a main connection, and shows its calmer
       member. Alternatives that are not in such a group are hidden.
     - Alternatives off, `Shortest`: the Pareto front of main connections.
     - Alternatives on: main connections (`Shortest`: their Pareto front)
       plus every alternative arriving no later than the last of them.
- **Criteria** (`internal/planner/criteria.go`). Generating candidates
  (RAPTOR, planner iterations, alternatives) is separate from choosing and
  ordering them. `planner.Criterion` selects how connections are compared;
  `Fastest` (rules 1–7) and `Shortest` (see [Shortest trip](#shortest-trip)).
  For each criterion it defines:
  - which connection wins on the same trips (rule 2);
  - an optional dominance relation; main search counts N and cuts the tail
    on the connections no other one dominates (`Shortest` only);
  - what is pruned after merging several start stations (rule 7);
  - the final order (rule 5), applied by `planner.Sort` at the end of `Plan`.

A typical query takes 10–40 ms (alternatives are always searched).

### Starting from your location

`/search?…&here=LAT,LON` passes the position as `planner.Options.Origin`
(the `from` name is then ignored and shown as "My location").

1. `Network.FootpathsFrom` lists every platform within 400 m, with the same
   walking speed, detour factor and 60 s minimum as other footpaths. No stop
   in range means no connections.
2. The platforms are grouped by station. Each station is planned as a
   separate start: the full generation from above (with alternatives), with
   `Origin` holding only the footpaths to that station's platforms.
3. What each station would show with Alternatives off is merged, pruned
   (step 5, as with Alternatives off) and cut at the N-th earliest arrival
   of what remains, so copies of the same trips from other stations do not
   take places in the N.
4. Each station's shown list (according to the toggle) is cut at that
   arrival and merged.
5. The merged list is pruned (rule 7, `pruneMerged` of the criterion): first
   the same trips boarded at a station you leave for earlier with no less
   walking, then detours (a strict subset of the trips that arrives no later
   and leaves no earlier).

The cost grows with the number of nearby stations, typically 2–5.

## Tests

`tests/routing` runs the planner on a pinned GTFS snapshot
(`tests/routing/testdata/gtfs-2026-11-20.zip`, valid 2026-11-20 … 2026-12-11)
and checks real-world scenarios. Every scenario also checks general invariants
(legs connect, no time travel, transfer slack, no duplicate trip sets from the
same boarding station, no initial walk when starting from a station).
`origin_test.go` covers starting from coordinates (`planFrom`).

```sh
go test ./tests/routing -v
```

Set `BRNO_GTFS` to run against a different feed.

## Live vehicles

`internal/live.Tracker` keeps one WebSocket connection to the KORDIS stream.
It reconnects with exponential backoff and holds the latest state of every
vehicle in memory. Vehicles silent for 5 minutes are hidden, and forgotten
after 15 minutes. Subscribers receive updates for their lines via pub/sub.

**Matching a vehicle to a trip.** Every ride leg in a map link carries its GTFS
`trip_id`, boarding stop and departure time. From these the server rebuilds
the trip's full schedule with absolute times (`planner.TripSchedule`). A
vehicle matches the trip when all of these hold:

- same line;
- its `LastStopID` is a station of the trip;
- the vehicle's timestamp minus (scheduled departure from that station + the
  vehicle's reported delay) falls within the window below.

| Where the vehicle is              | Accepted window                                    |
|-----------------------------------|----------------------------------------------------|
| Intermediate station              | −2 min … segment time to the next stop + 3 min     |
| Trip's first station              | up to 15 min early (layover at the terminus)       |

Vehicles of the same line running earlier or later trips are a headway away
in time, so they fall outside the window. Opposite-direction vehicles do not
pass the trip's stations at those times either. When several vehicles match,
the closest one in time wins.

Statuses per leg:

| Status        | Meaning                                                                 |
|---------------|-------------------------------------------------------------------------|
| `live`        | A matching vehicle was found; its position and delay are shown          |
| `not_started` | The trip has not started yet; reports its first stop and departure time |
| `waiting`     | The trip should be running, but no vehicle matched yet                  |
| `unknown`     | The trip could not be resolved (e.g. the GTFS feed was refreshed)       |

**Approach path.** For a `live` leg, the matched station index tells where the
vehicle is on its trip. If it has not reached the boarding stop yet, the
server adds `approach`: the trip's stops from the vehicle's last stop to the
boarding stop, snapped to route geometry. The client draws it at 40 % opacity
beneath the route. It is cached per (leg, last stop) for the lifetime of the
connection.

The SSE endpoint recomputes the state at most every 300 ms when updates
arrive, and at least every 20 s (together with a keep-alive ping). It sends
an event only when the state changes.

## Route shapes

`internal/shapes.Store` loads the city's `transit_routes` GeoJSON: about 511
polylines, several variants per line. It caches the file for 7 days, using the
same download-validate-rename scheme as the GTFS feed (`internal/filecache`).

**Line names.** GTFS lines are mapped to layer names as follows:

| GTFS line                  | Layer name |
|----------------------------|------------|
| tram `9`                   | `T09`      |
| trolleybus `25`            | `TB25`     |
| bus `46`                   | `B46`      |
| night bus `N92`            | `B92`      |
| train `S3`                 | `V_S3`     |
| express bus `E56` and others | name as-is |

**Snapping.** A ride is snapped one stop pair at a time. A variant is used
for a pair when all of these hold:

- both stops lie within 80 m of the variant;
- the slice between them is no longer than 2.5 × the straight distance +
  300 m;
- the slice is taken in either direction: some variants are digitised
  backwards, so reversed slices are flipped.

The best-scoring slice wins. Pairs without a match stay straight. This
happens for diversions, where the layer shows the regular route, and for
lines missing from the layer.

Shapes are added server-side when `/map` is rendered (`Shape` in `mapLeg`),
so map links stay small.

## Project layout

```
cmd/server/            entry point, flags, wiring
internal/filecache/    download → validate → atomic replace, TTL checks
internal/gtfs/         GTFS zip parser and feed cache
internal/shapes/       route geometry store and stop-to-stop snapping
internal/raptor/       network, per-day timetable, RAPTOR search
internal/planner/      Planner/StopDirectory interfaces, GTFS planner, mock planner
internal/live/         WebSocket client for the real-time stream, in-memory state, pub/sub
internal/model/        Stop, Line, Leg, Journey
internal/web/          HTTP handlers, view models, map link encoding, SSE, PWA
  templates/           html/template pages (layout, index, results, map, offline)
  static/              style.css, app.js, manifest, icons (embedded)
  pwa/sw.js            service worker template (versioned per build)
```

All templates and static files are embedded in the binary.

### HTTP endpoints

| Route                         | Purpose                                                    |
|-------------------------------|------------------------------------------------------------|
| `GET /[?by=shortest]`         | Search screen; `by` preselects the search mode             |
| `GET /search?from=&to=[&here=LAT,LON][&alt=1][&n=N][&by=shortest]` | Results; `here` starts from coordinates, `alt=1` adds alternatives, `n` = number of connections (default 6, max 30), `by=shortest` picks the Shortest trip criterion (default: fastest arrival) |
| `GET /map?j=`                 | Map of one journey (`j` = base64url JSON of the legs)      |
| `GET /api/vehicles?lines=`    | Snapshot of all live vehicles of the given lines (JSON, for debugging) |
| `GET /api/vehicles/stream?leg=TRIP~STOP~UNIX&leg=…` | SSE: `state` events with the matched vehicle and status per leg |
| `GET /sw.js`, `/manifest.webmanifest`, `/offline` | PWA plumbing                          |

## Known limitations / ideas

- No real-time data in routing yet. Cards show "Scheduled". The stream's
  `Delay` could feed into arrival times and transfer feasibility.
- Route geometry is missing for some lines and does not follow temporary
  diversions:
  - tram 7 is absent from the layer;
  - regional buses are named by licence number (`x_720260`) and cannot be
    mapped to IDS line numbers.

  Affected stop pairs fall back to straight lines.
- The approach path starts at the vehicle's last passed stop, not its exact
  position.
- Live markers jump every ~10 s. Smooth interpolation or dead-reckoning along
  the route is a planned next step.
- The vehicle for a trip that has not started yet cannot be predicted (no
  `block_id` in GTFS). It only shows up once it reaches the trip's first stop
  (up to 15 min before departure) or is running the trip.
- Optional filter not implemented: hide journeys with the same arrival but an
  earlier departure.
- "My location" has no stop-free fallback: with no platform within 400 m the
  result is simply "No connections found". Searching *to* your location is
  not supported.
- A saved results link keeps the position it was made with; it is not
  refreshed.
- The PWA splash background is dark in both themes (the manifest cannot
  follow the system theme).
