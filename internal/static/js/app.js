(function () {
	"use strict";

	var currentHomeSeason = "";
	var homeResizeTimer = null;
	var pointerDownInMenu = false;
	var globalsBound = false;
	var inFlightHTMX = 0;
	var pendingMatchupsTab = null;
	var drawerOpenSeq = 0;

	function announceLiveRegion(text) {
		if (!text) {
			return;
		}
		var routeLive = document.getElementById("route-live-region");
		if (routeLive) {
			routeLive.textContent = text;
		}
	}

	function revealTabInScroller(tab) {
		if (!tab) {
			return;
		}
		var scroller = tab.closest("[data-scroll-track]");
		if (!scroller) {
			return;
		}
		var maxScroll = scroller.scrollWidth - scroller.clientWidth;
		if (maxScroll <= 0) {
			return;
		}
		if (tab.classList.contains("is-pinned-end")) {
			scroller.scrollLeft = maxScroll;
			updateScrollFades(scroller);
			return;
		}
		var pinned = scroller.querySelector(".underline-tab.is-pinned-end");
		var pinnedWidth = pinned ? pinned.getBoundingClientRect().width : 0;
		var availableWidth = Math.max(80, scroller.clientWidth - pinnedWidth);
		var sRect = scroller.getBoundingClientRect();
		var tRect = tab.getBoundingClientRect();
		var targetLeft = (tRect.left - sRect.left) + (tRect.width / 2) + scroller.scrollLeft - (availableWidth / 2);
		scroller.scrollLeft = Math.max(0, Math.min(maxScroll, targetLeft));
		updateScrollFades(scroller);
	}

	function revealActiveTabs(scope) {
		var container = scope && scope.querySelectorAll ? scope : document;
		if (container.matches && container.matches('[role="tab"][aria-selected="true"]')) {
			revealTabInScroller(container);
		}
		container.querySelectorAll('[role="tablist"] [role="tab"][aria-selected="true"]').forEach(revealTabInScroller);
	}

	function syncPlayersClearLink() {
		var clearLink = document.getElementById("players-clear-link");
		if (!clearLink) {
			return;
		}
		var searchInput = document.getElementById("players-search-input");
		var posSelect = document.getElementById("players-pos-select");
		var hasFilter = !!((searchInput && searchInput.value.trim() !== "") || (posSelect && posSelect.value !== ""));
		clearLink.classList.toggle("hidden", !hasFilter);
	}

	function syncDocumentTitle(scope) {
		var main = scope && scope.id === "app-main" ? scope : document.getElementById("app-main");
		if (!main) {
			return "";
		}
		var h1 = main.querySelector("h1");
		var heading = h1 ? h1.textContent.replace(/\s+/g, " ").trim() : "";
		document.title = heading ? (heading + " · Dem Boys Archive") : "Dem Boys Archive";
		return heading;
	}

	function findMatchupsTabFromURL() {
		var tabs = document.getElementById("matchups-week-tabs");
		if (!tabs) {
			return null;
		}
		try {
			var params = new URLSearchParams(window.location.search);
			if (params.get("view") === "bracket") {
				return document.getElementById("matchups-tab-bracket");
			}
			var week = params.get("week");
			if (week) {
				return document.getElementById("matchups-tab-week-" + week);
			}
		} catch (e) {
			// Ignore malformed URLs.
		}
		return null;
	}

	function commitMatchupsWeekTab(weekButton) {
		if (!weekButton) {
			return;
		}
		var tabs = weekButton.closest("#matchups-week-tabs");
		if (!tabs) {
			return;
		}
		if (tabs.getAttribute("role") !== "tablist") {
			tabs.setAttribute("role", "tablist");
			tabs.setAttribute("aria-label", "Matchup weeks");
			tabs.setAttribute("aria-describedby", "matchups-tabs-hint");
			tabs.querySelectorAll("[data-matchups-week-tab]").forEach(function (tab) {
				tab.setAttribute("role", "tab");
				tab.setAttribute("aria-controls", "week-table-container");
			});
			var hint = document.getElementById("matchups-tabs-hint");
			if (hint) {
				hint.textContent = "Use left and right arrow keys to browse weeks, then press Enter to load the selected week.";
			}
		}
		tabs.querySelectorAll("[data-matchups-week-tab]").forEach(function (tab) {
			var isActive = tab === weekButton;
			tab.setAttribute("aria-selected", isActive ? "true" : "false");
			tab.setAttribute("tabindex", isActive ? "0" : "-1");
		});
		var label = document.getElementById("matchups-active-week-label");
		if (label && weekButton.dataset.weekLabel) {
			label.textContent = weekButton.dataset.weekLabel;
		}
		var meta = document.getElementById("matchups-active-meta");
		if (meta && weekButton.dataset.weekMeta) {
			meta.textContent = weekButton.dataset.weekMeta;
		}
		var panel = document.getElementById("week-table-container");
		if (panel && weekButton.id) {
			panel.setAttribute("role", "tabpanel");
			panel.setAttribute("tabindex", "0");
			panel.setAttribute("aria-labelledby", weekButton.id);
		}
		revealActiveTabs(tabs);
		if (weekButton.dataset.weekLabel) {
			announceLiveRegion("Showing " + weekButton.dataset.weekLabel);
		}
	}

	function syncCommittedSelects(scope) {
		var container = scope && scope.querySelectorAll ? scope : document;
		container.querySelectorAll("select[data-committed-value]").forEach(function (sel) {
			sel.dataset.committedValue = sel.value;
		});
	}

	function setActiveStatsTab(root, tabName, opts) {
		if (!root) {
			return;
		}
		opts = opts || {};
		var buttons = root.querySelectorAll("[data-stats-tab-button]");
		var panels = root.querySelectorAll("[data-stats-tab-panel]");
		var valid = false;
		buttons.forEach(function (button) {
			if (button.dataset.statsTabButton === tabName) {
				valid = true;
			}
		});
		if (!valid) {
			tabName = root.dataset.defaultTab || "overview";
		}

		buttons.forEach(function (button) {
			var isActive = button.dataset.statsTabButton === tabName;
			button.setAttribute("aria-selected", isActive ? "true" : "false");
			button.setAttribute("tabindex", isActive ? "0" : "-1");
		});

		var activePanel = null;
		panels.forEach(function (panel) {
			var isMatch = panel.dataset.statsTabPanel === tabName;
			panel.classList.toggle("hidden", !isMatch);
			if (isMatch) {
				activePanel = panel;
			}
		});

		if (opts.syncURL) {
			var invalidNotice = root.querySelector("[data-stats-invalid-tab]");
			if (invalidNotice) {
				invalidNotice.textContent = "";
				invalidNotice.classList.add("hidden");
			}
			try {
				var url = new URL(window.location.href);
				if (url.searchParams.get("tab") !== tabName) {
					url.searchParams.set("tab", tabName);
					if (opts.push) {
						window.history.pushState({ tab: tabName }, "", url.toString());
					} else {
						window.history.replaceState({ tab: tabName }, "", url.toString());
					}
				}
			} catch (e) {
				// Ignore history API failures.
			}
		}

		if (activePanel) {
			requestAnimationFrame(function () {
				initScrollWraps(activePanel);
				revealActiveTabs(root);
			});
		}
	}

	function readStatsTabInfoFromURL(root) {
		try {
			var params = new URLSearchParams(window.location.search);
			var raw = params.get("tab");
			if (raw) {
				var buttons = root.querySelectorAll("[data-stats-tab-button]");
				for (var i = 0; i < buttons.length; i++) {
					if (buttons[i].dataset.statsTabButton === raw) {
						return { tab: raw, invalid: null };
					}
				}
				return { tab: root.dataset.defaultTab || "overview", invalid: raw };
			}
		} catch (e) {
			// Ignore malformed URLs.
		}
		return { tab: root.dataset.defaultTab || "overview", invalid: null };
	}

	function readStatsTabFromURL(root) {
		return readStatsTabInfoFromURL(root).tab;
	}

	function renderStatsInvalidTabNotice(root, invalidValue) {
		var notice = root.querySelector("[data-stats-invalid-tab]");
		if (!notice) {
			return;
		}
		if (!invalidValue) {
			notice.textContent = "";
			notice.classList.add("hidden");
			return;
		}
		notice.textContent = 'Unknown tab "' + invalidValue + '" — showing Overview instead.';
		notice.classList.remove("hidden");
	}

	function syncCompareFormOptions(form) {
		if (!form) {
			return;
		}
		var selectA = form.querySelector('select[name="a"]');
		var selectB = form.querySelector('select[name="b"]');
		if (!selectA || !selectB) {
			return;
		}
		var valA = selectA.value;
		var valB = selectB.value;
		Array.prototype.forEach.call(selectA.options, function (opt) {
			opt.disabled = opt.value === valB && valB !== "";
		});
		Array.prototype.forEach.call(selectB.options, function (opt) {
			opt.disabled = opt.value === valA && valA !== "";
		});
	}

	function initCompareForms(scope) {
		var container = scope && scope.querySelectorAll ? scope : document;
		var forms = container.querySelectorAll("[data-compare-form]");
		forms.forEach(function (form) {
			syncCompareFormOptions(form);
			if (form.dataset.compareBound === "true") {
				return;
			}
			form.dataset.compareBound = "true";
			form.addEventListener("change", function () {
				syncCompareFormOptions(form);
			});
			form.addEventListener("submit", function (event) {
				var selectA = form.querySelector('select[name="a"]');
				var selectB = form.querySelector('select[name="b"]');
				if (selectA && selectB && selectA.value === selectB.value) {
					event.preventDefault();
					selectB.setAttribute("aria-invalid", "true");
				} else if (selectB) {
					selectB.removeAttribute("aria-invalid");
				}
			});
		});
	}

	function initStatsTabs(scope) {
		var container = scope && scope.querySelector ? scope : document;
		var root = container.id === "stats-tabs" ? container : container.querySelector("#stats-tabs");
		if (!root) {
			return;
		}
		var info = readStatsTabInfoFromURL(root);
		setActiveStatsTab(root, info.tab, { syncURL: false });
		renderStatsInvalidTabNotice(root, info.invalid);
	}

	function sortChartRows(group, key) {
		var attr = "sortLuck";
		if (key === "allplay") {
			attr = "sortAllplay";
		} else if (key === "avg") {
			attr = "sortAvg";
		}
		var containers = group.querySelectorAll("[data-chart-rows]");
		containers.forEach(function (list) {
			var rows = Array.prototype.slice.call(list.querySelectorAll("[data-chart-row]"));
			rows.sort(function (a, b) {
				var va = parseFloat(a.dataset[attr] || "0");
				var vb = parseFloat(b.dataset[attr] || "0");
				if (vb !== va) {
					return vb - va;
				}
				var oa = a.dataset.owner || "";
				var ob = b.dataset.owner || "";
				return oa.localeCompare(ob);
			});
			rows.forEach(function (row) {
				list.appendChild(row);
			});
		});
	}

	function initLuckChartSort(scope) {
		var container = scope && scope.querySelectorAll ? scope : document;
		var groups = container.querySelectorAll("[data-luck-charts-group]");
		groups.forEach(function (group) {
			if (group.dataset.luckSortBound === "true") {
				return;
			}
			group.dataset.luckSortBound = "true";
			var buttons = group.querySelectorAll("[data-luck-sort-btn]");
			buttons.forEach(function (btn) {
				btn.addEventListener("click", function () {
					var key = btn.dataset.luckSortBtn || "luck";
					buttons.forEach(function (b) {
						b.setAttribute("aria-pressed", b === btn ? "true" : "false");
					});
					sortChartRows(group, key);
				});
			});
		});
	}

	function initSortableTables(scope) {
		var container = scope && scope.querySelectorAll ? scope : document;
		var tables = container.querySelectorAll("[data-sortable-table]");
		tables.forEach(function (table) {
			if (table.dataset.sortBound === "true") {
				return;
			}
			table.dataset.sortBound = "true";
			var tbody = table.querySelector("tbody");
			if (!tbody) {
				return;
			}
			var buttons = table.querySelectorAll("thead [data-sort-col]");
			buttons.forEach(function (btn) {
				btn.addEventListener("click", function () {
					var colIdx = parseInt(btn.dataset.sortCol || "0", 10);
					var sortType = btn.dataset.sortType || "text";
					var th = btn.closest("th");
					var current = th ? th.getAttribute("aria-sort") : "none";
					var nextDir;
					if (current === "descending") {
						nextDir = "ascending";
					} else if (current === "ascending") {
						nextDir = "descending";
					} else {
						nextDir = sortType === "num" ? "descending" : "ascending";
					}
					table.querySelectorAll("thead th[aria-sort]").forEach(function (header) {
						header.setAttribute("aria-sort", header === th ? nextDir : "none");
					});
					var rows = Array.prototype.slice.call(tbody.querySelectorAll("tr"));
					var mult = nextDir === "ascending" ? 1 : -1;
					rows.sort(function (a, b) {
						var ca = a.children[colIdx];
						var cb = b.children[colIdx];
						var va = ca ? (ca.dataset.sortVal || ca.textContent || "").trim() : "";
						var vb = cb ? (cb.dataset.sortVal || cb.textContent || "").trim() : "";
						if (sortType === "num") {
							var na = parseFloat(va);
							var nb = parseFloat(vb);
							if (isNaN(na)) { na = -Infinity; }
							if (isNaN(nb)) { nb = -Infinity; }
							if (na !== nb) {
								return (na - nb) * mult;
							}
						} else {
							var cmp = va.localeCompare(vb);
							if (cmp !== 0) {
								return cmp * mult;
							}
						}
						var oa = a.children[1] ? (a.children[1].textContent || "").trim() : "";
						var ob = b.children[1] ? (b.children[1].textContent || "").trim() : "";
						return oa.localeCompare(ob);
					});
					rows.forEach(function (row, idx) {
						tbody.appendChild(row);
						if (row.children[0]) {
							row.children[0].textContent = String(idx + 1);
						}
					});
				});
			});
		});
	}

	function setPillState(button, active) {
		if (!button) {
			return;
		}
		button.setAttribute("aria-pressed", active ? "true" : "false");
	}

	function applyDraftFilters(root) {
		if (!root) {
			return;
		}
		var activePill = root.querySelector('[data-draft-pos-pill][aria-pressed="true"]');
		var activePos = activePill ? activePill.dataset.draftPosPill : "ALL";
		var keeperPill = root.querySelector("[data-draft-keeper-pill]");
		var keeperOnly = !!(keeperPill && keeperPill.getAttribute("aria-pressed") === "true");
		var hideToggle = root.querySelector("[data-draft-hide-toggle]");
		var hideNonMatching = !!(hideToggle && hideToggle.getAttribute("aria-pressed") === "true");
		var searchInput = root.querySelector("[data-draft-search]");
		var query = searchInput ? searchInput.value.trim().toLowerCase() : "";
		var tokens = query ? query.split(/\s+/).filter(Boolean) : [];
		var filterActive = activePos !== "ALL" || keeperOnly || tokens.length > 0;

		var cards = root.querySelectorAll("[data-draft-card]");
		var matched = 0;

		cards.forEach(function (card) {
			var posMatch = activePos === "ALL" || card.dataset.position === activePos;
			var keeperMatch = !keeperOnly || card.dataset.keeper === "true";
			var haystack = card.dataset.search || "";
			var textMatch = tokens.every(function (token) {
				return haystack.indexOf(token) !== -1;
			});
			var isMatch = posMatch && keeperMatch && textMatch;
			if (isMatch) {
				matched += 1;
			}

			if (!filterActive || isMatch) {
				card.classList.remove("opacity-20", "grayscale", "hidden");
			} else if (hideNonMatching) {
				card.classList.remove("opacity-20", "grayscale");
				card.classList.add("hidden");
			} else {
				card.classList.remove("hidden");
				card.classList.add("opacity-20", "grayscale");
			}
		});

		root.querySelectorAll("[data-draft-empty-slot]").forEach(function (slot) {
			slot.classList.toggle("hidden", filterActive && hideNonMatching);
		});

		root.querySelectorAll("[data-draft-round]").forEach(function (roundEl) {
			if (!filterActive || !hideNonMatching) {
				roundEl.classList.remove("hidden");
				return;
			}
			var visibleCards = roundEl.querySelectorAll("[data-draft-card]:not(.hidden)").length;
			roundEl.classList.toggle("hidden", visibleCards === 0);
		});

		var countEl = root.querySelector("[data-draft-match-count]");
		if (countEl) {
			countEl.textContent = filterActive ? (matched + " of " + cards.length + " picks") : ("All " + cards.length + " picks");
		}
		var resetBtn = root.querySelector("[data-draft-reset]");
		if (resetBtn) {
			resetBtn.classList.toggle("hidden", !filterActive);
		}
		var zeroEl = root.querySelector("[data-draft-zero-matches]");
		if (zeroEl) {
			zeroEl.classList.toggle("hidden", !(filterActive && matched === 0));
		}
		initScrollWraps(root);
	}

	function initDraftFilters(scope) {
		var container = scope && scope.querySelector ? scope : document;
		if (container.hasAttribute && container.hasAttribute("data-draft-filter-root")) {
			applyDraftFilters(container);
		}
		container.querySelectorAll("[data-draft-filter-root]").forEach(applyDraftFilters);
	}

	function getHomeRoot() {
		return document.querySelector("[data-home-timeline-root]");
	}

	function getHomeYears(root) {
		if (!root) {
			return [];
		}
		var nodes = root.querySelectorAll("[data-season-stop]");
		return Array.prototype.map.call(nodes, function (el) {
			return el.dataset.seasonStop;
		});
	}

	function updateScrollFades(scroller) {
		if (!scroller) {
			return;
		}
		var wrap = scroller.closest("[data-scroll-wrap]");
		if (!wrap) {
			return;
		}
		var maxScroll = scroller.scrollWidth - scroller.clientWidth;
		var canScroll = maxScroll > 2;
		var canLeft = canScroll && scroller.scrollLeft > 4;
		var canRight = canScroll && scroller.scrollLeft < maxScroll - 4;
		wrap.setAttribute("data-can-scroll", canScroll ? "true" : "false");
		wrap.setAttribute("data-can-scroll-left", canLeft ? "true" : "false");
		wrap.setAttribute("data-can-scroll-right", canRight ? "true" : "false");

		var cue = wrap.querySelector('[data-scroll-cue="weeks"]');
		if (cue && canScroll) {
			if (canLeft && canRight) {
				cue.textContent = "\u2190 Earlier \u00b7 Later \u2192";
			} else if (canLeft) {
				cue.textContent = "\u2190 Earlier weeks";
			} else {
				cue.textContent = "Later weeks \u2192";
			}
		}
		var prevBtn = wrap.querySelector('[data-hscroll-step="prev"]');
		if (prevBtn) {
			prevBtn.disabled = !canLeft;
		}
		var nextBtn = wrap.querySelector('[data-hscroll-step="next"]');
		if (nextBtn) {
			nextBtn.disabled = !canRight;
		}
		updateTabStripFadeWidths(scroller, wrap, canLeft, canRight);
	}

	function tabFadeBucket(px) {
		if (px <= 0) {
			return "0";
		}
		var b = Math.ceil(px / 8) * 8;
		if (b > 160) {
			b = 160;
		}
		return String(b);
	}

	function updateTabStripFadeWidths(scroller, wrap, canLeft, canRight) {
		if (!scroller.querySelector('.underline-tabs [data-matchups-week-tab]')) {
			return;
		}
		var stripRect = scroller.getBoundingClientRect();
		var tabs = Array.prototype.slice.call(scroller.querySelectorAll('.underline-tab:not(.is-pinned-end)'));
		var visible = tabs.filter(function (tab) {
			var r = tab.getBoundingClientRect();
			return r.width > 0 && r.right > stripRect.left + 0.5 && r.left < stripRect.right - 0.5;
		});
		var leftNeed = 0;
		var rightNeed = 0;
		if (visible.length > 0) {
			if (canLeft) {
				var first = visible[0];
				var firstRect = first.getBoundingClientRect();
				if (firstRect.left < stripRect.left - 0.5) {
					var visibleLeft = firstRect.right - stripRect.left;
					var nextLeft = null;
					if (visible.length > 1) {
						nextLeft = visible[1].getBoundingClientRect().left - stripRect.left;
					} else {
						var pinnedLeft = scroller.querySelector('.underline-tab.is-pinned-end');
						if (pinnedLeft) {
							nextLeft = pinnedLeft.getBoundingClientRect().left - stripRect.left;
						}
					}
					leftNeed = visibleLeft + 4;
					if (nextLeft !== null) {
						leftNeed = Math.min(leftNeed, nextLeft - 2);
					}
					leftNeed = Math.max(0, leftNeed);
				}
			}
			if (canRight) {
				var last = visible[visible.length - 1];
				var lastRect = last.getBoundingClientRect();
				if (lastRect.right > stripRect.right + 0.5) {
					var visibleRight = stripRect.right - lastRect.left;
					var prevRight = null;
					if (visible.length > 1) {
						prevRight = stripRect.right - visible[visible.length - 2].getBoundingClientRect().right;
					}
					rightNeed = visibleRight + 4;
					if (prevRight !== null) {
						rightNeed = Math.min(rightNeed, prevRight - 2);
					}
					rightNeed = Math.max(0, rightNeed);
				}
			}
		}
		wrap.setAttribute("data-tab-fade-left", tabFadeBucket(leftNeed));
		wrap.setAttribute("data-tab-fade-right", tabFadeBucket(rightNeed));
	}

	function initScrollWraps(scope) {
		var container = scope && scope.querySelectorAll ? scope : document;
		var scrollers = container.querySelectorAll("[data-scroll-track], [data-map-scroller]");
		scrollers.forEach(function (sc) {
			if (sc.dataset.scrollBound !== "true") {
				sc.dataset.scrollBound = "true";
				sc.addEventListener("scroll", function () {
					updateScrollFades(sc);
				}, { passive: true });
			}
			updateScrollFades(sc);
		});
	}

	function revealActiveStop(root) {
		var scope = root || getHomeRoot();
		if (!scope) {
			return;
		}
		var scroller = scope.querySelector("[data-map-scroller]");
		if (!scroller) {
			return;
		}
		var maxScroll = scroller.scrollWidth - scroller.clientWidth;
		if (maxScroll <= 0) {
			scroller.scrollLeft = 0;
			updateScrollFades(scroller);
			return;
		}
		var years = getHomeYears(scope);
		if (currentHomeSeason === years[years.length - 1]) {
			scroller.scrollLeft = maxScroll;
		} else if (currentHomeSeason === years[0]) {
			scroller.scrollLeft = 0;
		} else {
			var dot = scroller.querySelector('[data-season-stop="' + currentHomeSeason + '"] .season-dot');
			if (dot) {
				var sRect = scroller.getBoundingClientRect();
				var dRect = dot.getBoundingClientRect();
				var targetLeft = (dRect.left - sRect.left) + (dRect.width / 2) + scroller.scrollLeft - (scroller.clientWidth / 2);
				scroller.scrollLeft = Math.max(0, Math.min(maxScroll, targetLeft));
			}
		}
		updateScrollFades(scroller);
	}

	function setStepperDisabled(btn, isDisabled) {
		if (!btn) {
			return;
		}
		btn.setAttribute("aria-disabled", isDisabled ? "true" : "false");
	}

	function updateSteppers(root) {
		if (!root) {
			return;
		}
		var years = getHomeYears(root);
		var idx = years.indexOf(currentHomeSeason);
		var prevBtn = root.querySelector('[data-step="prev"]');
		var nextBtn = root.querySelector('[data-step="next"]');
		var posEl = root.querySelector("[data-step-pos]");
		var jumpEl = root.querySelector("[data-season-jump]");
		setStepperDisabled(prevBtn, years.length === 0 || idx <= 0);
		setStepperDisabled(nextBtn, years.length === 0 || idx >= years.length - 1);
		if (posEl) {
			posEl.textContent = years.length === 0 ? "0 / 0" : (idx + 1) + " / " + years.length;
		}
		if (jumpEl && currentHomeSeason) {
			jumpEl.value = currentHomeSeason;
		}
	}

	function truncateParam(raw) {
		var clean = String(raw).trim();
		if (clean.length > 24) {
			return clean.slice(0, 23) + "\u2026";
		}
		return clean;
	}

	function renderInvalidNotice(root, rawInvalid, fallbackYr) {
		if (!root) {
			return;
		}
		var el = root.querySelector("[data-season-notice]");
		var textEl = root.querySelector("[data-notice-text]");
		var resetBtn = root.querySelector("[data-notice-reset]");
		var liveEl = root.querySelector("#season-live-region") || document.getElementById("season-live-region");
		if (!el || !textEl) {
			return;
		}
		if (rawInvalid === null || rawInvalid === undefined) {
			textEl.textContent = "";
			el.classList.add("hidden");
			return;
		}
		var trimmed = String(rawInvalid).trim();
		var msg = trimmed === ""
			? "Missing season value in URL. Showing " + fallbackYr + "."
			: 'Season "' + truncateParam(trimmed) + '" isn\u2019t in the archive. Showing ' + fallbackYr + ".";
		textEl.textContent = msg;
		if (resetBtn) {
			resetBtn.textContent = "Show " + fallbackYr;
		}
		el.classList.remove("hidden");
		if (liveEl) {
			liveEl.textContent = msg;
		}
	}

	function defaultHomeSeason(root, years) {
		if (root && root.dataset && root.dataset.defaultSeason && years.indexOf(root.dataset.defaultSeason) !== -1) {
			return root.dataset.defaultSeason;
		}
		return years[years.length - 1] || "";
	}

	function readSeasonFromURL(root, years) {
		var fallback = defaultHomeSeason(root, years);
		try {
			var params = new URLSearchParams(window.location.search);
			if (params.has("season")) {
				var raw = params.get("season");
				if (raw && years.indexOf(raw) !== -1) {
					return { year: raw, invalid: null };
				}
				return { year: fallback, invalid: raw };
			}
		} catch (e) {
			// Ignore malformed location URLs.
		}
		return { year: fallback, invalid: null };
	}

	function writeSeasonToURL(yr, push) {
		if (!yr) {
			return;
		}
		try {
			var url = new URL(window.location.href);
			if (url.searchParams.get("season") === yr) {
				return;
			}
			url.searchParams.set("season", yr);
			if (push) {
				window.history.pushState({ season: yr }, "", url.toString());
			} else {
				window.history.replaceState({ season: yr }, "", url.toString());
			}
		} catch (e) {
			// Ignore history API failures.
		}
	}

	function selectHomeSeason(root, yr, opts) {
		if (!root) {
			return;
		}
		opts = opts || {};
		var years = getHomeYears(root);
		var emptyEl = root.querySelector("[data-empty-archive]");
		var missingEl = root.querySelector("[data-missing-panel]");
		var timelineEl = root.querySelector("[data-timeline-block]");
		var leadersEl = root.querySelector("[data-leaders-col]");

		if (years.length === 0) {
			if (emptyEl) {
				emptyEl.classList.remove("hidden");
			}
			if (missingEl) {
				missingEl.classList.add("hidden");
			}
			if (timelineEl) {
				timelineEl.classList.add("hidden");
			}
			if (leadersEl) {
				leadersEl.classList.add("hidden");
			}
			currentHomeSeason = "";
			updateSteppers(root);
			return;
		}

		if (emptyEl) {
			emptyEl.classList.add("hidden");
		}
		if (timelineEl) {
			timelineEl.classList.remove("hidden");
		}
		if (leadersEl) {
			leadersEl.classList.remove("hidden");
		}

		var oldIdx = years.indexOf(currentHomeSeason);
		if (years.indexOf(yr) === -1) {
			yr = defaultHomeSeason(root, years);
		}
		var newIdx = years.indexOf(yr);
		var dir = oldIdx === -1 || newIdx === oldIdx ? "" : (newIdx > oldIdx ? "fwd" : "back");
		currentHomeSeason = yr;

		root.querySelectorAll("[data-season-stop]").forEach(function (el) {
			var on = el.dataset.seasonStop === yr;
			el.setAttribute("data-selected", on ? "true" : "false");
			el.setAttribute("aria-checked", on ? "true" : "false");
			el.setAttribute("tabindex", on ? "0" : "-1");
		});

		var summaryText = "";
		var matchedPanel = false;
		root.querySelectorAll("[data-season-panel]").forEach(function (el) {
			var on = el.dataset.seasonPanel === yr;
			el.classList.remove("is-anim-fwd", "is-anim-back");
			el.classList.toggle("hidden", !on);
			if (on) {
				matchedPanel = true;
				summaryText = el.dataset.summary || "";
				if (dir && opts.animate !== false) {
					void el.offsetWidth;
					el.classList.add(dir === "fwd" ? "is-anim-fwd" : "is-anim-back");
				}
			}
		});
		if (missingEl) {
			missingEl.classList.toggle("hidden", matchedPanel);
		}

		if (opts.clearNotice !== false) {
			renderInvalidNotice(root, null, yr);
		}
		var liveEl = root.querySelector("#season-live-region") || document.getElementById("season-live-region");
		if (opts.announce && liveEl && summaryText) {
			liveEl.textContent = summaryText;
		}
		if (opts.focusStop) {
			var target = root.querySelector('[data-season-stop="' + yr + '"]');
			if (target) {
				target.focus({ preventScroll: true });
			}
		}
		updateSteppers(root);
		if (opts.syncURL !== false) {
			writeSeasonToURL(yr, !!opts.push);
		}
		if (opts.reveal !== false) {
			requestAnimationFrame(function () {
				revealActiveStop(root);
			});
		}
	}

	function closeMenus() {
		document.querySelectorAll("details[data-closeable-menu][open]").forEach(function (menu) {
			menu.removeAttribute("open");
		});
	}

	function syncMoreActive() {
		var more = document.querySelector(".more-menu");
		if (!more) {
			return;
		}
		var trigger = more.querySelector(".more-trigger");
		var hasCurrent = !!more.querySelector('[aria-current="page"]');
		if (trigger) {
			trigger.setAttribute("data-has-current", hasCurrent ? "true" : "false");
		}
	}

	function initHeaderMenus(scope) {
		var container = scope && scope.querySelector ? scope : document;
		container.querySelectorAll("details[data-closeable-menu]").forEach(function (menu) {
			if (menu.dataset.menuBound === "true") {
				return;
			}
			menu.dataset.menuBound = "true";
			menu.addEventListener("toggle", function () {
				if (menu.open) {
					document.querySelectorAll("details[data-closeable-menu][open]").forEach(function (other) {
						if (other !== menu) {
							other.removeAttribute("open");
						}
					});
				}
			});
		});
		syncMoreActive();
	}

	function initHomeTimeline(scope) {
		var container = scope && scope.querySelector ? scope : document;
		var root = container.hasAttribute && container.hasAttribute("data-home-timeline-root")
			? container
			: container.querySelector("[data-home-timeline-root]");
		if (!root) {
			return;
		}

		initScrollWraps(root);

		var years = getHomeYears(root);
		var initRes = readSeasonFromURL(root, years);
		currentHomeSeason = initRes.year;
		// Preserve invalid ?season= URL on initial load so visitors can see or edit typos.
		selectHomeSeason(root, currentHomeSeason, {
			announce: false,
			syncURL: false,
			animate: false,
			clearNotice: initRes.invalid === null,
			reveal: true
		});
		if (initRes.invalid !== null) {
			renderInvalidNotice(root, initRes.invalid, currentHomeSeason);
		}
		setTimeout(function () {
			revealActiveStop(root);
		}, 60);
	}

	function restorePanelTrigger(trigger) {
		if (!trigger) {
			return;
		}
		trigger.setAttribute("aria-expanded", "false");
		if (trigger.dataset.collapsedLabel) {
			trigger.textContent = trigger.dataset.collapsedLabel;
		}
		if (trigger.dataset.collapsedAriaLabel) {
			trigger.setAttribute("aria-label", trigger.dataset.collapsedAriaLabel);
		}
	}

	function closeExpandableSlot(slot, restoreFocus) {
		if (!slot) {
			return;
		}
		slot._lineupRequestSeq = (slot._lineupRequestSeq || 0) + 1;
		slot.innerHTML = "";
		delete slot.dataset.openedAt;
		if (!slot.id) {
			return;
		}
		var activeTrigger = slot._activeTrigger || null;
		slot._activeTrigger = null;
		slot._pendingTrigger = null;
		if (slot.hasAttribute("data-shared-lineup-slot")) {
			document.querySelectorAll('[aria-controls="' + slot.id + '"]').forEach(function (btn) {
				restorePanelTrigger(btn);
			});
		}
		var trigger = activeTrigger || document.querySelector('[aria-controls="' + slot.id + '"]');
		if (trigger) {
			restorePanelTrigger(trigger);
			if (restoreFocus) {
				trigger.focus({ preventScroll: true });
			}
		}
	}

	function syncExpandedTriggers(scope) {
		var target = scope && scope.id ? scope : null;
		if (!target) {
			return;
		}
		if (target.hasAttribute("data-lineup-slot") || target.hasAttribute("data-roster-slot")) {
			var isShared = target.hasAttribute("data-shared-lineup-slot");
			var trigger = target._pendingTrigger || target._activeTrigger || document.querySelector('[aria-controls="' + target.id + '"]');
			var isOpen = target.children.length > 0;
			if (isShared) {
				document.querySelectorAll('[aria-controls="' + target.id + '"]').forEach(function (btn) {
					if (!isOpen || btn !== trigger) {
						restorePanelTrigger(btn);
					}
				});
			}
			if (trigger) {
				if (isOpen) {
					drawerOpenSeq += 1;
					target.dataset.openedAt = String(drawerOpenSeq);
					target._activeTrigger = trigger;
					target._pendingTrigger = null;
					if (!trigger.dataset.collapsedLabel) {
						trigger.dataset.collapsedLabel = trigger.textContent.replace(/\s+/g, " ").trim();
					}
					if (!trigger.dataset.collapsedAriaLabel) {
						trigger.dataset.collapsedAriaLabel = trigger.getAttribute("aria-label") || "";
					}
					trigger.setAttribute("aria-expanded", "true");
					if (target.hasAttribute("data-lineup-slot") && trigger.dataset.collapsedAriaLabel) {
						trigger.setAttribute("aria-label", trigger.dataset.collapsedAriaLabel.replace(/^Inspect\b/i, "Hide"));
					}
				} else {
					delete target.dataset.openedAt;
					target._activeTrigger = null;
					target._pendingTrigger = null;
					restorePanelTrigger(trigger);
				}
			}
			if (isOpen) {
				if (isShared && target.scrollIntoView) {
					var reduceMotion = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
					target.scrollIntoView({ behavior: reduceMotion ? "auto" : "smooth", block: "nearest" });
				}
				var heading = target.querySelector("h3");
				if (heading) {
					announceLiveRegion("Loaded " + heading.textContent.replace(/\s+/g, " ").trim());
				}
			}
		}
	}

	function clearHTMXErrorBanners(scope) {
		var root = scope && scope.querySelectorAll ? scope : document;
		if (root.matches && root.matches("[data-htmx-error-banner]")) {
			root.remove();
			return;
		}
		root.querySelectorAll("[data-htmx-error-banner]").forEach(function (el) {
			el.remove();
		});
	}

	function extractHTMXRetryInfo(detail) {
		var req = detail && detail.requestConfig ? detail.requestConfig : {};
		var targetSel = "";
		if (detail && detail.target && detail.target.id) {
			targetSel = "#" + detail.target.id;
		}
		var elt = detail && detail.elt ? detail.elt : null;
		var swap = elt && elt.getAttribute ? (elt.getAttribute("hx-swap") || "innerHTML") : "innerHTML";
		var path = req.path || "";
		var verb = (req.verb || "GET").toUpperCase();
		if (verb === "GET" && path && req.parameters) {
			try {
				var parsed = new URL(path, window.location.origin);
				Object.keys(req.parameters).forEach(function (key) {
					if (!parsed.searchParams.has(key)) {
						var val = req.parameters[key];
						if (val !== undefined && val !== null && val !== "") {
							parsed.searchParams.set(key, String(val));
						}
					}
				});
				path = parsed.pathname + parsed.search;
			} catch (e) {
				// Keep raw path if URL parsing fails.
			}
		}
		var tabId = "";
		var selectId = "";
		var attemptedLabel = "";
		if (elt && elt.matches && elt.matches("[data-matchups-week-tab]")) {
			if (elt.id) {
				tabId = elt.id;
			}
			attemptedLabel = (elt.dataset.weekLabel || elt.textContent || "").replace(/\s+/g, " ").trim();
		} else if (elt && elt.dataset && elt.dataset.matchupsRecoveryTab) {
			tabId = elt.dataset.matchupsRecoveryTab;
			attemptedLabel = (elt.textContent || "").replace(/\s+/g, " ").trim();
		} else if (elt && elt.matches && elt.matches("button[data-panel-toggle]")) {
			var rawAria = (elt.dataset.collapsedAriaLabel || elt.getAttribute("aria-label") || "").replace(/\s+/g, " ").trim();
			if (rawAria) {
				attemptedLabel = rawAria.replace(/^(?:Inspect|Hide)\s+/i, "");
			}
		}
		if (elt && elt.tagName === "SELECT") {
			selectId = elt.id || "";
			var selOpt = elt.options && elt.selectedIndex >= 0 ? elt.options[elt.selectedIndex] : null;
			if (selOpt) {
				attemptedLabel = (selOpt.textContent || "").replace(/\s+/g, " ").trim();
			}
		}
		return {
			path: path,
			verb: verb,
			target: targetSel || "#app-main",
			swap: swap,
			tabId: tabId,
			selectId: selectId,
			attemptedLabel: attemptedLabel
		};
	}

	function renderHTMXError(target, statusText, retryInfo) {
		var dest = target || document.getElementById("app-main");
		if (!dest) {
			return;
		}
		var info = retryInfo || {};
		var canRetry = !!(info.path && window.htmx && typeof window.htmx.ajax === "function");

		var host = dest;
		if (dest.id === "app-main") {
			var wrap = dest.querySelector(".page-wrap");
			if (!wrap) {
				wrap = document.createElement("div");
				wrap.className = "page-wrap";
				dest.appendChild(wrap);
			}
			host = wrap;
		}

		clearHTMXErrorBanners(host);

		var box = document.createElement("div");
		box.setAttribute("role", "alert");
		box.setAttribute("data-htmx-error-banner", "true");
		box.className = "enamel-notice is-error mb-4";
		box._htmxRetryInfo = info;

		var row = document.createElement("div");
		row.className = "enamel-notice-row";
		var msg = document.createElement("span");
		msg.textContent = statusText;

		var actions = document.createElement("div");
		actions.className = "flex flex-wrap items-center gap-2";

		var retry = document.createElement("button");
		retry.type = "button";
		retry.className = "enamel-btn";
		retry.setAttribute("data-htmx-retry", "true");
		retry.textContent = canRetry ? "Retry" : "Reload page";
		actions.appendChild(retry);

		var dismiss = document.createElement("button");
		dismiss.type = "button";
		dismiss.className = "enamel-btn";
		dismiss.setAttribute("data-htmx-dismiss", "true");
		dismiss.textContent = "Dismiss";
		actions.appendChild(dismiss);

		row.appendChild(msg);
		row.appendChild(actions);
		box.appendChild(row);
		host.insertBefore(box, host.firstChild);
	}

	function setHTMXLoading(delta, target) {
		inFlightHTMX = Math.max(0, inFlightHTMX + delta);
		document.body.classList.toggle("is-htmx-loading", inFlightHTMX > 0);
		if (target && target.setAttribute) {
			if (delta > 0) {
				target.setAttribute("aria-busy", "true");
			} else {
				target.removeAttribute("aria-busy");
			}
		}
	}

	function finishHTMXRequest(detail) {
		var xhr = detail && detail.xhr;
		if (xhr) {
			if (xhr._htmxDone) {
				return;
			}
			xhr._htmxDone = true;
		}
		setHTMXLoading(-1, detail && detail.target);
	}

	function bindGlobals() {
		if (globalsBound) {
			return;
		}
		globalsBound = true;

		document.addEventListener("pointerdown", function (event) {
			pointerDownInMenu = !!event.target.closest("details[data-closeable-menu]");
		}, true);

		document.addEventListener("pointerup", function () {
			setTimeout(function () {
				pointerDownInMenu = false;
			}, 0);
		}, true);

		document.addEventListener("focusin", function (event) {
			if (pointerDownInMenu) {
				return;
			}
			document.querySelectorAll("details[data-closeable-menu][open]").forEach(function (menu) {
				if (!menu.contains(event.target)) {
					menu.removeAttribute("open");
				}
			});
		});

		window.addEventListener("popstate", function () {
			var root = getHomeRoot();
			if (root) {
				var res = readSeasonFromURL(root, getHomeYears(root));
				selectHomeSeason(root, res.year, {
					announce: res.invalid === null,
					syncURL: false,
					clearNotice: res.invalid === null,
					reveal: true
				});
				if (res.invalid !== null) {
					renderInvalidNotice(root, res.invalid, currentHomeSeason);
				}
			}
			var statsRoot = document.getElementById("stats-tabs");
			if (statsRoot) {
				var statsInfo = readStatsTabInfoFromURL(statsRoot);
				setActiveStatsTab(statsRoot, statsInfo.tab, { syncURL: false });
				renderStatsInvalidTabNotice(statsRoot, statsInfo.invalid);
			}
		});

		var mq = window.matchMedia("(min-width: 768px)");
		if (mq.addEventListener) {
			mq.addEventListener("change", function () {
				closeMenus();
			});
		}

		document.addEventListener("focusout", function (event) {
			var tablist = event.target && event.target.closest ? event.target.closest("#matchups-week-tabs") : null;
			if (!tablist) {
				return;
			}
			if (event.relatedTarget && tablist.contains(event.relatedTarget)) {
				return;
			}
			var activeTab = tablist.querySelector('[aria-selected="true"]');
			tablist.querySelectorAll('[role="tab"]').forEach(function (t) {
				t.setAttribute("tabindex", t === activeTab ? "0" : "-1");
			});
		});

		window.addEventListener("resize", function () {
			clearTimeout(homeResizeTimer);
			homeResizeTimer = setTimeout(function () {
				revealActiveStop(getHomeRoot());
				initScrollWraps(document);
				revealActiveTabs(document);
			}, 120);
		});

		document.addEventListener("change", function (event) {
			if (event.target && event.target.id === "matchups-league-select") {
				var content = document.getElementById("matchups-content");
				if (content) {
					content._seasonRequestSeq = (content._seasonRequestSeq || 0) + 1;
				}
			}
		}, true);

		function isStaleGuardedRequest(detail) {
			var target = detail && detail.target;
			var xhr = detail && detail.xhr;
			if (!target || !xhr) {
				return false;
			}
			if (xhr._lineupRequestSeq && target._lineupRequestSeq && xhr._lineupRequestSeq !== target._lineupRequestSeq) {
				return true;
			}
			if (xhr._seasonRequestSeq && target._seasonRequestSeq && xhr._seasonRequestSeq !== target._seasonRequestSeq) {
				return true;
			}
			return false;
		}

		document.addEventListener("htmx:beforeRequest", function (event) {
			var detail = event.detail || {};
			setHTMXLoading(1, detail.target);
			var errScope = (detail.target && detail.target.id === "app-main")
				? (detail.target.querySelector(".page-wrap") || detail.target)
				: detail.target;
			if (errScope) {
				clearHTMXErrorBanners(errScope);
			}
			if (detail.elt && detail.elt.matches && detail.elt.matches("[data-matchups-week-tab]")) {
				pendingMatchupsTab = detail.elt;
			} else if (detail.elt && detail.elt.dataset && detail.elt.dataset.matchupsRecoveryTab) {
				pendingMatchupsTab = document.getElementById(detail.elt.dataset.matchupsRecoveryTab);
			}
			if (detail.elt && detail.elt.matches && detail.elt.matches("[data-bracket-lineup]") && detail.target) {
				detail.target._pendingTrigger = detail.elt;
				var nextLineupSeq = (detail.target._lineupRequestSeq || 0) + 1;
				detail.target._lineupRequestSeq = nextLineupSeq;
				if (detail.xhr) {
					detail.xhr._lineupRequestSeq = nextLineupSeq;
				}
			}
			if (detail.elt && detail.elt.id === "matchups-league-select" && detail.target && detail.target.id === "matchups-content") {
				var seasonSeq = detail.target._seasonRequestSeq || 1;
				detail.target._seasonRequestSeq = seasonSeq;
				if (detail.xhr) {
					detail.xhr._seasonRequestSeq = seasonSeq;
				}
			}
		});

		document.addEventListener("htmx:beforeSwap", function (event) {
			var detail = event.detail || {};
			var target = detail.target;
			var xhr = detail.xhr;
			if (target && xhr) {
				if (xhr._lineupRequestSeq && target._lineupRequestSeq && xhr._lineupRequestSeq !== target._lineupRequestSeq) {
					detail.shouldSwap = false;
				}
				if (xhr._seasonRequestSeq && target._seasonRequestSeq && xhr._seasonRequestSeq !== target._seasonRequestSeq) {
					detail.shouldSwap = false;
				}
			}
		});

		document.addEventListener("htmx:afterRequest", function (event) {
			finishHTMXRequest(event.detail || {});
		});

		document.addEventListener("htmx:sendAbort", function (event) {
			var detail = event.detail || {};
			finishHTMXRequest(detail);
			if (detail.elt && detail.elt === pendingMatchupsTab) {
				pendingMatchupsTab = null;
			}
		});

		document.addEventListener("htmx:responseError", function (event) {
			var detail = event.detail || {};
			if (isStaleGuardedRequest(detail)) {
				return;
			}
			if (!detail.elt || detail.elt === pendingMatchupsTab) {
				pendingMatchupsTab = null;
			}
			var retryInfo = extractHTMXRetryInfo(detail);
			if (detail.elt && detail.elt.tagName === "SELECT" && detail.elt.dataset.committedValue) {
				detail.elt.value = detail.elt.dataset.committedValue;
			}
			var xhr = detail.xhr || {};
			var status = xhr.status || 0;
			var msg = retryInfo.attemptedLabel
				? (status > 0 ? ("Failed to load " + retryInfo.attemptedLabel + " (HTTP " + status + "). Please try again.") : ("Failed to load " + retryInfo.attemptedLabel + ". Please try again."))
				: (status > 0 ? ("Request failed (HTTP " + status + "). Please try again.") : "Request failed. Please try again.");
			renderHTMXError(detail.target, msg, retryInfo);
		});

		document.addEventListener("htmx:sendError", function (event) {
			var detail = event.detail || {};
			if (isStaleGuardedRequest(detail)) {
				return;
			}
			if (!detail.elt || detail.elt === pendingMatchupsTab) {
				pendingMatchupsTab = null;
			}
			var retryInfo = extractHTMXRetryInfo(detail);
			if (detail.elt && detail.elt.tagName === "SELECT" && detail.elt.dataset.committedValue) {
				detail.elt.value = detail.elt.dataset.committedValue;
			}
			var msg = retryInfo.attemptedLabel
				? ("Network error loading " + retryInfo.attemptedLabel + ". Check your connection and try again.")
				: "Network error while loading archive data. Check your connection and try again.";
			renderHTMXError(detail.target, msg, retryInfo);
		});
	}

	function boot() {
		bindGlobals();
		initHeaderMenus(document);
		initStatsTabs(document);
		initLuckChartSort(document);
		initSortableTables(document);
		initCompareForms(document);
		initDraftFilters(document);
		initHomeTimeline(document);
		initScrollWraps(document);
		syncCommittedSelects(document);
		revealActiveTabs(document);
		syncPlayersClearLink();
		syncDocumentTitle(document);
		setTimeout(function () {
			revealActiveTabs(document);
		}, 60);
		if (document.fonts && document.fonts.ready && document.fonts.ready.then) {
			document.fonts.ready.then(function () {
				revealActiveTabs(document);
				initScrollWraps(document);
			});
		}
	}

	if (document.readyState === "loading") {
		document.addEventListener("DOMContentLoaded", boot);
	} else {
		boot();
	}

	document.addEventListener("htmx:historyRestore", function () {
		initHeaderMenus(document);
		initStatsTabs(document);
		initLuckChartSort(document);
		initSortableTables(document);
		initCompareForms(document);
		initDraftFilters(document);
		initHomeTimeline(document);
		initScrollWraps(document);
		syncCommittedSelects(document);
		var restoredTab = findMatchupsTabFromURL();
		if (restoredTab) {
			commitMatchupsWeekTab(restoredTab);
		}
		revealActiveTabs(document);
	});

	document.addEventListener("htmx:afterSwap", function (event) {
		var target = event.target || document;
		initHeaderMenus(document);
		initStatsTabs(target);
		initLuckChartSort(target);
		initSortableTables(target);
		initCompareForms(target);
		initDraftFilters(target);
		initHomeTimeline(target);
		initScrollWraps(target);
		syncCommittedSelects(target);
		syncExpandedTriggers(target);
		syncPlayersClearLink();
		if (target && target.id === "app-main") {
			pendingMatchupsTab = null;
			var heading = syncDocumentTitle(target);
			if (!window.location.hash) {
				window.scrollTo({ top: 0, left: 0, behavior: "auto" });
			}
			if (target.focus) {
				target.focus({ preventScroll: true });
			}
			announceLiveRegion(heading);
		} else if (target && target.id === "matchups-content") {
			pendingMatchupsTab = null;
			var sel = target.querySelector("#matchups-league-select");
			var selOpt = sel && sel.options && sel.selectedIndex >= 0 ? sel.options[sel.selectedIndex] : null;
			var seasonText = selOpt ? (selOpt.textContent || "").replace(/\s+/g, " ").trim() : "";
			var weekLabelEl = target.querySelector("#matchups-active-week-label");
			var weekText = weekLabelEl ? (weekLabelEl.textContent || "").replace(/\s+/g, " ").trim() : "";
			if (seasonText && weekText) {
				announceLiveRegion("Showing " + seasonText + " — " + weekText);
			} else if (seasonText) {
				announceLiveRegion("Showing " + seasonText);
			} else if (weekText) {
				announceLiveRegion("Showing " + weekText);
			}
		} else if (target && target.id === "week-table-container") {
			var committedTab = pendingMatchupsTab || findMatchupsTabFromURL();
			if (committedTab) {
				commitMatchupsWeekTab(committedTab);
			}
			pendingMatchupsTab = null;
		}
		revealActiveTabs(target);
	});

	document.addEventListener("error", function (event) {
		var target = event.target;
		if (target && target.tagName === "IMG" && target.hasAttribute("data-fallback-hide")) {
			target.remove();
		}
	}, true);

	document.addEventListener("input", function (event) {
		if (event.target.id === "players-search-input") {
			syncPlayersClearLink();
			return;
		}
		var searchInput = event.target.closest("[data-draft-search]");
		if (!searchInput) {
			return;
		}
		applyDraftFilters(searchInput.closest("[data-draft-filter-root]"));
	});

	document.addEventListener("change", function (event) {
		if (event.target.id === "players-pos-select") {
			syncPlayersClearLink();
			return;
		}
		var sel = event.target.closest("[data-season-jump]");
		if (!sel) {
			return;
		}
		selectHomeSeason(sel.closest("[data-home-timeline-root]"), sel.value, {
			announce: true,
			push: true,
			reveal: true
		});
	});

	document.addEventListener("keydown", function (event) {
		if (event.key === "Escape") {
			var openMenu = document.querySelector("details[data-closeable-menu][open]");
			if (openMenu) {
				event.preventDefault();
				openMenu.removeAttribute("open");
				var summary = openMenu.querySelector("summary");
				if (summary) {
					summary.focus();
				}
				return;
			}
			var activeEl = document.activeElement;
			var openSlot = activeEl && activeEl.closest ? activeEl.closest("[data-lineup-slot]:not(:empty), [data-roster-slot]:not(:empty)") : null;
			if (!openSlot && activeEl && activeEl.matches && activeEl.matches('button[data-panel-toggle][aria-expanded="true"][aria-controls]')) {
				var ctrlSlot = document.getElementById(activeEl.getAttribute("aria-controls"));
				if (ctrlSlot && ctrlSlot.children.length > 0) {
					openSlot = ctrlSlot;
				}
			}
			if (!openSlot) {
				var openSlots = document.querySelectorAll("[data-lineup-slot]:not(:empty), [data-roster-slot]:not(:empty)");
				var bestSeq = -1;
				openSlots.forEach(function (el) {
					var seq = parseInt(el.dataset.openedAt || "0", 10);
					if (seq >= bestSeq) {
						bestSeq = seq;
						openSlot = el;
					}
				});
			}
			if (openSlot) {
				event.preventDefault();
				closeExpandableSlot(openSlot, true);
				return;
			}
		}

		var tab = event.target.closest('[role="tab"]');
		if (tab && (event.key === "ArrowRight" || event.key === "ArrowLeft" || event.key === "Home" || event.key === "End")) {
			var tablist = tab.closest('[role="tablist"]');
			if (tablist) {
				var tabs = Array.prototype.slice.call(tablist.querySelectorAll('[role="tab"]'));
				var tIdx = tabs.indexOf(tab);
				if (tIdx !== -1) {
					var targetTabIdx = tIdx;
					if (event.key === "ArrowRight") {
						targetTabIdx = (tIdx + 1) % tabs.length;
					} else if (event.key === "ArrowLeft") {
						targetTabIdx = (tIdx - 1 + tabs.length) % tabs.length;
					} else if (event.key === "Home") {
						targetTabIdx = 0;
					} else if (event.key === "End") {
						targetTabIdx = tabs.length - 1;
					}
					event.preventDefault();
					var targetTab = tabs[targetTabIdx];
					if (targetTab.hasAttribute("hx-get")) {
						tabs.forEach(function (t) {
							t.setAttribute("tabindex", t === targetTab ? "0" : "-1");
						});
						targetTab.focus();
						revealTabInScroller(targetTab);
					} else {
						targetTab.focus();
						targetTab.click();
					}
					return;
				}
			}
		}

		var stop = event.target.closest("[data-season-stop]");
		if (!stop) {
			return;
		}
		var root = stop.closest("[data-home-timeline-root]");
		var years = getHomeYears(root);
		var idx = years.indexOf(stop.dataset.seasonStop);
		if (event.key === "Enter" || event.key === " ") {
			event.preventDefault();
			selectHomeSeason(root, stop.dataset.seasonStop, {
				announce: true,
				push: true,
				reveal: true
			});
			return;
		}
		var nextIdx = -1;
		if (event.key === "ArrowRight" || event.key === "ArrowDown") {
			nextIdx = Math.min(years.length - 1, idx + 1);
		} else if (event.key === "ArrowLeft" || event.key === "ArrowUp") {
			nextIdx = Math.max(0, idx - 1);
		} else if (event.key === "Home") {
			nextIdx = 0;
		} else if (event.key === "End") {
			nextIdx = years.length - 1;
		}
		if (nextIdx >= 0 && nextIdx !== idx) {
			event.preventDefault();
			selectHomeSeason(root, years[nextIdx], {
				announce: false,
				focusStop: true,
				push: true,
				reveal: true
			});
		}
	});

	document.addEventListener("click", function (event) {
		var panelTrigger = event.target.closest("button[data-panel-toggle][aria-controls]");
		if (panelTrigger) {
			var slotEl = document.getElementById(panelTrigger.getAttribute("aria-controls"));
			if (panelTrigger.getAttribute("aria-expanded") === "true") {
				if (slotEl) {
					event.preventDefault();
					event.stopPropagation();
					closeExpandableSlot(slotEl, false);
					return;
				}
			} else if (slotEl && slotEl.hasAttribute("data-shared-lineup-slot")) {
				slotEl._pendingTrigger = panelTrigger;
			}
		}
	}, true);

	document.addEventListener("click", function (event) {
		var dismissBtn = event.target.closest("[data-htmx-dismiss]");
		if (dismissBtn) {
			var dismissBanner = dismissBtn.closest("[data-htmx-error-banner]");
			if (dismissBanner) {
				dismissBanner.remove();
			}
			return;
		}

		var hscrollStepBtn = event.target.closest("[data-hscroll-step]");
		if (hscrollStepBtn) {
			var stepWrap = hscrollStepBtn.closest("[data-scroll-wrap]");
			var stepTrack = stepWrap ? stepWrap.querySelector("[data-scroll-track]") : null;
			if (stepTrack) {
				var delta = hscrollStepBtn.dataset.hscrollStep === "prev" ? -240 : 240;
				var reduceMotion = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
				stepTrack.scrollBy({ left: delta, behavior: reduceMotion ? "auto" : "smooth" });
			}
			return;
		}

		var retryBtn = event.target.closest("[data-htmx-retry]");
		if (retryBtn) {
			var retryBanner = retryBtn.closest("[data-htmx-error-banner]");
			var info = retryBanner && retryBanner._htmxRetryInfo ? retryBanner._htmxRetryInfo : null;
			if (info && info.path && window.htmx && typeof window.htmx.ajax === "function") {
				if (info.tabId) {
					pendingMatchupsTab = document.getElementById(info.tabId);
				}
				retryBanner.remove();
				window.htmx.ajax(info.verb || "GET", info.path, {
					target: info.target || "#app-main",
					swap: info.swap || "innerHTML"
				});
			} else {
				window.location.reload();
			}
			return;
		}

		var resetSeason = event.target.closest("[data-notice-reset]");
		if (resetSeason) {
			var resetRootHome = resetSeason.closest("[data-home-timeline-root]");
			var years = getHomeYears(resetRootHome);
			var latest = years[years.length - 1] || "";
			renderInvalidNotice(resetRootHome, null, latest);
			selectHomeSeason(resetRootHome, latest, {
				announce: true,
				push: true,
				reveal: true
			});
			return;
		}

		var stepBtn = event.target.closest("[data-step]");
		if (stepBtn) {
			if (stepBtn.getAttribute("aria-disabled") === "true") {
				return;
			}
			var stepRoot = stepBtn.closest("[data-home-timeline-root]");
			var stepYears = getHomeYears(stepRoot);
			var curIdx = stepYears.indexOf(currentHomeSeason);
			var nextIdx = stepBtn.dataset.step === "prev" ? curIdx - 1 : curIdx + 1;
			if (nextIdx >= 0 && nextIdx < stepYears.length) {
				selectHomeSeason(stepRoot, stepYears[nextIdx], {
					announce: true,
					push: true,
					reveal: true
				});
			}
			return;
		}

		var seasonStop = event.target.closest("[data-season-stop]");
		if (seasonStop) {
			selectHomeSeason(seasonStop.closest("[data-home-timeline-root]"), seasonStop.dataset.seasonStop, {
				announce: true,
				push: true,
				reveal: true
			});
			return;
		}

		if (event.target.closest("details[data-closeable-menu] a")) {
			closeMenus();
		} else if (!event.target.closest("details[data-closeable-menu]")) {
			closeMenus();
		}

		var posPill = event.target.closest("[data-draft-pos-pill]");
		if (posPill) {
			var draftRoot = posPill.closest("[data-draft-filter-root]");
			if (draftRoot) {
				draftRoot.querySelectorAll("[data-draft-pos-pill]").forEach(function (pill) {
					setPillState(pill, pill === posPill);
				});
				applyDraftFilters(draftRoot);
			}
			return;
		}

		var keeperPill = event.target.closest("[data-draft-keeper-pill]");
		if (keeperPill) {
			var keeperActive = keeperPill.getAttribute("aria-pressed") === "true";
			setPillState(keeperPill, !keeperActive);
			applyDraftFilters(keeperPill.closest("[data-draft-filter-root]"));
			return;
		}

		var hideToggle = event.target.closest("[data-draft-hide-toggle]");
		if (hideToggle) {
			var hideActive = hideToggle.getAttribute("aria-pressed") === "true";
			setPillState(hideToggle, !hideActive);
			applyDraftFilters(hideToggle.closest("[data-draft-filter-root]"));
			return;
		}

		var resetBtn = event.target.closest("[data-draft-reset]");
		if (resetBtn) {
			var resetRoot = resetBtn.closest("[data-draft-filter-root]");
			if (resetRoot) {
				var input = resetRoot.querySelector("[data-draft-search]");
				if (input) {
					input.value = "";
				}
				resetRoot.querySelectorAll("[data-draft-pos-pill]").forEach(function (pill) {
					setPillState(pill, pill.dataset.draftPosPill === "ALL");
				});
				setPillState(resetRoot.querySelector("[data-draft-keeper-pill]"), false);
				setPillState(resetRoot.querySelector("[data-draft-hide-toggle]"), false);
				applyDraftFilters(resetRoot);
			}
			return;
		}

		var statsButton = event.target.closest("[data-stats-tab-button]");
		if (statsButton) {
			var statsRoot = statsButton.closest("#stats-tabs");
			if (statsRoot) {
				setActiveStatsTab(statsRoot, statsButton.dataset.statsTabButton, { syncURL: true, push: true });
			}
			return;
		}

		var closeButton = event.target.closest("[data-close-lineup-panel]");
		if (closeButton) {
			closeExpandableSlot(closeButton.closest("[data-lineup-slot]"), true);
			return;
		}

		var closeRosterButton = event.target.closest("[data-close-roster-panel]");
		if (closeRosterButton) {
			closeExpandableSlot(closeRosterButton.closest("[data-roster-slot]"), true);
			return;
		}

		var swapButton = event.target.closest("[data-compare-swap]");
		if (swapButton) {
			var swapForm = swapButton.closest("[data-compare-form]");
			if (swapForm) {
				var sA = swapForm.querySelector('select[name="a"]');
				var sB = swapForm.querySelector('select[name="b"]');
				if (sA && sB) {
					var tmp = sA.value;
					sA.value = sB.value;
					sB.value = tmp;
					syncCompareFormOptions(swapForm);
				}
			}
			return;
		}

		var copyButton = event.target.closest("[data-copy-url]");
		if (copyButton) {
			var rawPath = copyButton.getAttribute("data-copy-url") || window.location.pathname + window.location.search;
			var fullURL = rawPath;
			try {
				fullURL = new URL(rawPath, window.location.origin).toString();
			} catch (e) {
				// Fallback to raw path.
			}
			var originalLabel = copyButton.getAttribute("data-copy-label") || copyButton.textContent;
			copyButton.setAttribute("data-copy-label", originalLabel);
			if (copyButton._copyTimer) {
				clearTimeout(copyButton._copyTimer);
			}
			var wrap = copyButton.closest(".compare-copy-wrap");
			var liveEl = wrap ? wrap.querySelector("[data-copy-status]") : null;
			var fallbackInput = wrap ? wrap.querySelector("[data-copy-fallback]") : null;
			var showStatus = function (text, showFallback) {
				copyButton.textContent = text;
				if (liveEl) {
					liveEl.textContent = text;
				}
				if (fallbackInput) {
					if (showFallback) {
						fallbackInput.value = fullURL;
						fallbackInput.classList.remove("hidden");
						fallbackInput.select();
					} else {
						fallbackInput.classList.add("hidden");
					}
				}
				copyButton._copyTimer = setTimeout(function () {
					copyButton.textContent = originalLabel;
					copyButton._copyTimer = null;
				}, 2200);
			};
			if (navigator.clipboard && navigator.clipboard.writeText) {
				navigator.clipboard.writeText(fullURL).then(function () {
					showStatus("Copied!", false);
				}, function () {
					showStatus("Copy manually", true);
				});
			} else {
				showStatus("Copy manually", true);
			}
			return;
		}
	});
})();
