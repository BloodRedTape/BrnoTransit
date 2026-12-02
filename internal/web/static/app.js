const MAX_SUGGESTIONS = 8;

const fold = (s) =>
  s.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase().replace(/\s+/g, " ").trim();

function loadStops() {
  const el = document.getElementById("stops-data");
  if (!el) return [];
  return JSON.parse(el.textContent).map((name) => {
    const f = fold(name);
    return { name, folded: f, words: f.split(/[\s,.\-()]+/).filter(Boolean) };
  });
}

function rank(stop, q, qWords) {
  if (stop.folded === q) return 0;
  if (stop.folded.startsWith(q)) return 1;
  if (qWords.every((w) => stop.words.some((sw) => sw.startsWith(w)))) return 2;
  if (stop.folded.includes(q)) return 3;
  return -1;
}

function search(stops, query) {
  const q = fold(query);
  if (!q) return [];
  const qWords = q.split(/[\s,.\-()]+/).filter(Boolean);
  const hits = [];
  for (const s of stops) {
    const r = rank(s, q, qWords);
    if (r >= 0) hits.push([r, s]);
  }
  hits.sort((a, b) => a[0] - b[0] || a[1].name.length - b[1].name.length || a[1].name.localeCompare(b[1].name, "cs"));
  return hits.slice(0, MAX_SUGGESTIONS).map((h) => h[1].name);
}

const MAP_OFFER_MAX_STOPS = 3;

const HEART_SVG = '<svg class="icon icon-heart" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 20.5s-7.5-4.6-7.5-10.2A4.3 4.3 0 0 1 12 7.6a4.3 4.3 0 0 1 7.5 2.7c0 5.6-7.5 10.2-7.5 10.2z" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"/></svg>';
const MORE_SVG = '<svg class="icon" viewBox="0 0 24 24" aria-hidden="true"><circle cx="5" cy="12" r="1.8" fill="currentColor"/><circle cx="12" cy="12" r="1.8" fill="currentColor"/><circle cx="19" cy="12" r="1.8" fill="currentColor"/></svg>';

const LOCATE_SVG = '<svg class="icon" viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="4" fill="none" stroke="currentColor" stroke-width="1.8"/><path d="M12 2v4M12 18v4M2 12h4M18 12h4" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/></svg>';
const PIN_SVG = '<svg class="icon" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 21s-7-6.2-7-11.5a7 7 0 0 1 14 0C19 14.8 12 21 12 21z" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"/><circle cx="12" cy="9.5" r="2.5" fill="none" stroke="currentColor" stroke-width="1.8"/></svg>';
const STOP_SVG = '<svg class="icon" viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="4.5" fill="none" stroke="currentColor" stroke-width="2"/></svg>';

function favDetail(f) {
  const mapPoint = document.querySelector("[data-map-point]")?.dataset.mapPoint;
  return [f.stop, f.label].find((d) => d && d !== f.name && d !== mapPoint) || "";
}

function svgIcon(markup) {
  const t = document.createElement("template");
  t.innerHTML = markup;
  return t.content.firstChild;
}

const favorites = {
  KEY: "favorites",
  normPoint(s) {
    const [lat, lon] = String(s || "").split(",").map(Number);
    return Number.isFinite(lat) && Number.isFinite(lon) ? `${lat.toFixed(5)},${lon.toFixed(5)}` : "";
  },
  key(f) {
    return f.point ? `p:${favorites.normPoint(f.point)}` : `s:${fold(f.stop || "")}`;
  },
  list() {
    try {
      const l = JSON.parse(localStorage.getItem(favorites.KEY));
      return Array.isArray(l) ? l.filter((f) => f && f.name && (f.point || f.stop)) : [];
    } catch {
      return [];
    }
  },
  store(l) {
    try {
      localStorage.setItem(favorites.KEY, JSON.stringify(l));
    } catch {}
    window.dispatchEvent(new Event("favorites"));
  },
  find(f) {
    const k = favorites.key(f);
    return favorites.list().find((x) => favorites.key(x) === k) || null;
  },
  add(f) {
    const k = favorites.key(f);
    favorites.store([...favorites.list().filter((x) => favorites.key(x) !== k), f]);
  },
  remove(f) {
    const k = favorites.key(f);
    favorites.store(favorites.list().filter((x) => favorites.key(x) !== k));
  },
  rename(f, name) {
    const k = favorites.key(f);
    favorites.store(favorites.list().map((x) => (favorites.key(x) === k ? { ...x, name } : x)));
  },
  matching(q) {
    const all = favorites.list();
    if (!q) return all;
    const fq = fold(q);
    const words = fq.split(/[\s,.\-()]+/).filter(Boolean);
    return all.filter((f) => {
      const name = fold(f.name);
      const nameWords = name.split(/[\s,.\-()]+/).filter(Boolean);
      return name.startsWith(fq) || words.every((w) => nameWords.some((nw) => nw.startsWith(w)));
    });
  },
};

function attachAutocomplete(input, stops, extras) {
  const list = document.getElementById(input.getAttribute("aria-controls"));
  let options = [];
  let active = -1;

  const close = () => {
    list.hidden = true;
    input.setAttribute("aria-expanded", "false");
    active = -1;
  };

  const highlight = (i) => {
    active = i;
    [...list.children].forEach((li, k) => li.setAttribute("aria-selected", String(k === i)));
    if (i >= 0) list.children[i].scrollIntoView({ block: "nearest" });
  };

  const choose = (name) => {
    input.value = name;
    close();
    input.dispatchEvent(new Event("change"));
  };

  const fallbackOption = () => {
    if (!input.value.trim()) return null;
    return options.find((o) => o.stop || o.fav) || options.find((o) => !o.locate);
  };

  const render = () => {
    const q = input.value.trim();
    const favs = extras.favorite ? favorites.matching(q) : [];
    const favStops = new Set(favs.filter((f) => f.stop).map((f) => fold(f.stop)));
    const names = search(stops, input.value);
    options = [];
    if (extras.locate && !q) {
      options.push({
        text: extras.locate.text,
        className: "suggest-locate",
        icon: LOCATE_SVG,
        locate: true,
        run: () => {
          close();
          extras.locate.run();
        },
      });
    }
    if (extras.pick && !q) {
      options.push({
        text: "Choose on map",
        className: "suggest-map",
        icon: PIN_SVG,
        locate: true,
        run: () => {
          close();
          extras.pick();
        },
      });
    }
    const lead = options.length;
    options.push(...favs.map((f, i) => ({
      text: f.name,
      detail: favDetail(f),
      className: `suggest-fav${i === 0 && lead ? " group-start" : ""}`,
      icon: HEART_SVG,
      fav: f,
      run: () => {
        close();
        extras.favorite(f);
      },
    })));
    const stopOptions = names.filter((name) => !favStops.has(fold(name))).map((name) => ({
      text: name,
      stop: name,
      className: "suggest-stop",
      icon: STOP_SVG,
      run: () => choose(name),
    }));
    if (options.length && stopOptions.length) stopOptions[0].className += " group-start";
    options.push(...stopOptions);
    const offerMap = extras.map && q.length >= 2 && names.length <= MAP_OFFER_MAX_STOPS;
    if (offerMap) {
      options.push({
        text: names.length ? `Search “${q}” on the map` : `No such stop. Search “${q}” on the map`,
        className: `suggest-map${options.length ? " group-start" : ""}`,
        icon: PIN_SVG,
        run: () => extras.map(q),
      });
    }
    const exact = names.length === 1 && !offerMap && !favs.length && fold(names[0]) === fold(input.value);
    if (!options.length || exact) {
      list.replaceChildren();
      return close();
    }
    list.replaceChildren(
      ...options.map((o, i) => {
        const li = document.createElement("li");
        li.role = "option";
        li.id = `${list.id}-${i}`;
        if (o.className) li.className = o.className;
        const icon = Object.assign(document.createElement("span"), { className: "suggest-icon" });
        if (o.icon) icon.append(svgIcon(o.icon));
        const text = Object.assign(document.createElement("span"), { className: "suggest-text" });
        text.append(Object.assign(document.createElement("span"), { className: "suggest-name", textContent: o.text }));
        if (o.detail) text.append(Object.assign(document.createElement("span"), { className: "suggest-detail", textContent: o.detail }));
        li.append(icon, text);
        li.addEventListener("mousedown", (e) => {
          e.preventDefault();
          o.run();
        });
        return li;
      }),
    );
    list.hidden = false;
    input.setAttribute("aria-expanded", "true");
    highlight(-1);
  };

  input.addEventListener("input", render);
  input.addEventListener("focus", () => (input.value || extras.locate || extras.pick || (extras.favorite && favorites.list().length)) && render());
  input.addEventListener("blur", close);
  input.addEventListener("keydown", (e) => {
    if (list.hidden || !options.length) return;
    if (e.key === "ArrowDown") {
      e.preventDefault();
      highlight((active + 1) % options.length);
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      highlight(active <= 0 ? options.length - 1 : active - 1);
    } else if (e.key === "Enter") {
      e.preventDefault();
      const o = active >= 0 ? options[active] : fallbackOption();
      if (o) o.run();
      else close();
    } else if (e.key === "Tab") {
      const o = active >= 0 ? options[active] : fallbackOption();
      if (o?.stop && fold(o.stop) !== fold(input.value)) choose(o.stop);
    } else if (e.key === "Escape") {
      close();
    }
  });
}

const MAP_STYLES = {
  dark: "https://tiles.versatiles.org/assets/styles/colorful-dark/style.json",
  light: "https://tiles.versatiles.org/assets/styles/colorful/style.json",
};
const MAP_THEME = {
  dark: { walk: "#d6d6d6", casing: "#0b0b0b", casingOpacity: 0.75, stopFill: "#1e1e1e" },
  light: { walk: "#5f5f66", casing: "#ffffff", casingOpacity: 0.95, stopFill: "#ffffff" },
};
const lightQuery = window.matchMedia("(prefers-color-scheme: light)");
const currentScheme = () => (lightQuery.matches ? "light" : "dark");

function luminance(hex) {
  const m = /^#?([0-9a-f]{6})$/i.exec(hex || "");
  if (!m) return 1;
  const n = parseInt(m[1], 16);
  return (0.299 * (n >> 16) + 0.587 * ((n >> 8) & 255) + 0.114 * (n & 255)) / 255;
}

function legColor(leg, scheme) {
  if (leg.w) return MAP_THEME[scheme].walk;
  const lum = luminance(leg.c);
  const unreadable = scheme === "dark" ? lum < 0.2 : lum > 0.85;
  return unreadable && leg.tc ? leg.tc : leg.c || "#4a8fdb";
}

const lonLat = ([lat, lon]) => [lon, lat];

function endpointMarker(kind, name) {
  const el = document.createElement("div");
  el.className = `mk mk-${kind}`;
  const pin = document.createElement("span");
  pin.className = "mk-pin";
  const label = document.createElement("span");
  label.className = "mk-label";
  label.textContent = name;
  el.append(pin, label);
  return el;
}

function routeGeoJSON(legs, scheme) {
  const lines = [];
  const stops = [];
  legs.forEach((leg, i) => {
    const color = legColor(leg, scheme);
    const coords = leg.p.map(lonLat);
    const drawn = (leg.sh && leg.sh.length > 1 ? leg.sh : leg.p).map(lonLat);
    lines.push({ type: "Feature", properties: { color, walk: !!leg.w }, geometry: { type: "LineString", coordinates: drawn } });
    if (leg.w) return;
    coords.forEach((c, k) => {
      const edge = k === 0 || k === coords.length - 1;
      const terminal = (i === 0 && k === 0) || (i === legs.length - 1 && k === coords.length - 1);
      if (terminal) return;
      const name = k === 0 ? leg.f : k === coords.length - 1 ? leg.t : "";
      stops.push({ type: "Feature", properties: { color, kind: edge ? "transfer" : "stop", name }, geometry: { type: "Point", coordinates: c } });
    });
  });
  return { lines: { type: "FeatureCollection", features: lines }, stops: { type: "FeatureCollection", features: stops } };
}

function addRouteLayers(map, legs, scheme) {
  const theme = MAP_THEME[scheme];
  const { lines, stops } = routeGeoJSON(legs, scheme);
  map.addSource("route", { type: "geojson", data: lines });
  map.addSource("route-stops", { type: "geojson", data: stops });
  map.addLayer({
    id: "route-casing", type: "line", source: "route", filter: ["!", ["get", "walk"]],
    layout: { "line-join": "round", "line-cap": "round" },
    paint: { "line-color": theme.casing, "line-width": 10, "line-opacity": theme.casingOpacity },
  });
  map.addLayer({
    id: "route-ride", type: "line", source: "route", filter: ["!", ["get", "walk"]],
    layout: { "line-join": "round", "line-cap": "round" },
    paint: { "line-color": ["get", "color"], "line-width": 6 },
  });
  map.addLayer({
    id: "route-walk", type: "line", source: "route", filter: ["get", "walk"],
    layout: { "line-join": "round", "line-cap": "round" },
    paint: { "line-color": ["get", "color"], "line-width": 4, "line-dasharray": [0, 2] },
  });
  map.addLayer({
    id: "route-stops", type: "circle", source: "route-stops", filter: ["==", ["get", "kind"], "stop"],
    paint: { "circle-radius": 3, "circle-color": theme.stopFill, "circle-stroke-color": ["get", "color"], "circle-stroke-width": 2 },
  });
  map.addLayer({
    id: "route-transfers", type: "circle", source: "route-stops", filter: ["==", ["get", "kind"], "transfer"],
    paint: { "circle-radius": 6, "circle-color": "#ffffff", "circle-stroke-color": ["get", "color"], "circle-stroke-width": 3 },
  });
}

const LIVE_PREF_KEY = "liveVehicles";

function vehicleElement() {
  const el = document.createElement("div");
  el.className = "veh";
  el.innerHTML = '<span class="veh-arrow"></span><span class="veh-num"></span><span class="veh-delay"></span>';
  return el;
}

function updateVehicleElement(el, v, leg) {
  el.style.setProperty("--line", leg.c);
  el.style.setProperty("--line-text", leg.tc || "#fff");
  el.querySelector(".veh-num").textContent = v.line;
  const arrow = el.querySelector(".veh-arrow");
  arrow.hidden = !(v.bearing >= 0);
  arrow.style.transform = `rotate(${v.bearing}deg)`;
  const delay = el.querySelector(".veh-delay");
  delay.hidden = !(v.delay > 0);
  delay.textContent = `+${v.delay}`;
  const dest = v.final ? ` → ${v.final}` : "";
  el.title = `${v.line}${dest} · ${v.delay > 0 ? `delay ${v.delay} min` : "on time"}`;
}

function liveLegText(leg, state) {
  const head = `${state.line || leg.l} · ${state.dep || leg.d}`;
  if (state.status === "live") {
    const d = state.vehicle.delay || 0;
    return `${head} — ${d > 0 ? `+${d} min late` : d < 0 ? `${-d} min early` : "on time"}`;
  }
  if (state.status === "not_started") {
    const fromHere = !state.startStop || state.startStop === leg.f;
    return fromHere
      ? `${head} — trip hasn't started yet, departs at ${state.startTime}`
      : `${head} — trip hasn't started yet, leaves ${state.startStop} at ${state.startTime}`;
  }
  if (state.status === "waiting") return `${head} — no live position yet`;
  return `${head} — no live data`;
}

function initLiveVehicles(map, legs) {
  const toggle = document.getElementById("live-toggle");
  const status = document.getElementById("live-status");
  if (!toggle) return;
  const rides = legs.filter((l) => !l.w && l.ti && l.bs && l.bt);
  if (!rides.length) {
    toggle.closest(".switch").hidden = true;
    return;
  }
  const query = rides.map((l) => `leg=${encodeURIComponent(`${l.ti}~${l.bs}~${l.bt}`)}`).join("&");
  const markers = new Map();
  let source = null;
  let reopenTimer = null;
  let approach = { type: "FeatureCollection", features: [] };

  const syncApproach = () => {
    try {
      const src = map.getSource("live-approach");
      if (src) {
        src.setData(approach);
        return;
      }
      if (!map.getLayer("route-casing")) return;
      map.addSource("live-approach", { type: "geojson", data: approach });
      map.addLayer({
        id: "live-approach", type: "line", source: "live-approach",
        layout: { "line-join": "round", "line-cap": "round" },
        paint: { "line-color": ["get", "color"], "line-width": 6, "line-opacity": 0.4 },
      }, "route-casing");
    } catch {}
  };
  map.on("style.load", syncApproach);
  const setApproach = (features) => {
    approach = { type: "FeatureCollection", features };
    syncApproach();
  };

  const setStatus = (lines) => {
    status.replaceChildren(...lines.map((t) => Object.assign(document.createElement("div"), { textContent: t })));
    status.hidden = !lines.length;
  };
  const clearMarkers = () => {
    markers.forEach((m) => m.remove());
    markers.clear();
  };

  function render(state) {
    const seen = new Set();
    state.legs.forEach((ls, i) => {
      const leg = rides[i];
      if (!leg || ls.status !== "live" || !ls.vehicle) return;
      const v = ls.vehicle;
      seen.add(i);
      let m = markers.get(i);
      if (!m) {
        m = new maplibregl.Marker({ element: vehicleElement(), anchor: "center" }).setLngLat([v.lon, v.lat]).addTo(map);
        markers.set(i, m);
      }
      m.setLngLat([v.lon, v.lat]);
      updateVehicleElement(m.getElement(), v, leg);
    });
    for (const [i, m] of markers) {
      if (!seen.has(i)) {
        m.remove();
        markers.delete(i);
      }
    }
    setApproach(state.legs.flatMap((ls, i) => (ls.status === "live" && ls.approach && ls.approach.length > 1 && rides[i]
      ? [{ type: "Feature", properties: { color: legColor(rides[i], currentScheme()) }, geometry: { type: "LineString", coordinates: ls.approach.map(lonLat) } }]
      : [])));
    const lines = state.legs.map((ls, i) => liveLegText(rides[i] || {}, ls));
    if (!state.connected && !seen.size) lines.unshift("Live positions are unavailable right now");
    setStatus(lines);
  }

  function open() {
    if (source || document.hidden) return;
    clearTimeout(reopenTimer);
    source = new EventSource(`/api/vehicles/stream?${query}`);
    source.addEventListener("state", (e) => render(JSON.parse(e.data)));
    source.addEventListener("error", () => {
      if (source.readyState === EventSource.CLOSED) {
        close();
        setStatus(["Live positions are unavailable right now"]);
        reopenTimer = setTimeout(open, 15000);
      } else {
        setStatus(["Reconnecting to live positions…"]);
      }
    });
  }

  function close() {
    source?.close();
    source = null;
    clearTimeout(reopenTimer);
  }

  toggle.addEventListener("change", () => {
    localStorage.setItem(LIVE_PREF_KEY, toggle.checked ? "1" : "0");
    if (toggle.checked) open();
    else {
      close();
      clearMarkers();
      setApproach([]);
      setStatus([]);
    }
  });
  document.addEventListener("visibilitychange", () => {
    if (!toggle.checked) return;
    if (document.hidden) close();
    else open();
  });
  toggle.checked = localStorage.getItem(LIVE_PREF_KEY) === "1";
  if (toggle.checked) open();
}

function initRouteMap() {
  const el = document.getElementById("route-map");
  if (!el) return;
  if (!window.maplibregl) {
    el.textContent = "Map could not be loaded.";
    el.classList.add("map-error");
    return;
  }
  const legs = JSON.parse(el.dataset.map);
  const bounds = new maplibregl.LngLatBounds();
  legs.forEach((l) => (l.sh || l.p).forEach((p) => bounds.extend(lonLat(p))));

  let scheme = currentScheme();
  const map = new maplibregl.Map({
    container: el,
    style: MAP_STYLES[scheme],
    bounds,
    fitBoundsOptions: { padding: { top: 60, bottom: 50, left: 50, right: 50 }, maxZoom: 16 },
    attributionControl: { compact: true },
    dragRotate: false,
    pitchWithRotate: false,
  });
  map.touchZoomRotate.disableRotation();
  map.addControl(new maplibregl.NavigationControl({ showCompass: false }), "top-right");
  map.addControl(new maplibregl.GeolocateControl({ positionOptions: { enableHighAccuracy: true }, trackUserLocation: true }), "top-right");
  map.on("error", (e) => console.warn("map:", e.error && e.error.message));

  map.on("style.load", () => addRouteLayers(map, legs, scheme));
  lightQuery.addEventListener("change", () => {
    scheme = currentScheme();
    map.setStyle(MAP_STYLES[scheme]);
  });

  const popup = new maplibregl.Popup({ closeButton: false, closeOnClick: false, offset: 10, className: "stop-popup" });
  ["route-stops", "route-transfers"].forEach((layer) => {
    map.on("mouseenter", layer, (e) => {
      const f = e.features[0];
      if (!f.properties.name) return;
      map.getCanvas().style.cursor = "pointer";
      popup.setLngLat(f.geometry.coordinates).setText(f.properties.name).addTo(map);
    });
    map.on("mouseleave", layer, () => {
      map.getCanvas().style.cursor = "";
      popup.remove();
    });
  });

  const first = legs[0];
  const last = legs[legs.length - 1];
  new maplibregl.Marker({ element: endpointMarker("start", first.f), anchor: "left", offset: [-11, 0] })
    .setLngLat(lonLat(first.p[0])).addTo(map);
  new maplibregl.Marker({ element: endpointMarker("end", last.t), anchor: "bottom-left", offset: [-14, 0] })
    .setLngLat(lonLat(last.p[last.p.length - 1])).addTo(map);

  initLiveVehicles(map, legs);
}

function initHistoryBack() {
  document.querySelectorAll("[data-history-back]").forEach((a) => {
    a.addEventListener("click", (e) => {
      let ref;
      try { ref = new URL(document.referrer); } catch { return; }
      if (ref.origin === location.origin && ref.pathname === "/search" && history.length > 1) {
        e.preventDefault();
        history.back();
      }
    });
  });
}

document.addEventListener("DOMContentLoaded", () => {
  initRouteMap();
  initPicker();
  initHistoryBack();
  document.querySelectorAll("[data-autosubmit]").forEach((el) => {
    el.addEventListener("change", () => el.form.requestSubmit());
  });
  initResults();
  initSearchSubmit();
  initSearchForm();
});

function initSearchForm() {
  const form = document.querySelector("form.search");
  if (!form) return;
  const stops = loadStops();
  const myLocation = form.dataset.myLocation;
  const placeSearch = form.hasAttribute("data-place-search");
  const fields = ["from", "to"].map((side) => endpointField(side, myLocation));
  const geo = initGeolocation(form, fields[0], myLocation);
  for (const f of fields) {
    f.edit.addEventListener("click", () => {
      if (geo && f.label() === myLocation) geo.locate(false);
      else openPicker(form, f.side);
    });
    const clearButton = document.getElementById(`${f.side}-clear`);
    clearButton.addEventListener("mousedown", (e) => e.preventDefault());
    clearButton.addEventListener("click", () => {
      if (f.isPoint()) f.clear();
      f.input.value = "";
      f.input.focus();
      f.input.dispatchEvent(new Event("input"));
    });
    attachAutocomplete(f.input, stops, {
      locate: f.side === "from" && geo ? { text: myLocation, run: () => geo.locate(false) } : null,
      map: placeSearch ? (q) => openPicker(form, f.side, q) : null,
      pick: () => openPicker(form, f.side),
      favorite: (fav) => applyFavorite(f, fav),
    });
  }
  initSavedList(form, fields, stops, placeSearch, geo);
}

function applyFavorite(field, fav) {
  if (fav.point) {
    field.setPoint(favorites.normPoint(fav.point), fav.name);
  } else {
    field.clear();
    field.input.value = fav.stop;
    field.input.dispatchEvent(new Event("change"));
  }
}

function initSavedList(form, [from, to], stops, placeSearch, geo) {
  const section = document.getElementById("saved");
  if (!section) return;
  const list = document.getElementById("saved-list");
  const empty = document.getElementById("saved-empty");
  const addButton = document.getElementById("saved-add");
  const addRow = document.getElementById("saved-add-row");
  const addInput = document.getElementById("saved-q");
  const sheet = initActionSheet();
  let adding = false;

  const flash = (field) => {
    const row = field.input.closest(".field");
    row.classList.remove("flash");
    void row.offsetWidth;
    row.classList.add("flash");
  };

  const setAdding = (on) => {
    adding = on;
    addRow.hidden = !on;
    addButton.hidden = on;
    addInput.value = "";
    render();
    if (on) addInput.focus();
  };

  const saveStop = () => {
    const q = fold(addInput.value);
    const stop = q && stops.find((s) => s.folded === q);
    if (!stop) return;
    favorites.add({ name: stop.name, stop: stop.name });
    setAdding(false);
  };

  addButton.addEventListener("click", () => setAdding(true));
  document.getElementById("saved-cancel").addEventListener("click", () => setAdding(false));
  document.getElementById("saved-pick").addEventListener("click", () => openPicker(form, "save", addInput.value.trim()));
  addInput.addEventListener("change", saveStop);
  addInput.addEventListener("keydown", (e) => {
    if (e.key === "Enter") saveStop();
    else if (e.key === "Escape" && !addInput.value) setAdding(false);
  });
  attachAutocomplete(addInput, stops, { map: placeSearch ? (q) => openPicker(form, "save", q) : null });

  const rename = (li, fav) => {
    const main = li.querySelector(".saved-main");
    const name = Object.assign(document.createElement("div"), { className: "saved-main editing" });
    const icon = Object.assign(document.createElement("span"), { className: "saved-icon" });
    icon.append(svgIcon(HEART_SVG));
    name.append(icon);
    main.replaceWith(name);
    const input = Object.assign(document.createElement("input"), { type: "text", className: "saved-input", value: fav.name, maxLength: 80 });
    input.setAttribute("aria-label", "Name");
    let done = false;
    const commit = (save) => {
      if (done) return;
      done = true;
      const value = input.value.trim();
      if (save && value && value !== fav.name) favorites.rename(fav, value);
      else render();
    };
    input.addEventListener("keydown", (e) => {
      if (e.key === "Enter") {
        e.preventDefault();
        commit(true);
      } else if (e.key === "Escape") {
        commit(false);
      }
    });
    input.addEventListener("blur", () => commit(true));
    name.append(input);
    input.focus();
    input.select();
  };

  const render = () => {
    const favs = favorites.list();
    empty.hidden = favs.length > 0 || adding;
    list.replaceChildren(...favs.map((fav) => {
      const li = Object.assign(document.createElement("li"), { className: "saved-item" });
      const main = Object.assign(document.createElement("button"), { type: "button", className: "saved-main" });
      const icon = Object.assign(document.createElement("span"), { className: "saved-icon" });
      icon.append(svgIcon(HEART_SVG));
      const text = Object.assign(document.createElement("span"), { className: "saved-text" });
      text.append(Object.assign(document.createElement("span"), { className: "saved-name", textContent: fav.name }));
      const detail = favDetail(fav);
      if (detail) text.append(Object.assign(document.createElement("span"), { className: "saved-detail", textContent: detail }));
      main.append(icon, text);
      main.setAttribute("aria-label", `Use ${fav.name} as destination`);
      main.addEventListener("click", () => {
        applyFavorite(to, fav);
        flash(to);
        geo?.locateIfAllowed();
      });
      const more = Object.assign(document.createElement("button"), { type: "button", className: "swap saved-more" });
      more.setAttribute("aria-label", `More actions for ${fav.name}`);
      more.setAttribute("aria-haspopup", "dialog");
      more.append(svgIcon(MORE_SVG));
      more.addEventListener("click", () => sheet.open(fav.name, more, {
        start: () => {
          applyFavorite(from, fav);
          flash(from);
        },
        rename: () => rename(li, fav),
        remove: () => favorites.remove(fav),
      }));
      li.append(main, more);
      return li;
    }));
  };

  window.addEventListener("favorites", render);
  window.addEventListener("storage", (e) => e.key === favorites.KEY && render());
  window.addEventListener("pageshow", render);
  render();
}

function initActionSheet() {
  const root = document.getElementById("saved-sheet");
  const title = document.getElementById("saved-sheet-title");
  let handlers = null;
  let opener = null;
  const onKey = (e) => {
    if (e.key === "Escape") close(true);
  };
  const close = (refocus) => {
    root.hidden = true;
    handlers = null;
    document.removeEventListener("keydown", onKey);
    if (refocus) opener?.focus();
  };
  root.addEventListener("click", (e) => {
    if (e.target.closest("[data-close]")) return close(true);
    const item = e.target.closest("[data-action]");
    const run = item && handlers?.[item.dataset.action];
    close(false);
    run?.();
  });
  return {
    open(name, from, h) {
      handlers = h;
      opener = from;
      title.textContent = name;
      root.hidden = false;
      document.addEventListener("keydown", onKey);
      root.querySelector("[data-action]").focus();
    },
  };
}

function endpointField(side, myLocation) {
  const input = document.getElementById(side);
  const chip = document.getElementById(`${side}-chip`);
  const chipLabel = chip.querySelector(".chip-label");
  const point = document.getElementById(`${side}-point`);
  const label = document.getElementById(`${side}-label`);
  const updateChipIcon = () => {
    const on = !point.disabled;
    const gps = on && label.value === myLocation;
    const chipEl = chip.querySelector(".chip");
    chipEl.classList.toggle("gps", gps);
    chipEl.classList.toggle("fav", on && !gps && !!favorites.find({ point: point.value }));
  };
  const setPoint = (value, text) => {
    const on = !!value;
    point.value = on ? value : "";
    label.value = on ? text : "";
    point.disabled = label.disabled = !on;
    input.disabled = on;
    if (on) input.value = "";
    chipLabel.textContent = on ? text : "";
    updateChipIcon();
    input.hidden = on;
    chip.hidden = !on;
    input.dispatchEvent(new Event("change"));
  };
  window.addEventListener("favorites", updateChipIcon);
  window.addEventListener("pageshow", updateChipIcon);
  updateChipIcon();
  return {
    side,
    input,
    edit: document.getElementById(`${side}-chip-edit`),
    isPoint: () => !point.disabled,
    label: () => (point.disabled ? "" : label.value),
    setPoint,
    clear: () => setPoint(""),
  };
}

function initSearchSubmit() {
  const button = document.querySelector(".search-submit");
  if (!button) return;
  const setBusy = (on) => {
    button.disabled = on;
    button.classList.toggle("busy", on);
    button.setAttribute("aria-busy", on);
  };
  button.form.addEventListener("submit", (e) => {
    if (button.disabled) {
      e.preventDefault();
      return;
    }
    setTimeout(() => setBusy(!e.defaultPrevented));
  });
  window.addEventListener("pageshow", () => setBusy(false));
}

function openPicker(form, side, query) {
  const params = new URLSearchParams(new FormData(form));
  for (const [k, v] of [...params]) if (!v) params.delete(k);
  params.set("for", side);
  if (query) {
    for (const k of [side, `${side}_point`, `${side}_label`]) params.delete(k);
    params.set("q", query);
  }
  location.href = `/pick?${params}`;
}

const BRNO_CENTER = [16.6068, 49.1951];

function initPicker() {
  const el = document.getElementById("pick-map");
  if (!el) return;
  if (!window.maplibregl) {
    el.textContent = "Map could not be loaded.";
    el.classList.add("map-error");
    return;
  }
  const input = document.getElementById("pick-point");
  const labelInput = document.getElementById("pick-label");
  const confirm = document.getElementById("pick-confirm");
  const sheet = {
    title: document.getElementById("sheet-title"),
    dist: document.getElementById("sheet-dist"),
    detail: document.getElementById("sheet-detail"),
    results: document.getElementById("sheet-results"),
  };
  const idle = { title: sheet.title.textContent, detail: sheet.detail.textContent };
  const parse = (s) => {
    const [lat, lon] = (s || "").split(",").map(Number);
    return Number.isFinite(lat) && Number.isFinite(lon) && s ? [lon, lat] : null;
  };
  const initial = parse(el.dataset.point);
  const center = parse(el.dataset.center);
  const origin = parse(el.dataset.ref);
  const originLabel = el.dataset.refLabel;
  const isStart = el.dataset.side === "from";

  let scheme = currentScheme();
  const map = new maplibregl.Map({
    container: el,
    style: MAP_STYLES[scheme],
    center: center || BRNO_CENTER,
    zoom: center ? 15 : 12,
    attributionControl: { compact: true },
    dragRotate: false,
    pitchWithRotate: false,
  });
  map.touchZoomRotate.disableRotation();
  map.addControl(new maplibregl.NavigationControl({ showCompass: false }), "top-right");
  map.addControl(new maplibregl.GeolocateControl({ positionOptions: { enableHighAccuracy: true } }), "top-right");
  map.on("error", (e) => console.warn("map:", e.error && e.error.message));
  lightQuery.addEventListener("change", () => {
    scheme = currentScheme();
    map.setStyle(MAP_STYLES[scheme]);
  });

  const defaultLabel = el.dataset.defaultLabel;
  let marker = null;
  let chosen = null;
  let resultCount = 0;
  let searching = false;

  const renderSheet = () => {
    if (chosen) {
      sheet.title.textContent = chosen.name;
      sheet.detail.textContent = chosen.detail || idle.detail;
      sheet.dist.textContent = origin ? `${formatDistance(distanceMeters(origin, chosen.lngLat))} ${originLabel}` : "";
    } else {
      sheet.title.textContent = searching ? "Searching…" : resultCount ? `${resultCount} ${resultCount === 1 ? "place" : "places"} found` : idle.title;
      sheet.detail.textContent = resultCount && !searching ? "Tap a pin to choose it." : idle.detail;
      sheet.dist.textContent = "";
    }
    sheet.results.hidden = !resultCount;
    sheet.results.textContent = `Show list (${resultCount})`;
    confirm.disabled = !chosen;
    if (saveMode) {
      nameInput.hidden = !chosen;
      sheet.title.hidden = !!chosen;
    }
  };

  const saveMode = el.dataset.mode === "save";
  const nameInput = document.getElementById("sheet-name");
  if (saveMode) {
    input.form.addEventListener("submit", (e) => {
      e.preventDefault();
      if (!chosen) return;
      favorites.add({ name: nameInput.value.trim() || chosen.name, point: input.value, label: chosen.name });
      location.href = el.dataset.back || "/";
    });
  }

  const place = (lngLat, info) => {
    const ll = maplibregl.LngLat.convert(lngLat);
    const name = info?.name || defaultLabel;
    if (saveMode) nameInput.value = name;
    if (!marker) {
      marker = isStart
        ? new maplibregl.Marker({ element: endpointMarker("start", name), anchor: "left", offset: [-11, 0] })
        : new maplibregl.Marker({ element: endpointMarker("end", name), anchor: "bottom-left", offset: [-14, 0] });
      marker.setLngLat(ll).addTo(map);
    }
    marker.setLngLat(ll);
    marker.getElement().querySelector(".mk-label").textContent = name;
    input.value = `${ll.lat.toFixed(5)},${ll.lng.toFixed(5)}`;
    labelInput.value = name;
    chosen = { name, detail: info?.detail || "", lngLat: [ll.lng, ll.lat] };
    renderSheet();
  };
  if (initial) place(initial, { name: el.dataset.label });
  else renderSheet();

  const search = initPlaceSearch(map, origin, {
    pick: (p) => {
      place([p.lon, p.lat], p);
      map.flyTo({ center: [p.lon, p.lat], zoom: Math.max(map.getZoom(), 16) });
    },
    results: (n) => {
      resultCount = n;
      renderSheet();
    },
    busy: (on) => {
      searching = on;
      renderSheet();
    },
  });
  sheet.results.addEventListener("click", () => search?.showList());

  map.on("click", (e) => {
    if (search?.consumeTap()) return;
    if (e.originalEvent.target.closest?.(".place-pin")) return;
    search?.unmarkChosen();
    place(e.lngLat);
  });
}

function distanceMeters([lon1, lat1], [lon2, lat2]) {
  const rad = Math.PI / 180;
  const dLat = (lat2 - lat1) * rad;
  const dLon = (lon2 - lon1) * rad;
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(lat1 * rad) * Math.cos(lat2 * rad) * Math.sin(dLon / 2) ** 2;
  return 2 * 6371000 * Math.asin(Math.min(1, Math.sqrt(h)));
}

function formatDistance(m) {
  if (m < 1000) return `${Math.max(10, Math.round(m / 10) * 10)} m`;
  return `${(m / 1000).toFixed(m < 10000 ? 1 : 0)} km`;
}

const PLACE_MIN_CHARS = 2;
const PLACE_DEBOUNCE_MS = 300;

function initPlaceSearch(map, origin, on) {
  const input = document.getElementById("place-q");
  if (!input) return null;
  const list = document.getElementById("place-list");
  const progress = document.getElementById("search-progress");
  let items = [];
  let pins = [];
  let active = -1;
  let timer = null;
  let seq = 0;
  let pending = false;
  let tapDismisses = false;
  let lastQuery = null;

  const listOpen = () => !list.hidden;
  const close = () => {
    list.hidden = true;
    input.setAttribute("aria-expanded", "false");
    active = -1;
  };
  const highlight = (i) => {
    active = i;
    [...list.children].forEach((li, k) => li.setAttribute("aria-selected", String(k === i)));
    pins.forEach((m, k) => m.getElement().classList.toggle("active", k === i));
    if (i >= 0 && list.children[i]) list.children[i].scrollIntoView({ block: "nearest" });
  };
  const setBusy = (value) => {
    pending = value;
    progress.hidden = !value;
    list.classList.toggle("stale", value && items.length > 0);
    on.busy(value);
  };
  const clearPins = () => {
    pins.forEach((m) => m.remove());
    pins = [];
  };
  const markChosen = (p) => pins.forEach((m) => m.getElement().classList.toggle("chosen", m.place === p));
  const choose = (p) => {
    close();
    input.blur();
    markChosen(p);
    on.pick(p);
  };
  const showPins = (places) => {
    clearPins();
    if (!places.length) return;
    const bounds = new maplibregl.LngLatBounds();
    pins = places.map((p) => {
      const el = document.createElement("button");
      el.type = "button";
      el.className = "place-pin";
      el.setAttribute("aria-label", [p.name, p.detail, p.dist].filter(Boolean).join(", "));
      el.addEventListener("click", (e) => {
        e.stopPropagation();
        choose(p);
      });
      bounds.extend([p.lon, p.lat]);
      const m = new maplibregl.Marker({ element: el, anchor: "center" }).setLngLat([p.lon, p.lat]).addTo(map);
      m.place = p;
      return m;
    });
    if (places.length === 1) map.flyTo({ center: [places[0].lon, places[0].lat], zoom: Math.max(map.getZoom(), 15) });
    else map.fitBounds(bounds, { padding: 48, maxZoom: 16 });
  };
  const message = (text) => {
    list.replaceChildren(Object.assign(document.createElement("li"), { className: "place-empty", textContent: text }));
    list.hidden = false;
    input.setAttribute("aria-expanded", "true");
  };
  const render = () => {
    if (!items.length) return message(pending ? "Searching…" : "Nothing found");
    list.replaceChildren(...items.map((p, i) => {
      const li = document.createElement("li");
      li.role = "option";
      li.id = `place-list-${i}`;
      li.append(p.name);
      if (p.dist) li.append(Object.assign(document.createElement("span"), { className: "place-dist", textContent: p.dist }));
      if (p.detail) li.append(Object.assign(document.createElement("span"), { className: "place-detail", textContent: p.detail }));
      li.addEventListener("mousedown", (e) => e.preventDefault());
      li.addEventListener("click", () => choose(p));
      li.addEventListener("mouseenter", () => highlight(i));
      return li;
    }));
    list.hidden = false;
    input.setAttribute("aria-expanded", "true");
    highlight(-1);
  };

  const run = async () => {
    clearTimeout(timer);
    const q = input.value.trim();
    if (q.length < PLACE_MIN_CHARS) {
      seq++;
      lastQuery = null;
      items = [];
      clearPins();
      setBusy(false);
      on.results(0);
      return close();
    }
    const id = ++seq;
    lastQuery = q;
    setBusy(true);
    if (document.activeElement === input && !items.length) message("Searching…");
    try {
      const res = await fetch(`/api/places?${new URLSearchParams({ q })}`);
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      let places = await res.json();
      if (id !== seq) return;
      if (origin) {
        places = places
          .map((p) => ({ ...p, meters: distanceMeters(origin, [p.lon, p.lat]) }))
          .sort((a, b) => a.meters - b.meters)
          .map((p) => ({ ...p, dist: formatDistance(p.meters) }));
      }
      items = places;
      setBusy(false);
      on.results(places.length);
      showPins(places);
      if (document.activeElement === input || !places.length) render();
    } catch (e) {
      if (id !== seq) return;
      items = [];
      setBusy(false);
      on.results(0);
      clearPins();
      message("Place search is unavailable right now");
    }
  };

  input.addEventListener("input", () => {
    clearTimeout(timer);
    timer = setTimeout(run, PLACE_DEBOUNCE_MS);
  });
  input.addEventListener("focus", () => items.length && render());
  input.addEventListener("blur", close);
  input.addEventListener("keydown", (e) => {
    if (e.key === "Enter") {
      e.preventDefault();
      if (listOpen() && active >= 0 && items[active]) return choose(items[active]);
      close();
      input.blur();
      if (input.value.trim() !== lastQuery) run();
      return;
    }
    if (e.key === "Escape") return close();
    if (!listOpen() || !items.length) return;
    if (e.key === "ArrowDown") {
      e.preventDefault();
      highlight((active + 1) % items.length);
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      highlight(active <= 0 ? items.length - 1 : active - 1);
    }
  });

  map.getContainer().addEventListener("pointerdown", () => {
    tapDismisses = listOpen() || document.activeElement === input;
  }, true);
  map.on("click", close);
  map.on("dragstart", () => input.blur());
  if (input.value.trim()) run();

  return {
    showList: () => (items.length ? render() : input.focus()),
    unmarkChosen: () => markChosen(null),
    consumeTap: () => {
      const v = tapDismisses;
      tapDismisses = false;
      if (v) input.blur();
      return v;
    },
  };
}

function showFormError(form, text) {
  let el = form.querySelector(".form-error");
  if (!el) {
    el = Object.assign(document.createElement("p"), { className: "form-error", role: "alert" });
    form.prepend(el);
  }
  el.textContent = text;
}

function initGeolocation(form, from, myLocation) {
  if (!("geolocation" in navigator)) {
    if (from.label() === myLocation) from.clear();
    return null;
  }
  const field = from.input.closest(".field");
  const placeholder = from.input.placeholder;
  const replaceable = () => (!from.isPoint() && !from.input.value.trim()) || from.label() === myLocation;
  let busy = false;
  const setBusy = (on, silent) => {
    busy = on;
    if (silent) return;
    field.classList.toggle("locating", on);
    from.input.placeholder = on ? "Locating…" : placeholder;
  };
  let request = 0;
  const locate = (silent) => {
    if (busy && silent) return;
    if (!silent && !from.isPoint()) from.input.value = "";
    setBusy(true, silent);
    const id = ++request;
    navigator.geolocation.getCurrentPosition(
      (pos) => {
        if (id !== request) return;
        setBusy(false, silent);
        if (silent && !replaceable()) return;
        const { latitude, longitude } = pos.coords;
        from.setPoint(`${latitude.toFixed(4)},${longitude.toFixed(4)}`, myLocation);
      },
      (err) => {
        if (id !== request) return;
        setBusy(false, silent);
        if (silent) return;
        showFormError(form, err.code === err.PERMISSION_DENIED
          ? "Location access is blocked. Allow it in the browser settings."
          : "Could not get your location. Try again.");
      },
      { enableHighAccuracy: true, timeout: 15000, maximumAge: silent ? 60000 : 0 },
    );
  };
  autoLocate(replaceable, () => locate(true));
  const locateIfAllowed = async () => {
    if (from.isPoint() || from.input.value.trim()) return;
    try {
      const status = await navigator.permissions?.query({ name: "geolocation" });
      if (status?.state === "granted" && !from.isPoint() && !from.input.value.trim()) locate(false);
    } catch {}
  };
  return { locate, locateIfAllowed };
}

async function autoLocate(wanted, locate) {
  if (!navigator.permissions?.query || !wanted()) return;
  try {
    const status = await navigator.permissions.query({ name: "geolocation" });
    if (status.state === "granted" && wanted()) locate();
  } catch {}
}

if ("serviceWorker" in navigator) {
  window.addEventListener("load", () => {
    navigator.serviceWorker.register("/sw.js").catch((e) => console.warn("service worker:", e));
  });
}

function initResults() {
  const list = document.getElementById("journeys");
  if (!list) return;
  const form = document.getElementById("results-form");
  const controls = document.querySelector(".results-controls");
  const progress = document.getElementById("results-progress");
  let pending = null;
  let changed = null;

  const syncHref = (doc, selector) => {
    const fresh = doc.querySelector(selector);
    const own = document.querySelector(selector);
    if (fresh && own) own.setAttribute("href", fresh.getAttribute("href"));
  };

  const showError = (url, trigger) => {
    const p = Object.assign(document.createElement("p"), { className: "card empty results-error", role: "alert" });
    const retry = Object.assign(document.createElement("button"), { type: "button", className: "accent", textContent: "Try again" });
    retry.addEventListener("click", () => load(url, trigger.isConnected ? trigger : document.querySelector(".refresh"), true));
    p.append(Object.assign(document.createElement("span"), { textContent: "Couldn't load connections." }), retry);
    list.replaceChildren(p);
  };

  const settle = (p) => {
    if (p.label != null) p.trigger.textContent = p.label;
    if (pending !== p) {
      if (pending?.trigger !== p.trigger) p.trigger.classList.remove("busy");
      return;
    }
    pending = null;
    p.trigger.classList.remove("busy");
    list.classList.remove("stale");
    list.removeAttribute("aria-busy");
    progress?.classList.remove("active");
  };

  const load = async (url, trigger, dim) => {
    if (pending && pending.url === url) return;
    pending?.ctrl.abort();
    const p = { url, trigger, ctrl: new AbortController(), label: null };
    pending = p;
    trigger.classList.add("busy");
    if (trigger.classList.contains("more-link")) {
      p.label = trigger.textContent;
      trigger.textContent = "Loading more…";
    }
    list.classList.toggle("stale", dim);
    list.setAttribute("aria-busy", "true");
    progress?.classList.add("active");
    try {
      const res = await fetch(url, { headers: { Accept: "text/html" }, signal: p.ctrl.signal });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const doc = new DOMParser().parseFromString(await res.text(), "text/html");
      const fresh = doc.getElementById("journeys");
      if (!fresh) throw new Error("no results in response");
      if (pending !== p) return;
      list.replaceChildren(...fresh.childNodes);
      const n = doc.querySelector('.alt-form input[name="n"]');
      const current = form?.querySelector('input[name="n"]');
      if (n && current) current.value = n.value;
      syncHref(doc, ".refresh");
      syncHref(doc, ".back");
      history.replaceState(null, "", url);
    } catch (e) {
      if (p.ctrl.signal.aborted || pending !== p) return;
      console.warn("results:", e);
      showError(url, trigger);
    } finally {
      settle(p);
    }
  };

  controls?.addEventListener("change", (e) => {
    changed = e.target.closest(".segment, .toggle-chip");
  }, true);

  form?.addEventListener("submit", (e) => {
    e.preventDefault();
    const params = new URLSearchParams(new FormData(form));
    load(`${form.action}?${params}`, changed || form, true);
    changed = null;
  });

  document.addEventListener("click", (e) => {
    const a = e.target.closest(".more-link, .refresh");
    if (!a || e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    load(a.href, a, a.classList.contains("refresh"));
  });

  window.addEventListener("pageshow", (e) => {
    if (!e.persisted || !pending) return;
    const p = pending;
    p.ctrl.abort();
    settle(p);
  });
}
