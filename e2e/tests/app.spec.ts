import { test, expect, type Page } from "@playwright/test";

// 1x1 transparent PNG so ESPN headshot requests never depend on external network in CI.
const TRANSPARENT_PNG = Buffer.from(
	"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=",
	"base64",
);

async function attachStrictGuards(
	page: Page,
	options: { failHeadshots?: boolean; allow404Paths?: string[] } = {},
) {
	const pageErrors: string[] = [];
	const consoleErrors: string[] = [];
	const failedStaticAssets: string[] = [];
	const allow404Paths = new Set(options.allow404Paths || []);

	page.on("pageerror", (err) => {
		pageErrors.push(err.message);
	});
	page.on("console", (msg) => {
		if (msg.type() !== "error") {
			return;
		}
		const text = msg.text();
		if (text.includes("404 (Not Found)")) {
			const locUrl = msg.location()?.url || "";
			if (options.failHeadshots && locUrl.startsWith("https://a.espncdn.com/")) {
				return;
			}
			if (locUrl) {
				try {
					if (allow404Paths.has(new URL(locUrl).pathname)) {
						return;
					}
				} catch {
					// Fall through and record unexpected console error.
				}
			}
		}
		consoleErrors.push(text);
	});
	page.on("response", (res) => {
		const url = new URL(res.url());
		if (url.pathname.startsWith("/static/") && res.status() >= 400) {
			failedStaticAssets.push(`${res.status()} ${url.pathname}`);
		}
	});

	await page.route("https://a.espncdn.com/**", async (route) => {
		if (options.failHeadshots) {
			await route.fulfill({ status: 404, contentType: "text/plain", body: "not found" });
			return;
		}
		await route.fulfill({
			status: 200,
			contentType: "image/png",
			body: TRANSPARENT_PNG,
		});
	});

	return () => {
		expect(pageErrors, "uncaught page errors").toEqual([]);
		expect(consoleErrors, "console errors").toEqual([]);
		expect(failedStaticAssets, "failed /static/* responses").toEqual([]);
	};
}

async function loginWithPasscode(page: Page, passcode = process.env.E2E_PASSCODE || "e2e-league-passcode") {
	await page.goto("/");
	await expect(page.getByText("Enter the league passcode to continue")).toBeVisible();
	await page.locator("#passcode").fill(passcode);
	await page.getByRole("button", { name: "Enter Archive" }).click();
	await expect(page).toHaveURL(/\/app\//);
}

async function clickNavAndWaitSettled(page: Page, label: string, urlPattern: RegExp) {
	const settled = page.evaluate(
		() =>
			new Promise<void>((resolve) => {
				document.addEventListener("htmx:afterSettle", () => resolve(), { once: true });
			}),
	);
	const nav = page.locator("#app-nav");
	if (["Teams", "Players", "Rules"].includes(label)) {
		await nav.locator(".more-trigger").click();
	}
	await nav.getByRole("link", { name: label }).click();
	await settled;
	await expect(page).toHaveURL(urlPattern);
}

test("static assets, CSP headers, healthcheck, and readyz", async ({ page, request }) => {
	const assertClean = await attachStrictGuards(page);

	const health = await request.get("/api/v1/healthcheck");
	expect(health.status()).toBe(200);
	const healthJson = await health.json();
	expect(healthJson.status).toBe("available");

	const readyz = await request.get("/api/v1/readyz");
	expect(readyz.status()).toBe(200);
	const readyJson = await readyz.json();
	expect(readyJson.status).toBe("ready");
	expect(readyJson.checks).toEqual({
		espn_db: "ok",
		sleeper_db: "ok",
	});

	const robots = await request.get("/robots.txt");
	expect(robots.status()).toBe(200);
	expect(await robots.text()).toContain("Disallow: /");

	const unauthedAPI = await request.get("/api/v1/leagues");
	expect(unauthedAPI.status()).toBe(401);
	expect(unauthedAPI.headers()["content-type"]).toContain("application/json");

	for (const asset of [
		"/static/js/app.js",
		"/static/js/htmx.min.js",
		"/static/css/styles.css",
		"/static/fonts/archivo-latin.woff2",
		"/static/fonts/barlow-condensed-700-latin.woff2",
		"/static/fonts/barlow-condensed-800-latin.woff2",
	]) {
		const res = await request.get(asset);
		expect(res.status(), `${asset} must return 200`).toBe(200);
		expect((await res.body()).length, `${asset} must be non-empty`).toBeGreaterThan(0);
	}

	const appJs = await (await request.get("/static/js/app.js")).text();
	expect(appJs).toContain("setActiveStatsTab");
	expect(appJs).toContain("data-draft-pos-pill");
	expect(appJs).toContain("initHomeTimeline");

	const css = await (await request.get("/static/css/styles.css")).text();
	for (const cls of [".enamel-sign", ".underline-tab", ".hscroll-wrap", ".grayscale", ".hidden", ".opacity-20", ".season-node", ".htmx-progress"]) {
		expect(css, `styles.css must contain ${cls}`).toContain(cls);
	}

	const loginRes = await page.goto("/");
	expect(loginRes?.status()).toBe(200);
	expect(loginRes?.headers()["x-robots-tag"]).toBe("noindex, nofollow");
	const csp = loginRes?.headers()["content-security-policy"] || "";
	expect(csp).toContain("script-src 'self'");
	expect(csp).not.toContain("script-src 'self' 'unsafe-inline'");

	assertClean();
});

test("passcode login, wrong passcode alert, deep-link redirect, gated API, and logout", async ({ page }) => {
	await page.goto("/app/drafts");
	await expect(page).toHaveURL(/\/\?next=%2Fapp%2Fdrafts$/);

	await page.locator("#passcode").fill("definitely-wrong-passcode");
	const [wrongResp] = await Promise.all([
		page.waitForResponse((r) => r.url().endsWith("/login") && r.request().method() === "POST"),
		page.getByRole("button", { name: "Enter Archive" }).click(),
	]);
	expect(wrongResp.status()).toBe(401);
	await expect(page.getByRole("alert")).toContainText("Incorrect league passcode.");

	await page.locator("#passcode").fill(process.env.E2E_PASSCODE || "e2e-league-passcode");
	await page.getByRole("button", { name: "Enter Archive" }).click();
	await expect(page).toHaveURL(/\/app\/drafts$/);

	const authedAPI = await page.request.get("/api/v1/leagues");
	expect(authedAPI.status()).toBe(200);
	expect(authedAPI.headers()["content-type"]).toContain("application/json");

	await page.goto("/app/home");
	await expect(page.getByText("Dem Boys Fantasy Football League")).toBeVisible();
	for (const season of ["2020", "2021", "2024", "2025"]) {
		await expect(page.locator("#app-main")).toContainText(season);
	}
	await expect(page.locator("#app-main")).not.toContainText("Side League");

	await page.getByRole("button", { name: "Logout" }).click();
	await expect(page).toHaveURL(/\/$/);

	await page.goto("/app/home");
	await expect(page).toHaveURL(/\/$/);
});

test("stats tabs switch visibility, sync URL, and persist across reload", async ({ page }) => {
	const assertClean = await attachStrictGuards(page);
	await loginWithPasscode(page);

	await clickNavAndWaitSettled(page, "Records", /\/app\/stats$/);
	await expect(page.locator("#stats-tabs")).toBeVisible();
	await expect(page).toHaveTitle(/Records/);

	const ownerTotalsOverflow = await page.locator('section[aria-label="All-time owner totals"] [data-scroll-track]').evaluate((el) => ({
		scrollWidth: el.scrollWidth,
		clientWidth: el.clientWidth,
	}));
	expect(ownerTotalsOverflow.scrollWidth, "All-time owner totals should not overflow on 1280px").toBeLessThanOrEqual(ownerTotalsOverflow.clientWidth);

	const overviewBtn = page.locator('[data-stats-tab-button="overview"]');
	const regularBtn = page.locator('[data-stats-tab-button="regular-season"]');
	const playoffsBtn = page.locator('[data-stats-tab-button="playoffs"]');
	const h2hBtn = page.locator('[data-stats-tab-button="head-to-head"]');

	const overviewPanel = page.locator('[data-stats-tab-panel="overview"]');
	const regularPanel = page.locator('[data-stats-tab-panel="regular-season"]');
	const playoffsPanel = page.locator('[data-stats-tab-panel="playoffs"]');
	const h2hPanel = page.locator('[data-stats-tab-panel="head-to-head"]');

	await expect(overviewPanel).toBeVisible();
	await expect(overviewBtn).toHaveAttribute("aria-selected", "true");
	await expect(regularPanel).toBeHidden();
	await expect(playoffsPanel).toBeHidden();
	await expect(h2hPanel).toBeHidden();

	await regularBtn.click();
	await expect(regularBtn).toHaveAttribute("aria-selected", "true");
	await expect(overviewBtn).toHaveAttribute("aria-selected", "false");
	await expect(page).toHaveURL(/tab=regular-season/);
	await expect(overviewPanel).toBeHidden();
	await expect(regularPanel).toBeVisible();

	await playoffsBtn.click();
	await expect(playoffsBtn).toHaveAttribute("aria-selected", "true");
	await expect(regularBtn).toHaveAttribute("aria-selected", "false");
	await expect(page).toHaveURL(/tab=playoffs/);
	await expect(regularPanel).toBeHidden();
	await expect(playoffsPanel).toBeVisible();

	await h2hBtn.click();
	await expect(h2hBtn).toHaveAttribute("aria-selected", "true");
	await expect(playoffsBtn).toHaveAttribute("aria-selected", "false");
	await expect(page).toHaveURL(/tab=head-to-head/);
	await expect(playoffsPanel).toBeHidden();
	await expect(h2hPanel).toBeVisible();

	// Reload keeps selected tab from ?tab= URL parameter.
	await page.reload();
	await expect(page.locator("#stats-tabs")).toBeVisible();
	await expect(h2hBtn).toHaveAttribute("aria-selected", "true");
	await expect(h2hPanel).toBeVisible();
	await expect(overviewBtn).toHaveAttribute("aria-selected", "false");

	await overviewBtn.click();
	await expect(overviewBtn).toHaveAttribute("aria-selected", "true");
	await expect(page).toHaveURL(/tab=overview/);
	await expect(overviewPanel).toBeVisible();

	await h2hBtn.click();
	const firstOwnerLink = page.locator('[data-stats-tab-panel="head-to-head"] a[href^="/app/stats/owners/"]').first();
	await firstOwnerLink.click();
	await expect(page).toHaveURL(/\/app\/stats\/owners\//);
	await expect(page.locator("#app-main")).toContainText("Owner career profile");

	await page.goto("/app/stats/owners/Alex%20Carter");
	await expect(page.locator("#app-main")).toContainText("Co-owned w/");
	await expect(page.locator("#app-main")).toContainText("Drew Foster");
	await expect(page.locator(".kpi-cell", { hasText: "Titles" }).locator(".kpi-value")).toHaveText("1");

	assertClean();
});

test("draftboard search, position pills, hide toggle, reset, headshot fallback, and player cross-link", async ({ page }) => {
	const assertClean = await attachStrictGuards(page, { failHeadshots: true });
	await loginWithPasscode(page);

	await clickNavAndWaitSettled(page, "Drafts", /\/app\/drafts$/);

	await page.locator("#drafts-league-select").selectOption("sleeper:3");
	await expect(page.locator("[data-draft-match-count]")).toContainText("All 6 picks");
	await expect(page).toHaveURL(/\/app\/drafts\?id=sleeper%3A3/);
	await expect(page.locator("[style]")).toHaveCount(0);

	// Capture-phase error listener removes broken headshots without throwing console/page errors.
	await expect.poll(async () => page.locator('img[data-fallback-hide="true"]').count()).toBe(0);

	await page.locator('[data-draft-pos-pill="QB"]').click();
	await expect(page.locator("[data-draft-match-count]")).toContainText("1 of 6 picks");

	const drakeCard = page.locator('[data-draft-card][data-search*="drake maye"]');
	const chaseBrownCard = page.locator('[data-draft-card][data-search*="chase brown"]');
	await expect(drakeCard).not.toHaveClass(/opacity-20/);
	await expect(chaseBrownCard).toHaveClass(/opacity-20/);

	await page.locator("[data-draft-hide-toggle]").click();
	await expect(chaseBrownCard).toBeHidden();
	await expect(drakeCard).toBeVisible();

	await page.locator("[data-draft-reset]").click();
	await expect(page.locator("[data-draft-match-count]")).toContainText("All 6 picks");
	await expect(chaseBrownCard).toBeVisible();

	await page.locator("[data-draft-search]").fill("Ja'Marr");
	await expect(page.locator("[data-draft-match-count]")).toContainText("1 of 6 picks");

	await page.locator('[data-draft-card][data-search*="ja\'marr"]').getByRole("link", { name: "Ja'Marr Chase" }).click();
	await expect(page).toHaveURL(/\/app\/players\?player=espn%3A4362628/);
	await expect(page.locator("#app-main")).toContainText("Player Career");
	await expect(page.locator("#app-main")).toContainText("Ja'Marr Chase");
	await expect(page.locator("#app-main")).toContainText("Draft History");

	assertClean();
});

test("teams expandable season rosters for ESPN and Sleeper", async ({ page }) => {
	const assertClean = await attachStrictGuards(page);
	await loginWithPasscode(page);

	await clickNavAndWaitSettled(page, "Teams", /\/app\/teams$/);

	await page.getByRole("button", { name: "Roster" }).first().click();
	const espnRoster = page.locator("[data-roster-slot]").first();
	await expect(espnRoster).toContainText("End-of-Season Roster");
	await expect(espnRoster).toContainText("Starters");
	await expect(espnRoster).toContainText("Bench");
	await expect(espnRoster).toContainText("Drake Maye");
	await expect(espnRoster).toContainText("Rams D/ST");
	await espnRoster.getByRole("button", { name: "Hide" }).click();
	await expect(espnRoster).toBeEmpty();

	await page.locator("#league-select").selectOption("sleeper:3");
	await expect(page.locator("#teams-dashboard")).toContainText("Archive Dynasty");
	await expect(page).toHaveURL(/\/app\/teams\?id=sleeper%3A3/);

	await page.getByRole("button", { name: "Roster" }).first().click();
	const sleeperRoster = page.locator("[data-roster-slot]").first();
	await expect(sleeperRoster).toContainText("End-of-Season Roster");
	await expect(sleeperRoster).toContainText("Drake Maye");
	await expect(sleeperRoster).toContainText("Ja'Marr Chase");
	await expect(sleeperRoster).toContainText("Parker Washington");
	await expect(sleeperRoster).not.toContainText("drakemaye");
	await sleeperRoster.getByRole("button", { name: "Hide" }).click();
	await expect(sleeperRoster).toBeEmpty();

	assertClean();
});

test("matchups week tabs, lineups drawer, and Sleeper playoff bracket", async ({ page }) => {
	const assertClean = await attachStrictGuards(page);
	await loginWithPasscode(page);

	await page.goto("/app/matchups?id=sleeper%3A3");
	await expect(page.locator("#matchups-week-tabs")).toBeVisible();

	await page.locator('#matchups-week-tabs [data-week-label="Week 17"]').click();
	await expect(page.locator("#matchups-active-week-label")).toHaveText("Week 17");
	await expect(page).toHaveURL(/week=17/);

	const tabRequests: string[] = [];
	const onTabRequest = (req: { url: () => string }) => {
		if (req.url().includes("/app/fragments/matchups-")) {
			tabRequests.push(req.url());
		}
	};
	page.on("request", onTabRequest);
	const week17Tab = page.locator('#matchups-week-tabs [data-week-label="Week 17"]');
	await week17Tab.focus();
	await page.keyboard.press("ArrowRight");
	const bracketTab = page.locator('#matchups-week-tabs [data-week-label="Playoff Bracket"]');
	await expect(bracketTab).toBeFocused();
	await page.waitForTimeout(150);
	expect(tabRequests, "ArrowRight on network-backed week tabs must not fire HTMX request").toEqual([]);
	page.off("request", onTabRequest);

	const bracketResp = page.waitForResponse((res) => res.url().includes("/app/fragments/matchups-bracket") && res.status() === 200);
	await page.keyboard.press("Enter");
	await bracketResp;
	await expect(page.locator("#matchups-active-week-label")).toHaveText("Playoff Bracket");
	await expect(page).toHaveURL(/view=bracket/);
	await expect(page.locator("#week-table-container [style]")).toHaveCount(0);
	await expect(page.locator("#week-table-container")).toContainText("Toilet Bowl (Losers Bracket)");
	await expect(page.locator("#week-table-container")).toContainText("Toilet Bowl (Last Place)");

	await page.locator('#matchups-week-tabs [data-week-label="Week 17"]').click();
	await expect(page.locator("#matchups-active-week-label")).toHaveText("Week 17");
	await expect(page).toHaveURL(/week=17/);

	await page.getByRole("button", { name: "Lineups" }).first().click();
	const lineupSlot = page.locator("[data-lineup-slot]").first();
	await expect(lineupSlot).toContainText("Week 17 Lineups");
	await expect(lineupSlot).toContainText("Drake Maye");
	await expect(lineupSlot).toContainText("Ja'Marr Chase");
	for (const scoreText of ["42.54", "36.40", "68.20", "11.00", "158.14", "14.80", "Starters Total", "Bench Total"]) {
		await expect(lineupSlot).toContainText(scoreText);
	}
	await lineupSlot.getByRole("button", { name: "Hide" }).click();
	await expect(lineupSlot).toBeEmpty();

	assertClean();
});

test("players live search, owner diagnostics, and styled HTML 404", async ({ page }) => {
	const assertClean = await attachStrictGuards(page, { allow404Paths: ["/app/does-not-exist"] });
	await loginWithPasscode(page);

	await clickNavAndWaitSettled(page, "Players", /\/app\/players$/);
	await expect(page).toHaveTitle(/Players/);
	await expect(page.locator("#players-clear-link")).toBeHidden();

	const posFilterResp = page.waitForResponse(
		(res) => res.url().includes("/app/fragments/players-results") && res.url().includes("pos=WR") && res.status() === 200,
	);
	await page.locator("#players-pos-select").selectOption("WR");
	await posFilterResp;
	await expect(page.locator("#players-clear-link")).toBeVisible();

	const searchFilterResp = page.waitForResponse(
		(res) => res.url().includes("/app/fragments/players-results") && res.url().includes("q=Chase") && res.status() === 200,
	);
	await page.locator("#players-search-input").fill("Chase");
	await searchFilterResp;
	await expect(page.locator("#players-results")).toContainText("Ja'Marr Chase");
	await expect(page).toHaveURL(/pos=WR/);
	await expect(page).toHaveURL(/q=Chase/);

	await page.locator("#players-results").getByRole("link", { name: "Ja'Marr Chase" }).click();
	await expect(page.locator("#players-results")).toContainText("Player Career");
	await expect(page).toHaveURL(/player=espn%3A4362628/);

	const keepCardResp = page.waitForResponse(
		(res) => res.url().includes("/app/fragments/players-results") && res.url().includes("pos=WR") && res.url().includes("player=espn%3A4362628") && res.status() === 200,
	);
	await page.locator("#players-search-input").fill("Ja'Marr");
	await keepCardResp;
	await expect(page.locator("#players-results")).toContainText("Player Career");
	await expect(page).toHaveURL(/player=espn%3A4362628/);

	await page.goto("/app/diagnostics/sleeper");
	await expect(page.locator("#app-main")).toContainText("Side League");
	await expect(page.locator("#app-main")).toContainText("Background Sync Status");
	await expect(page.locator("#app-main")).toContainText("Background Sync Disabled");
	await expect(page.locator("#app-main")).toContainText("No background sync runs recorded yet.");
	await expect(page.locator("#app-main form")).toHaveCount(0);
	await expect(page.locator("#app-main")).toContainText("Owner Identity Diagnostics");
	await expect(page.locator("#app-main")).not.toContainText("SideOne");

	const missingRes = await page.goto("/app/does-not-exist");
	expect(missingRes?.status()).toBe(404);
	await expect(page.locator("#app-main")).toContainText("HTTP 404");
	await expect(page.getByRole("link", { name: "Back to Home" })).toBeVisible();

	assertClean();
});

test("home timeline switches season box score via clicks, steppers, keyboard, URL param, and HTMX nav", async ({ page }) => {
	const assertClean = await attachStrictGuards(page);
	await loginWithPasscode(page);

	await page.goto("/app/home");
	await expect(page.locator("[data-home-subway-map]")).toBeVisible();
	await expect(page.locator("#app-main")).toContainText("Championship Final");
	await expect(page.locator("#app-main")).toContainText("All-Time Championships");
	await expect(page.locator("#app-main")).not.toContainText("ESPN DELETED");
	await expect(page.locator("#app-main")).not.toContainText("Draft time unavailable");
	await expect(page.locator('[data-season-panel="2025"]')).toBeVisible();
	await expect(page.locator('[data-season-panel="2025"]')).toContainText("158.14");
	await expect(page.locator('[data-season-panel="2025"]')).toContainText("154.62");
	await expect(page.locator('[data-season-panel="2025"]')).toContainText("3.52 pts");
	await expect(page.locator('[data-season-panel="2025"]')).toContainText("Gray Ghosts");
	await expect(page.locator('[data-season-panel="2020"]')).toBeHidden();

	await page.locator('[data-season-panel="2025"]').getByRole("button", { name: /Lineups/i }).click();
	const homeLineupSlot = page.locator('[data-season-panel="2025"] [data-lineup-slot]');
	await expect(homeLineupSlot).toContainText("Week 17 Lineups");
	await expect(homeLineupSlot).toContainText("Drake Maye");
	await expect(homeLineupSlot).toContainText("42.54");
	await expect(homeLineupSlot).toContainText("Starters Total");
	await expect(homeLineupSlot).toContainText("158.14");
	await homeLineupSlot.getByRole("button", { name: "Hide" }).click();
	await expect(homeLineupSlot).toBeEmpty();

	await page.locator('[data-season-stop="2020"] .season-hit').click();
	await expect(page.locator('[data-season-stop="2020"]')).toHaveAttribute("data-selected", "true");
	await expect(page.locator('[data-season-stop="2020"]')).toHaveAttribute("aria-checked", "true");
	await expect(page.locator('[data-season-panel="2020"]')).toBeVisible();
	await expect(page.locator('[data-season-panel="2020"]')).toContainText("148.50");
	await expect(page.locator('[data-season-panel="2020"]')).toContainText("No bracket archived from ESPN");
	await expect(page).toHaveURL(/season=2020/);

	await page.locator('[data-step="next"]').click();
	await expect(page.locator('[data-season-stop="2021"]')).toHaveAttribute("data-selected", "true");
	await expect(page.locator('[data-season-panel="2021"]')).toBeVisible();
	await expect(page.locator('[data-season-panel="2021"]')).toContainText("156.00");

	const stop2021 = page.locator('[data-season-stop="2021"]');
	await stop2021.focus();
	await page.keyboard.press("ArrowRight");
	await expect(page.locator('[data-season-panel="2024"]')).toBeVisible();
	await expect(page.locator('[data-season-stop="2024"]')).toHaveAttribute("data-selected", "true");

	await page.locator('[data-season-panel="2024"] a[href^="/app/stats/owners/"]').first().click();
	await expect(page).toHaveURL(/\/app\/stats\/owners\//);
	await expect(page.locator("#app-main")).toContainText("Owner career profile");

	await clickNavAndWaitSettled(page, "Dem Boys Archive", /\/app\/home$/);
	await expect(page.locator("[data-home-subway-map]")).toBeVisible();
	await expect(page.locator('[data-season-panel="2025"]')).toBeVisible();
	await expect(page.locator('[data-season-stop="2025"]')).toHaveAttribute("data-selected", "true");

	await page.goto("/app/home?season=1999");
	await expect(page.locator("[data-season-notice]")).toBeVisible();
	await expect(page.locator("[data-season-notice]")).toContainText("1999");
	await expect(page).toHaveURL(/season=1999/);
	await page.locator("[data-notice-reset]").click();
	await expect(page.locator("[data-season-notice]")).toBeHidden();
	await expect(page).toHaveURL(/season=2025/);

	assertClean();
});

test("mobile 390px has zero document overflow across routes and keeps Lineups/Roster visible", async ({ page }) => {
	await page.setViewportSize({ width: 390, height: 844 });
	const assertClean = await attachStrictGuards(page, { allow404Paths: ["/app/does-not-exist"] });
	await loginWithPasscode(page);

	for (const route of [
		"/app/home",
		"/app/leagues",
		"/app/drafts?id=sleeper%3A3",
		"/app/matchups?id=sleeper%3A3&week=17",
		"/app/matchups?id=sleeper%3A3&view=bracket",
		"/app/stats",
		"/app/stats?tab=head-to-head",
		"/app/teams?id=sleeper%3A3",
		"/app/players",
		"/app/rules",
		"/app/diagnostics/sleeper",
	]) {
		await page.goto(route);
		const overflow = await page.evaluate(() => ({
			scrollWidth: document.documentElement.scrollWidth,
			clientWidth: document.documentElement.clientWidth,
		}));
		expect(overflow.scrollWidth, `${route} mobile scrollWidth`).toBeLessThanOrEqual(overflow.clientWidth);
	}

	await page.goto("/app/leagues");
	const firstChamp = page.locator(".leagues-cell-champion").first();
	const firstChampBox = await firstChamp.boundingBox();
	expect(firstChampBox, "Seasons champion visible on 390px").not.toBeNull();
	expect((firstChampBox?.x ?? 999) + (firstChampBox?.width ?? 999)).toBeLessThanOrEqual(390);
	const firstLeagueRow = await page.locator(".leagues-table tbody tr").first().boundingBox();
	expect(firstLeagueRow?.height ?? 999, "Seasons mobile row stays compact").toBeLessThan(200);

	await page.goto("/app/matchups?id=sleeper%3A3&week=17");
	const lineupsBox = await page.getByRole("button", { name: /Lineups/i }).first().boundingBox();
	expect(lineupsBox, "Lineups button visible on mobile").not.toBeNull();
	expect((lineupsBox?.x ?? 999) + (lineupsBox?.width ?? 999)).toBeLessThanOrEqual(390);
	await expect.poll(async () => {
		const box = await page.locator('#matchups-week-tabs [aria-selected="true"]').boundingBox();
		return !!box && box.x >= 0 && box.x + box.width <= 390;
	}, { message: "Active week tab visible on mobile" }).toBe(true);

	await page.goto("/app/matchups?id=sleeper%3A3&view=bracket");
	await expect.poll(async () => {
		const box = await page.locator('#matchups-week-tabs [aria-selected="true"]').boundingBox();
		return !!box && box.x >= 0 && box.x + box.width <= 390;
	}, { message: "Active bracket tab visible on mobile" }).toBe(true);

	await page.goto("/app/teams?id=sleeper%3A3");
	const rosterBox = await page.getByRole("button", { name: /Roster/i }).first().boundingBox();
	expect(rosterBox, "Roster button visible on mobile").not.toBeNull();
	expect((rosterBox?.x ?? 999) + (rosterBox?.width ?? 999)).toBeLessThanOrEqual(390);
	const paBox = await page.locator(".standings-cell-pa").first().boundingBox();
	expect(paBox, "PA visible on mobile Teams").not.toBeNull();
	expect((paBox?.x ?? 999) + (paBox?.width ?? 999)).toBeLessThanOrEqual(390);

	await page.goto("/app/stats?tab=head-to-head");
	const stickyBox = await page.locator('[data-stats-tab-panel="head-to-head"] th.sticky-col').first().boundingBox();
	expect(stickyBox, "H2H sticky col present").not.toBeNull();
	expect(stickyBox?.width ?? 0, "H2H sticky col does not collapse vertically on mobile").toBeGreaterThanOrEqual(90);
	expect(stickyBox?.width ?? 999, "H2H sticky col stays narrow on mobile").toBeLessThanOrEqual(135);

	await page.locator('[data-stats-tab-panel="head-to-head"] a[href^="/app/stats/owners/"]').first().click();
	await expect(page.locator("#app-main")).toContainText("Owner career profile");
	const finishBox = await page.locator(".owner-season-cell-finish").first().boundingBox();
	expect(finishBox, "Owner Profile Finish visible on mobile").not.toBeNull();
	expect((finishBox?.x ?? 999) + (finishBox?.width ?? 999)).toBeLessThanOrEqual(390);
	await expect(page.locator(".owner-season-cell-season").first()).toContainText(/ESPN|Sleeper/);
	await expect(page.locator(".owner-seasons-table").locator("xpath=ancestor::div[@data-scroll-wrap][1]")).toHaveAttribute("data-can-scroll", "false");

	assertClean();
});
