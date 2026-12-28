"use strict";

// The service worker. The browser runs this file on its own when an alert
// arrives, even if the page is closed.

self.addEventListener("push", (event) => {
	const message = event.data.json(); // push.Message in Go
	event.waitUntil(self.registration.showNotification(message.title, {
		body: message.body,
		icon: "/icon-192.png",
		tag: "heat", // a new alert replaces the old one
		renotify: true, // but still makes a sound
	}));
});

self.addEventListener("notificationclick", (event) => {
	event.notification.close();
	event.waitUntil(openPage());
});

// openPage goes to the page if it's already open, or else opens it.
async function openPage() {
	const pages = await self.clients.matchAll({ type: "window" });
	if (pages.length > 0) return pages[0].focus();
	return self.clients.openWindow("/");
}
