"use strict";

const MAX_PACES = 5;
const $ = (id) => document.getElementById(id);

let shown = null; // the city and paces on screen, or null if there are none
let pickedCity = null; // the city picked in the form, such as "Austin, TX"

// The city and paces are in the page's address, so people can share it. The
// browser also remembers the last ones someone chose, for opening the page
// without them. Looking at a friend's link doesn't change what's remembered.
const savedLink = {
	get: () => localStorage.getItem("link") ?? "",
	set: (link) => localStorage.setItem("link", link),
};

// What this browser's alerts are for: { city, notify_at, timezone }, or null.
const savedAlert = {
	get: () => JSON.parse(localStorage.getItem("alert")),
	set: (alert) => localStorage.setItem("alert", JSON.stringify(alert)),
	clear: () => localStorage.removeItem("alert"),
};

// linkFor returns the part of the address with the settings, such as
// "?city=San+Antonio,TX&paces=8:00,10:00". GET /paces takes the same.
function linkFor({ city, paces }) {
	const name = encodeURIComponent(city.replace(", ", ",")).replaceAll("%2C", ",").replaceAll("%20", "+");
	return `?city=${name}&paces=${paces.map(formatPace).join(",")}`;
}

// request calls the API. It returns the response, or throws an Error with a
// message for the user and the status code.
async function request(method, path, body) {
	let res;
	try {
		res = await fetch(path, { method, body: body && JSON.stringify(body) });
	} catch {
		throw new Error("Can't reach the server. Check your connection and try again.");
	}
	if (!res.ok) {
		const err = new Error((await res.text()).trim());
		err.status = res.status;
		throw err;
	}
	return res;
}

function showMessage(text) {
	$("message").textContent = text;
	$("message").hidden = !text;
	if (text) $("message").scrollIntoView({ block: "nearest" });
}


// formatTime writes a time in the city as "Mon 9:38 AM".
function formatTime(text) {
        return cityTime(text).toLocaleString("en-US", { weekday: "short", hour: "numeric", minute: "2-digit", timeZone: "UTC" });
}

// cityName turns "Houston, TX" into "Houston".
function cityName(city) {
	return city.split(",")[0];
}

// ---- Units: the API and the links always use miles and °F ----

const KM_PER_MILE = 1.609344;
const inUS = navigator.language.endsWith("-US");

// The units someone chose, such as "km,F", or null. They're also in the address,
// because a new Home Screen icon on an iPhone doesn't know what's in localStorage.
let chosenUnits = localStorage.getItem("units") ?? new URLSearchParams(location.search).get("units");
if (!/^(mi|km),(F|C)$/.test(chosenUnits)) chosenUnits = null;

// Two separate units, because some people run in km but know the weather in °F.
const units = { pace: inUS ? "mi" : "km", temp: inUS ? "F" : "C" };
if (chosenUnits) [units.pace, units.temp] = chosenUnits.split(",");

// withUnits returns a link with the chosen units, instead of any it had.
function withUnits(link) {
	return link.replace(/&units=[^&]*/, "") + (chosenUnits ? `&units=${chosenUnits}` : "");
}

// These two convert the seconds of a pace, and showTemp a temperature.
const fromMile = (secs) => (units.pace === "km" ? Math.round(secs / KM_PER_MILE) : secs);
const toMile = (secs) => (units.pace === "km" ? Math.round(secs * KM_PER_MILE) : secs);
const showTemp = (f) => (units.temp === "C" ? Math.round((f - 32) / 1.8) : f);

const perUnit = () => (units.pace === "km" ? "per km" : "per mile");

// showUnits updates the switches and the form's "per mile".
function showUnits() {
	for (const button of document.querySelectorAll("[data-unit]")) {
		button.setAttribute("aria-pressed", button.dataset.unit === units[button.dataset.kind]);
	}
	$("per-unit").textContent = perUnit();
}

// changeUnit converts the paces view, but not what's typed in the form: 5:00
// stays 5:00, because then the switch says what the person meant.
function changeUnit({ kind, unit }) {
	units[kind] = unit;
	chosenUnits = `${units.pace},${units.temp}`;
	localStorage.setItem("units", chosenUnits);
	showUnits();
	if ($("paces-view").hidden) return;
	showPaces(shown);
	// Really load the new address, for Add to Home Screen on an iPhone: see save.
	if (navigator.standalone === false) location.reload();
}

// ---- Paces: the API uses seconds, people use 8:30 ----

function formatPace(secs) {
	return `${Math.floor(secs / 60)}:${String(secs % 60).padStart(2, "0")}`;
}

// parsePace turns the text of the two boxes into seconds. Empty seconds count
// as 00. Returns null if it isn't a pace.
function parsePace(minutes, seconds) {
	if (!/^\d{1,2}$/.test(minutes) || !/^([0-5]?\d)?$/.test(seconds)) return null;
	return Number(minutes) * 60 + Number(seconds);
}

// ---- The paces view ----

// cityTime reads "2026-07-01T05:00:00-05:00" as 5 AM, whatever time zone the
// browser is in, because the runner cares about the time in that city.
function cityTime(text) {
	return new Date(text.slice(0, 19) + "Z");
}

// formatHours writes a block's hours as "4 PM – 7 PM", with the weekday for
// hours that aren't today.
function formatHours(block, today) {
	const start = cityTime(block.start);
	const end = cityTime(block.end);
	end.setUTCHours(end.getUTCHours() + 1); // block.end is the start of the last hour

	const day = (d) => d.toLocaleDateString("en-US", { weekday: "short", timeZone: "UTC" });
	// India's clocks are half an hour off, so there the forecast hours start at 5:30.
	const hour = (d) => d.toLocaleTimeString("en-US", {
		hour: "numeric", minute: d.getUTCMinutes() ? "2-digit" : undefined, timeZone: "UTC",
	});
	const startDay = day(start) === day(today) ? "" : day(start) + " ";
	const endDay = day(end) === day(start) ? "" : day(end) + " ";
	return `${startDay}${hour(start)} – ${endDay}${hour(end)}`;
}

function formatBlockPace(block) {
	if (block.too_hot) return "Too hot";
	const fast = formatPace(fromMile(block.fast_secs));
	const slow = formatPace(fromMile(block.slow_secs));
	return fast === slow ? fast : `${fast}–${slow}`;
}

// formatWeather shows a range, because the weather changes within a block.
function formatWeather(block) {
	const range = (low, high) => (low === high ? `${low}°` : `${low}–${high}°`);
	const temp = range(showTemp(block.temp_low), showTemp(block.temp_high));
	const dewPoint = range(showTemp(block.dew_point_low), showTemp(block.dew_point_high));
	return `${temp} · dew ${dewPoint}`;
}

// textBox returns a <div> with a CSS class and a text.
function textBox(className, text) {
	const box = document.createElement("div");
	box.className = className;
	box.textContent = text;
	return box;
}

// hoursBlock shows block number index: the hours and weather on the left, and
// what each target pace becomes on the right. Only the weather splits the hours
// into blocks, so they're the same for every pace.
function hoursBlock(adjustments, index) {
	const blocks = adjustments[0].blocks;
	const when = textBox("when", formatHours(blocks[index], cityTime(blocks[0].start)));
	when.append(textBox("hint", formatWeather(blocks[index])));

	const paces = textBox("paces", "");
	for (const adjustment of adjustments) {
		paces.append(
			textBox("target", formatPace(fromMile(adjustment.target_secs))), // the CSS adds an arrow
			textBox("pace", formatBlockPace(adjustment.blocks[index])),
		);
	}

	const box = textBox("block", "");
	box.append(when, paces);
	return box;
}

// hoursNote explains the hours that showPaces leaves out.
function hoursNote(blocks) {
	if (blocks.length === 0) return "The forecast isn't here yet. Open the page again in a minute.";
	if (blocks.every((b) => !b.warm)) {
		return "Heat makes little or no difference in the next 24 hours. Run your target paces as they are.";
	}
	return blocks.some((b) => !b.warm) ? "Other hours: run your target pace." : "";
}

function showPaces(paces) {
	shown = { ...paces, paces: paces.adjustments.map((a) => a.target_secs) };
	history.replaceState(null, "", withUnits(linkFor(shown))); // the address always matches the screen
	$("city-name").textContent = shown.city;
	const blocks = shown.adjustments[0].blocks;
	$("pace-list").replaceChildren(
		...blocks.flatMap((block, index) => (block.warm ? [hoursBlock(shown.adjustments, index)] : [])));
	$("pace-list").hidden = !blocks.some((b) => b.warm);
	$("hours-note").textContent = hoursNote(blocks);
	// The time is in the city's time zone, like the hours in the list.
	$("forecast-at").textContent = shown.forecast_at
		? `Updated ${formatTime(shown.forecast_at)}, ${cityName(shown.city)} time`
		: "";
	$("paces-form").hidden = true;
	$("paces-view").hidden = false;
	showAlertTime();
	updateAlerts();
}

async function getPaces(link) {
	const res = await request("GET", "/paces" + link);
	return res.json();
}

// openedFromIcon is true if the page was opened from the Home Screen.
const openedFromIcon = navigator.standalone || matchMedia("(display-mode: standalone)").matches;

// firstLink returns the settings to start with, or "" for a new visitor.
function firstLink() {
	const inAddress = new URLSearchParams(location.search).has("city") ? location.search : "";
	// A Home Screen icon always opens the address it was made with, even after
	// someone changed their paces, so there the remembered ones are newer.
	return openedFromIcon ? savedLink.get() || inAddress : inAddress || savedLink.get();
}

// start shows the paces for the first link, or the empty form if there is none.
async function start() {
	let link = firstLink();
	if (!link) {
		showForm();
		return;
	}
	link = withUnits(link);
	$("loading").hidden = false;
	if (link !== location.search && !openedFromIcon) {
		location.replace(link); // not only history.replaceState: see save
		return;
	}
	try {
		showPaces(await getPaces(link));
	} catch (err) {
		if (err.status === 400) { // such as a typo in the address
			showForm();
			showMessage(`Can't show these paces: ${err.message}.`);
			return;
		}
		showMessage(err.message);
	} finally {
		$("loading").hidden = true;
	}
}

// refresh loads the paces on screen again.
async function refresh() {
	const link = location.search;
	try {
		const paces = await getPaces(link);
		// Skip it if someone started editing in the meantime.
		if ($("paces-view").hidden || link !== location.search) return;
		showMessage("");
		showPaces(paces);
	} catch (err) {
		showMessage(err.message);
	}
}

// share opens the phone's share menu, or copies the link if there is none.
async function share() {
	const url = location.origin + "/" + linkFor(shown);
	try {
		if (navigator.share) {
			await navigator.share({ title: `Running paces for ${shown.city}`, url });
			return;
		}
		await navigator.clipboard.writeText(url);
		$("share").textContent = "Link copied";
		setTimeout(() => { $("share").textContent = "Share"; }, 2000);
	} catch (err) {
		if (err.name === "AbortError") return; // closed the menu
		showMessage("Couldn't share the link. Copy it from the address bar instead.");
	}
}

// ---- Alerts ----

// Browsers only have these on HTTPS or localhost. On an iPhone, they appear
// once the page is on the Home Screen.
const alertsSupported = "serviceWorker" in navigator && "PushManager" in window && "Notification" in window;

// subscription returns this browser's push subscription, or null if alerts are off.
async function subscription() {
	if (!alertsSupported) return null;
	const registration = await navigator.serviceWorker.getRegistration();
	return registration ? registration.pushManager.getSubscription() : null;
}

// The alert time is in the person's own time zone, not the city's.
const browserZone = Intl.DateTimeFormat().resolvedOptions().timeZone;

// zoneName turns "America/Chicago" into "Central Time".
function zoneName(zone) {
	const format = new Intl.DateTimeFormat("en-US", { timeZone: zone, timeZoneName: "longGeneric" });
	return format.formatToParts().find((part) => part.type === "timeZoneName").value;
}

function showAlertTime() {
	const alert = savedAlert.get();
	$("alert-time").value = alert ? alert.notify_at : "06:00";
	$("alert-zone").textContent = zoneName(alert ? alert.timezone : browserZone);
	updateSaveAlert();
}

// updateSaveAlert enables the Save button if the alert isn't what's on screen.
function updateSaveAlert() {
	const alert = savedAlert.get();
	const time = $("alert-time").value;
	// Compare the names, because Chicago and Menominee are both Central Time.
	const moved = alert !== null && zoneName(alert.timezone) !== zoneName(browserZone);
	const saved = alert !== null && time === alert.notify_at && alert.city === shown.city && !moved;
	$("save-alert").disabled = saved;
	$("save-alert").textContent = saved ? "Saved" : "Save";

	// The saved time zone stays until the person saves again, so tell them.
	$("zone-note").textContent =
		`You're in ${zoneName(browserZone)} now. Save the time again to get alerts at ${formatClock(time)} there.`;
	$("zone-note").hidden = !moved || !time;
}

// formatClock turns "20:00" into "8:00 PM".
function formatClock(time) {
	return new Date(`2000-01-01T${time}`).toLocaleTimeString("en-US", { hour: "numeric", minute: "2-digit" });
}

// readAlert returns the alert that's on screen, as the API expects it.
function readAlert() {
	if (!$("alert-time").value) throw new Error("Pick a time for the alert.");
	return { city: shown.city, notify_at: $("alert-time").value, timezone: browserZone };
}

// rememberAlert is for after the server saved an alert. It also remembers the
// paces on screen, because tapping an alert opens the remembered ones.
function rememberAlert(alert) {
	savedAlert.set(alert);
	savedLink.set(linkFor(shown));
	showAlertTime();
}

// changeAlert saves another city or time for alerts that are already on.
async function changeAlert(alert) {
	const current = await subscription();
	try {
		await request("PUT", "/alerts", { ...alert, endpoint: current ? current.endpoint : "" });
	} catch (err) {
		if (err.status !== 404) throw err;
		savedAlert.clear(); // the server doesn't know this browser anymore
		throw new Error("Alerts are off for this device. Turn them on again.");
	}
	rememberAlert(alert);
}

async function updateAlerts() {
	const show = (hint, button, on = false) => {
		$("alert-time-field").hidden = !button;
		$("save-alert").hidden = !on; // turning alerts on saves the time too
		updateSaveAlert();
		$("alerts-hint").textContent = hint;
		$("alerts-button").textContent = button;
		$("alerts-button").hidden = !button;
		$("alerts").hidden = false;
	};
	if (!alertsSupported) {
		// Only iPhones and iPads have navigator.standalone. It's false in a normal tab.
		if (window.isSecureContext && navigator.standalone === false) {
			show("Get an alert on days when heat slows you down. On this device, it needs an icon first:", "");
			$("icon-steps").hidden = false;
		}
		return;
	}
	if (await alertsOn()) {
		const { city } = savedAlert.get();
		const hint = city === shown.city
			? `You get an alert at this time if heat slows you down in ${city} in the next 24 hours.`
			: `Your alerts are for ${city}. Save to get them for ${shown.city} instead.`;
		show(hint, "Turn off alerts", true);
	} else if (Notification.permission === "denied") {
		show("Notifications are blocked for this page. Allow them in your browser's settings, then reload.", "");
	} else {
		try {
			await request("GET", "/push/key");
		} catch {
			return; // this server doesn't send alerts
		}
		show(`Get an alert on days when heat slows you down in ${cityName(shown.city)}. We'll send a test right away.`, "Turn on alerts");
	}
}

// alertsOn needs both: the browser can drop its subscription on its own, and
// without a saved alert the server doesn't know about it.
async function alertsOn() {
	return savedAlert.get() !== null && await subscription() !== null;
}

async function turnOnAlerts() {
	const alert = readAlert();

	// Ask first: browsers only allow the question right after a tap.
	if (await Notification.requestPermission() !== "granted") return;

	const res = await request("GET", "/push/key");
	const { key } = await res.json();
	await navigator.serviceWorker.register("/sw.js");
	const registration = await navigator.serviceWorker.ready;
	const created = await registration.pushManager.subscribe({
		userVisibleOnly: true, // a promise to show every message, which browsers require
		applicationServerKey: key,
	});
	try {
		await request("POST", "/alerts", { ...alert, subscription: created });
	} catch (err) {
		await created.unsubscribe(); // so the page doesn't say alerts are on
		throw err;
	}
	rememberAlert(alert);
}

async function turnOffAlerts() {
	const current = await subscription();
	await request("DELETE", "/alerts", { endpoint: current.endpoint });
	savedAlert.clear();
	await current.unsubscribe();
}

// runAlertAction runs one of the functions above for a button, and then shows
// the new state.
async function runAlertAction(button, action) {
	button.disabled = true;
	showMessage("");
	try {
		await action();
	} catch (err) {
		showMessage(err.message);
	} finally {
		button.disabled = false;
		await updateAlerts();
	}
}

// ---- The form, for new visitors and for editing ----

function showForm() {
	pickedCity = shown ? shown.city : null;
	$("city").value = pickedCity ?? "";
	hideCities();
	$("pace-inputs").replaceChildren();
	for (const secs of shown ? shown.paces : [null]) addPaceInput(secs);
	$("cancel").hidden = !shown;
	$("paces-view").hidden = true;
	$("paces-form").hidden = false;
}

function paceBox(label, placeholder, value) {
	const input = document.createElement("input");
	input.inputMode = "numeric";
	input.maxLength = 2;
	input.autocomplete = "off";
	input.placeholder = placeholder;
	input.setAttribute("aria-label", label);
	input.value = value;
	return input;
}

// addPaceInput adds a row with a minutes and a seconds box, and returns the
// minutes box.
function addPaceInput(secs) {
	const row = document.createElement("div");
	row.className = "pace-row";
	row.setAttribute("role", "group");
	row.setAttribute("aria-label", "Target pace");

	const [min, sec] = secs === null ? ["", ""] : formatPace(fromMile(secs)).split(":");
	const minutes = paceBox("Minutes", "8", min);
	const seconds = paceBox("Seconds", "30", sec);
	minutes.addEventListener("beforeinput", (event) => {
		if (event.data !== ":") return;
		event.preventDefault(); // someone typing 8:30 ends up in the next box
		seconds.focus();
	});
	seconds.addEventListener("blur", () => {
		if (/^\d$/.test(seconds.value)) seconds.value = "0" + seconds.value; // 5 becomes 05
	});

	const remove = document.createElement("button");
	remove.type = "button";
	remove.className = "quiet";
	remove.textContent = "Remove";
	remove.addEventListener("click", () => {
		row.remove();
		updatePaceButtons();
	});

	row.append(minutes, ":", seconds, remove);
	$("pace-inputs").append(row);
	updatePaceButtons();
	return minutes;
}

// updatePaceButtons keeps the form between 1 and MAX_PACES paces.
function updatePaceButtons() {
	const rows = $("pace-inputs").children;
	$("add-pace").hidden = rows.length >= MAX_PACES;
	for (const row of rows) row.querySelector("button").hidden = rows.length === 1;
}

function hideCities() {
	$("city-results").hidden = true;
	$("city-results").replaceChildren();
}

async function searchCities() {
	const query = $("city").value.trim();
	if (query.length < 2) {
		hideCities();
		return;
	}
	try {
		const res = await request("GET", `/cities?q=${encodeURIComponent(query)}`);
		const cities = await res.json();
		// Answers can arrive late: skip this one if the text has changed since.
		if (query !== $("city").value.trim() || pickedCity !== null) return;
		showCities(cities);
	} catch (err) {
		showMessage(err.message);
	}
}

function showCities(cities) {
	const items = cities.map((city) => {
		const button = document.createElement("button");
		button.type = "button";
		button.textContent = `${city.name}, ${city.state}`;
		button.addEventListener("click", () => {
			pickedCity = button.textContent;
			$("city").value = pickedCity;
			hideCities();
			$("city").focus();
		});
		const item = document.createElement("li");
		item.append(button);
		return item;
	});
	if (items.length === 0) {
		const item = document.createElement("li");
		item.className = "hint";
		item.textContent = "No match. Try a larger city nearby.";
		items.push(item);
	}
	$("city-results").replaceChildren(...items);
	$("city-results").hidden = false;
}

// readForm returns the city and paces, or throws an Error for the user.
function readForm() {
	if (pickedCity === null) throw new Error("Pick a city from the list.");
	const paces = [];
	for (const row of $("pace-inputs").children) {
		const [minutes, seconds] = row.querySelectorAll("input");
		const typed = parsePace(minutes.value.trim(), seconds.value.trim());
		if (typed === null) throw new Error("Fill in minutes and seconds for each pace, such as 8 and 30.");
		const secs = toMile(typed);
		if (secs < 180 || secs > 1800) {
			const [min, max] = [180, 1800].map((limit) => formatPace(fromMile(limit)));
			throw new Error(`Each pace must be between ${min} and ${max} ${perUnit()}.`);
		}
		paces.push(secs);
	}
	return { city: pickedCity, paces };
}

async function save(event) {
	event.preventDefault(); // or the browser reloads the page
	const button = $("paces-form").querySelector("[type=submit]");
	button.disabled = true;
	showMessage("");
	try {
		const link = linkFor(readForm());
		const paces = await getPaces(link);
		savedLink.set(link);

		const alert = savedAlert.get();
		const moveAlert = alert && alert.city !== paces.city && await alertsOn();
		if (!moveAlert && !openedFromIcon) {
			// Really open the link, because on an iPhone, Add to Home Screen uses
			// the address that the page was loaded with.
			location.assign(withUnits(link));
			return;
		}
		showPaces(paces);
		// Someone who moves to another city wants the alerts to move along.
		if (moveAlert) {
			await runAlertAction($("save-alert"), () => changeAlert({ ...alert, city: shown.city }));
		}
	} catch (err) {
		showMessage(err.message);
	} finally {
		button.disabled = false;
	}
}

// ---- Start ----

let searchTimer;
$("city").addEventListener("input", () => {
	pickedCity = null; // the text no longer matches the picked city
	clearTimeout(searchTimer);
	searchTimer = setTimeout(searchCities, 200); // wait for a pause in typing
});
$("add-pace").addEventListener("click", () => addPaceInput(null).focus());
$("paces-form").addEventListener("submit", save);
$("edit").addEventListener("click", () => {
	showMessage("");
	showForm();
});
$("cancel").addEventListener("click", () => {
	showMessage("");
	showPaces(shown);
});
$("share").addEventListener("click", share);
for (const button of document.querySelectorAll("[data-unit]")) {
	button.addEventListener("click", () => changeUnit(button.dataset));
}
$("alerts-button").addEventListener("click", (event) => {
	runAlertAction(event.target, async () => await alertsOn() ? turnOffAlerts() : turnOnAlerts());
});
$("alert-time").addEventListener("input", updateSaveAlert);
$("save-alert").addEventListener("click", (event) => {
	runAlertAction(event.target, () => changeAlert(readAlert()));
});

// A tab left open overnight would show yesterday's paces, so load them again
// when someone comes back to it, unless they're editing.
document.addEventListener("visibilitychange", () => {
	if (!document.hidden && !$("paces-view").hidden) refresh();
});

showUnits();
start();
