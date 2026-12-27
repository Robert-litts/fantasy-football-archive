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

	if (document.readyState === "loading") {
		document.addEventListener("DOMContentLoaded", function () {
			initStatsTabs(document);
		});
	} else {
		initStatsTabs(document);
	}

	document.addEventListener("htmx:afterSwap", function (event) {
		initStatsTabs(event.target || document);
	});

	document.addEventListener("click", function (event) {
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
