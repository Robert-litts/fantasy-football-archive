(function () {
	"use strict";

	function setActiveStatsTab(root, tabName) {
		var buttons = root.querySelectorAll("[data-stats-tab-button]");
		var panels = root.querySelectorAll("[data-stats-tab-panel]");

		buttons.forEach(function (button) {
			var isActive = button.dataset.statsTabButton === tabName;
			button.setAttribute("aria-selected", isActive ? "true" : "false");
			button.classList.toggle("bg-gray-800", isActive);
			button.classList.toggle("text-white", isActive);
			button.classList.toggle("border-blue-500", isActive);
			button.classList.toggle("border-transparent", !isActive);
			button.classList.toggle("text-gray-400", !isActive);
		});

		panels.forEach(function (panel) {
			panel.classList.toggle("hidden", panel.dataset.statsTabPanel !== tabName);
		});
	}

	function initStatsTabs(scope) {
		var container = scope && scope.querySelector ? scope : document;
		var root = container.id === "stats-tabs" ? container : container.querySelector("#stats-tabs");
		if (!root) {
			return;
		}
		setActiveStatsTab(root, root.dataset.defaultTab || "overview");
	}

	function setPillState(button, active) {
		if (!button) {
			return;
		}
		button.setAttribute("aria-pressed", active ? "true" : "false");
		if (button.dataset.activeClass && button.dataset.inactiveClass) {
			button.className = active ? button.dataset.activeClass : button.dataset.inactiveClass;
		}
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
	}

	function setActiveHomeSeason(root, season) {
		if (!root || !season) {
			return;
		}
		root.querySelectorAll("[data-home-stop]").forEach(function (stop) {
			var isActive = stop.dataset.homeStop === season;
			stop.setAttribute("data-selected", isActive ? "true" : "false");
			stop.setAttribute("aria-pressed", isActive ? "true" : "false");
		});
		root.querySelectorAll("[data-home-row]").forEach(function (row) {
			var isActive = row.dataset.homeRow === season;
			row.setAttribute("data-selected", isActive ? "true" : "false");
		});
		root.querySelectorAll("[data-home-readout]").forEach(function (panel) {
			panel.classList.toggle("hidden", panel.dataset.homeReadout !== season);
		});
	}

	function initHomeTimeline(scope) {
		var container = scope && scope.querySelector ? scope : document;
		if (container.hasAttribute && container.hasAttribute("data-home-timeline-root")) {
			if (container.dataset.defaultSeason) {
				setActiveHomeSeason(container, container.dataset.defaultSeason);
			}
		}
		container.querySelectorAll("[data-home-timeline-root]").forEach(function (root) {
			if (root.dataset.defaultSeason) {
				setActiveHomeSeason(root, root.dataset.defaultSeason);
			}
		});
	}

	function initDraftFilters(scope) {
		var container = scope && scope.querySelector ? scope : document;
		if (container.hasAttribute && container.hasAttribute("data-draft-filter-root")) {
			applyDraftFilters(container);
		}
		container.querySelectorAll("[data-draft-filter-root]").forEach(applyDraftFilters);
	}

	if (document.readyState === "loading") {
		document.addEventListener("DOMContentLoaded", function () {
			initStatsTabs(document);
			initDraftFilters(document);
			initHomeTimeline(document);
		});
	} else {
		initStatsTabs(document);
		initDraftFilters(document);
		initHomeTimeline(document);
	}

	document.addEventListener("htmx:afterSwap", function (event) {
		var target = event.target || document;
		initStatsTabs(target);
		initDraftFilters(target);
		initHomeTimeline(target);
	});

	document.addEventListener("error", function (event) {
		var target = event.target;
		if (target && target.tagName === "IMG" && target.hasAttribute("data-fallback-hide")) {
			target.remove();
		}
	}, true);

	document.addEventListener("input", function (event) {
		var searchInput = event.target.closest("[data-draft-search]");
		if (!searchInput) {
			return;
		}
		applyDraftFilters(searchInput.closest("[data-draft-filter-root]"));
	});

	document.addEventListener("keydown", function (event) {
		if (event.key !== "Enter" && event.key !== " ") {
			return;
		}
		var stop = event.target.closest("[data-home-stop]");
		if (!stop) {
			return;
		}
		event.preventDefault();
		setActiveHomeSeason(stop.closest("[data-home-timeline-root]"), stop.dataset.homeStop);
	});

	document.addEventListener("click", function (event) {
		var homeStop = event.target.closest("[data-home-stop]");
		if (homeStop) {
			setActiveHomeSeason(homeStop.closest("[data-home-timeline-root]"), homeStop.dataset.homeStop);
			return;
		}

		var homeRow = event.target.closest("[data-home-row]");
		if (homeRow) {
			if (event.target.closest("a, button")) {
				return;
			}
			setActiveHomeSeason(homeRow.closest("[data-home-timeline-root]"), homeRow.dataset.homeRow);
			return;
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
				applyDraftFilters(resetRoot);
			}
			return;
		}

		var statsButton = event.target.closest("[data-stats-tab-button]");
		if (statsButton) {
			var statsRoot = statsButton.closest("#stats-tabs");
			if (statsRoot) {
				setActiveStatsTab(statsRoot, statsButton.dataset.statsTabButton);
			}
			return;
		}

		var closeButton = event.target.closest("[data-close-lineup-panel]");
		if (closeButton) {
			var slot = closeButton.closest("[data-lineup-slot]");
			if (slot) {
				slot.innerHTML = "";
			}
			return;
		}

		var closeRosterButton = event.target.closest("[data-close-roster-panel]");
		if (closeRosterButton) {
			var rosterSlot = closeRosterButton.closest("[data-roster-slot]");
			if (rosterSlot) {
				rosterSlot.innerHTML = "";
			}
			return;
		}

		var weekButton = event.target.closest("[data-matchups-week-tab]");
		if (!weekButton) {
			return;
		}
		var tabs = weekButton.closest("#matchups-week-tabs");
		if (!tabs) {
			return;
		}
		tabs.querySelectorAll("[data-matchups-week-tab]").forEach(function (tab) {
			var isActive = tab === weekButton;
			tab.className = isActive ? tab.dataset.activeClass : tab.dataset.inactiveClass;
			tab.setAttribute("aria-selected", isActive ? "true" : "false");
		});
		var label = document.getElementById("matchups-active-week-label");
		if (label) {
			label.textContent = weekButton.dataset.weekLabel;
		}
	});
})();
