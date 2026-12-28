"use strict";

const MAX_PACES = 5;
const $ = (id) => document.getElementById(id);

let profile = null; // the profile on screen, or null for a new visitor
let cityID = null; // the city picked in the form

// The browser remembers the profile ID, so people come back to their paces.
const savedID = {
	get: () => localStorage.getItem("profileID"),
	set: (id) => localStorage.setItem("profileID", id),
	clear: () => localStorage.removeItem("profileID"),
};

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

function formatHours(block) {
	const start = cityTime(block.start);
	const end = cityTime(block.end);
	end.setUTCHours(end.getUTCHours() + 1); // block.end is the start of the last hour

	const day = (d) => d.toLocaleDateString("en-US", { weekday: "short", timeZone: "UTC" });
	const hour = (d) => d.toLocaleTimeString("en-US", { hour: "numeric", timeZone: "UTC" });
	const endDay = day(end) === day(start) && end - start < 24 * 3600 * 1000 ? "" : day(end) + " ";
	return `${day(start)} ${hour(start)} – ${endDay}${hour(end)}`;
}

function formatBlockPace(block) {
	if (block.too_hot) return "Too hot";
	const fast = formatPace(block.fast_secs);
	const slow = formatPace(block.slow_secs);
	return fast === slow ? fast : `${fast}–${slow}`;
}

function paceCard(adjustment) {
	const card = document.createElement("div");
	card.className = "card";
	const title = document.createElement("h3");
	title.textContent = `${formatPace(adjustment.target_secs)} target`;
	card.append(title);

	if (adjustment.blocks.length === 0) {
		const empty = document.createElement("p");
		empty.className = "hint";
		empty.textContent = "The forecast isn't here yet. We try again every hour.";
		card.append(empty);
		return card;
	}

	const table = document.createElement("table");
	for (const block of adjustment.blocks.filter((b) => b.warm)) {
		const row = table.insertRow();
		const when = document.createElement("th");
		when.scope = "row";
		when.textContent = formatHours(block);
		row.append(when);
		row.insertCell().textContent = formatBlockPace(block);
	}
	card.append(table);
	return card;
}

// coolHoursText explains the hours that paceCard leaves out.
function coolHoursText(blocks, allCool) {
	if (allCool) {
		return `Heat makes little or no difference in the next 24 hours. Run your target paces as they are.`;
	}
	if (blocks.some((b) => !b.warm)) {
		return "Hours not listed are cool enough to run your target pace.";
	}
	return "";
}

function showPaces() {
	$("city-name").textContent = profile.city;
	// TODO: This probably needs to show local time in the given location. Just be more clear
	$("forecast-at").textContent = profile.forecast_at ? ` · Updated ${formatTime(profile.forecast_at)}` : "";
	const blocks = profile.adjustments.flatMap((a) => a.blocks);
	const allCool = blocks.length > 0 && !blocks.some((b) => b.warm);
	$("cool-hours").textContent = coolHoursText(blocks, allCool);
	$("pace-list").replaceChildren(...(allCool ? [] : profile.adjustments.map(paceCard)));
	$("profile-form").hidden = true;
	$("paces-view").hidden = false;
	showAlertTime();
	updateAlerts();
}

// load shows the saved profile, or the empty form if there is none.
async function load() {
	const id = savedID.get();
	if (!id) {
		showForm();
		return;
	}
	try {
		const res = await request("GET", `/profiles/${encodeURIComponent(id)}`);
		profile = await res.json();
		showMessage("");
		showPaces();
	} catch (err) {
		if (err.status === 404) {
			forgetProfile("Your saved paces no longer exist. You can add them again.");
			return;
		}
		showMessage(err.message);
	}
}

function forgetProfile(message) {
	unsubscribe(); // the server drops its copy together with the profile
	savedID.clear();
	profile = null;
	showForm();
	showMessage(message);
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

async function unsubscribe() {
	const current = await subscription();
	if (current) await current.unsubscribe();
}

// The alert time is in the person's own time zone, not the city's.
const browserZone = Intl.DateTimeFormat().resolvedOptions().timeZone;

// zoneName turns "America/Chicago" into "Central Time".
function zoneName(zone) {
	const format = new Intl.DateTimeFormat("en-US", { timeZone: zone, timeZoneName: "longGeneric" });
	return format.formatToParts().find((part) => part.type === "timeZoneName").value;
}

function showAlertTime() {
	// Without a time zone, the time is the server's default and nobody chose it.
	$("alert-time").value = profile.timezone ? profile.notify_at : "20:00";
	$("alert-zone").textContent = zoneName(profile.timezone || browserZone);
	updateSaveTime();
}

function updateSaveTime() {
	const time = $("alert-time").value;
	// Compare the names, because Chicago and Menominee are both Central Time.
	const moved = profile.timezone !== "" && zoneName(profile.timezone) !== zoneName(browserZone);
	const saved = time === profile.notify_at && profile.timezone !== "" && !moved;
	$("save-time").disabled = saved;
	$("save-time").textContent = saved ? "Saved" : "Save time";

	// The saved time zone stays until the person saves again, so tell them.
	const action = $("save-time").hidden ? "Turn on alerts to get them" : "Save the time again to get alerts";
	$("zone-note").textContent = `You're in ${zoneName(browserZone)} now. ${action} at ${formatClock(time)} there.`;
	$("zone-note").hidden = !moved || !time;
}

// formatClock turns "20:00" into "8:00 PM".
function formatClock(time) {
	return new Date(`2000-01-01T${time}`).toLocaleTimeString("en-US", { hour: "numeric", minute: "2-digit" });
}

async function saveAlertTime() {
	const body = { notify_at: $("alert-time").value, timezone: browserZone };
	if (!body.notify_at) throw new Error("Pick a time for the alert.");
	await request("PUT", `/profiles/${encodeURIComponent(profile.id)}/notify`, body);
	Object.assign(profile, body);
	showAlertTime();
}

async function updateAlerts() {
	const show = (hint, button, on = false) => {
		if (!profile) return; // deleted in the meantime
		$("alert-time-field").hidden = !button;
		$("save-time").hidden = !on; // turning alerts on saves the time too
		updateSaveTime();
		$("alerts-hint").textContent = hint;
		$("alerts-button").textContent = button;
		$("alerts-button").hidden = !button;
		$("alerts").hidden = false;
	};
	if (!alertsSupported) {
		// Only iPhones and iPads have navigator.standalone. It's false in a normal tab.
		if (window.isSecureContext && navigator.standalone === false) {
			show("To get alerts on this device, tap Share, then Add to Home Screen, and open the page from there.", "");
		}
		return;
	}
	if (await subscription()) {
		show("Alerts are on for this device. The daily alert isn't ready yet, but you can already pick its time.", "Turn off alerts", true);
	} else if (Notification.permission === "denied") {
		show("Notifications are blocked for this page. Allow them in your browser's settings, then reload.", "");
	} else {
		try {
			await request("GET", "/push/key");
		} catch {
			return; // this server doesn't send alerts
		}
		show("You get one test alert right away. Automatic alerts on warm days aren't ready yet.", "Turn on alerts");
	}
}

async function turnOnAlerts() {
	if (!$("alert-time").value) throw new Error("Pick a time for the alert.");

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
		await request("POST", `/profiles/${encodeURIComponent(profile.id)}/push`, created);
	} catch (err) {
		await created.unsubscribe(); // so the page doesn't say alerts are on
		throw err;
	}
	await saveAlertTime();
}

async function turnOffAlerts(current) {
	await request("DELETE", `/profiles/${encodeURIComponent(profile.id)}/push`, { endpoint: current.endpoint });
	await current.unsubscribe();
}

async function toggleAlerts() {
	$("alerts-button").disabled = true;
	showMessage("");
	try {
		const current = await subscription();
		await (current ? turnOffAlerts(current) : turnOnAlerts());
	} catch (err) {
		showMessage(err.message);
	} finally {
		$("alerts-button").disabled = false;
		await updateAlerts();
	}
}

// ---- The form, for a new profile and for editing ----

function showForm() {
	cityID = profile ? profile.city_id : null;
	$("city").value = profile ? profile.city : "";
	hideCities();
	$("pace-inputs").replaceChildren();
	for (const secs of profile ? profile.paces_secs : [null]) addPaceInput(secs);
	$("cancel").hidden = !profile;
	$("paces-view").hidden = true;
	$("profile-form").hidden = false;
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

	const [min, sec] = secs === null ? ["", ""] : formatPace(secs).split(":");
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
		if (query !== $("city").value.trim() || cityID !== null) return;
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
			cityID = city.id;
			$("city").value = button.textContent;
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

// readForm returns what the API expects, or throws an Error for the user.
function readForm() {
	if (cityID === null) throw new Error("Pick a city from the list.");
	const paces = [];
	for (const row of $("pace-inputs").children) {
		const [minutes, seconds] = row.querySelectorAll("input");
		const secs = parsePace(minutes.value.trim(), seconds.value.trim());
		if (secs === null) throw new Error("Fill in minutes and seconds for each pace, such as 8 and 30.");
		if (secs < 180 || secs > 1800) throw new Error("Each pace must be between 3:00 and 30:00 per mile.");
		paces.push(secs);
	}
	return { city_id: cityID, paces_secs: paces };
}

async function save(event) {
	event.preventDefault(); // or the browser reloads the page
	const button = $("profile-form").querySelector("[type=submit]");
	button.disabled = true; // so a double click doesn't make two profiles
	showMessage("");
	try {
		const body = readForm();
		if (profile) {
			await request("PUT", `/profiles/${encodeURIComponent(profile.id)}`, body);
		} else {
			const res = await request("POST", "/profiles", body);
			savedID.set((await res.json()).id);
		}
		await load();
	} catch (err) {
		showMessage(err.message);
	} finally {
		button.disabled = false;
	}
}

async function deleteProfile() {
	if (!confirm("Delete your city and paces?")) return;
	try {
		await request("DELETE", `/profiles/${encodeURIComponent(profile.id)}`);
	} catch (err) {
		if (err.status !== 404) { // 404 means it's already gone
			showMessage(err.message);
			return;
		}
	}
	forgetProfile("");
}

// ---- Start ----

let searchTimer;
$("city").addEventListener("input", () => {
	cityID = null; // the text no longer matches the picked city
	clearTimeout(searchTimer);
	searchTimer = setTimeout(searchCities, 200); // wait for a pause in typing
});
$("add-pace").addEventListener("click", () => addPaceInput(null).focus());
$("profile-form").addEventListener("submit", save);
$("edit").addEventListener("click", () => {
	showMessage("");
	showForm();
});
$("cancel").addEventListener("click", () => {
	showMessage("");
	showPaces();
});
$("delete").addEventListener("click", deleteProfile);
$("alerts-button").addEventListener("click", toggleAlerts);
$("alert-time").addEventListener("input", updateSaveTime);
$("save-time").addEventListener("click", async () => {
	showMessage("");
	try {
		await saveAlertTime();
	} catch (err) {
		showMessage(err.message);
	}
});

// A tab left open overnight would show yesterday's paces, so load them again
// when someone comes back to it, unless they're editing.
document.addEventListener("visibilitychange", () => {
	if (!document.hidden && !$("paces-view").hidden) load();
});

load();
